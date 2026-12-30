# esror

[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/18431/badge)](https://www.bestpractices.dev/projects/18431)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/zystem/esror/badge)](https://securityscorecards.dev/viewer/?uri=github.com/zystem/esror)

Reads the own logs of Filebeat, Fluent Bit, Vector, Logstash and Fluentd and tells you what they do not: documents dropped
because of a mapping conflict (`failed to parse field [x] of type [y]`) or a field limit, events lost while the
Elasticsearch disk is full, throttling (429), a lost connection. It exports Prometheus counters and sends a
webhook message for each new kind of problem.

Status: early, 2026-12-16. Run only on the test stand (Filebeat 9.5.8, Fluent Bit 5.2.2, Vector 0.64.0,
Logstash 9.5.8, Fluentd 1.20.1, Elasticsearch 9.5.8, one node). Not run against other versions, Elastic Agent, or a real
webhook receiver. See `deploy/test-stand/FINDINGS.md`.

## Why

Filebeat drops a document that Elasticsearch refuses with status 400 and never retries it. In 9.5.8 its main
log says only `events were dropped! Check the event_data log`; the reason and the document are in a second
file, `filebeat-events-data-*.ndjson`. Fluent Bit and Vector name the reason in their log but give up after
one retry (Fluent Bit) or at once (Vector), and they do the same when the index is blocked by a full disk,
where Filebeat and Logstash keep the event. Logstash drops a refused document too (unless its dead letter queue
is on) and logs the reason and the whole document at WARN. Fluentd drops it too, but by default its log says only
`400 - Rejected by Elasticsearch`, with no reason, unless the output has `log_es_400_reason true`. Nobody reads these lines, so logs vanish unnoticed.

## What it reads, what it finds

| Shipper | Lines used | Finds |
|---------|-----------|-------|
| `filebeat` | main log (JSON) and event_data log | `dropped_event` (with the document), `throttled`, `connect_error`, summary |
| `fluent-bit` | `bulk response reported errors` and `chunk ... cannot be retried` | `dropped_event` when it gives up, `throttled` for 429 |
| `vector` | `Not retriable; dropping the request` and `Events dropped` | `dropped_event`, summary |
| `fluentd` | `dump an error event` (400; the reason only with `log_es_400_reason true`), `failed to flush the buffer` (cannot reach Elasticsearch, or a 429) | `dropped_event` (with the document; cause `unknown` by default), `connect_error`, `throttled` |
| `logstash` | plain text log: `Could not index event to Elasticsearch` (WARN), `Retrying failed action` with status 429 (INFO), `Attempted to send a bulk request but ... unreachable` (ERROR) | `dropped_event` (with the document as Logstash printed it), `throttled`, `connect_error` |

Causes: `mapping_conflict` (field and type), `field_limit`, `strict_mapping`, `write_overload`,
`disk_flood_stage`, `other`, `unknown`. A plain `429 Too Many Requests` (Filebeat) does not say why; esror
reports it as `unknown` and does not guess. Vector counts whole requests, so its summary can be larger than
the number of refused events. Neither Fluent Bit nor Vector writes the refused document into its log. Logstash's JSON log format
(`log.format: json`) is not read, and neither is the dead letter queue (not run: a Logstash with
`dead_letter_queue.enable`, where the line may not be written).

## Install in a cluster

esror runs as a DaemonSet and reads the container logs of the shippers on each node (`/var/log/pods`). The
image and the chart are published with the release (see Releases): `ghcr.io/zystem/esror` and
`oci://ghcr.io/zystem/charts/esror`, both public, version 0.2.1.

```bash
helm upgrade --install esror oci://ghcr.io/zystem/charts/esror --version 0.2.1 -n logging \
  --set 'sources[0].shipper=vector' --set 'sources[0].path=/var/log/pods/logging_vector-*/vector/*.log' \
  --dry-run
```

The path is `/var/log/pods/<namespace>_<pod>_<uid>/<container name>/*.log`: the container name is the one in the
pod spec (Fluent Bit of the stand is `fluentbit`, not `fluent-bit`); a name that matches nothing gives no error
and no finding. To build the image yourself instead, see the `Dockerfile` (`docker build --build-arg VERSION=...
--build-arg COMMIT=...`) and use `./charts/esror` with `--set image.repository=...`.

Drop `--dry-run` to install. Without `sources` the chart refuses to render. What to look at afterwards:

```bash
kubectl -n logging logs ds/esror          # one JSON line per finding
kubectl -n logging get ds esror           # one pod on every node
```

- The pods mount `/var/log/pods` with `hostPath` and run as root (the log files of other pods are readable by
  root only), with a read-only root file system and no capabilities. The Pod Security levels `baseline` and
  `restricted` forbid `hostPath`: the namespace needs `pod-security.kubernetes.io/enforce: privileged`. That is
  a decision for the cluster owner; the chart does not set it.
- The webhook URL is a secret: `webhook.url` makes a Secret, or name your own with `webhook.existingSecret`.
- `metrics.serviceMonitor.enabled=true` adds a ServiceMonitor (needs the Prometheus Operator CRDs).
- **HTTPS for `/metrics`** (off by default): make a Secret with `tls.crt` and `tls.key` (cert-manager makes one in this
  format), then `metrics.tls.enabled=true` and `metrics.tls.existingSecret=<name>`. The chart mounts it, starts esror with
  `-metrics-tls-cert` and `-metrics-tls-key`, and the probes use `scheme: HTTPS`. With `serviceMonitor` the chart also
  needs `metrics.serviceMonitor.tlsConfig`, which Prometheus uses to check the certificate (the pods are scraped by IP, so
  `serverName` must be a name in the certificate): `helm template` stops with a message when it is empty. A renewed
  certificate is read without a restart. There is no client authentication. Run: `helm lint` and `helm template` with
  and without it (`charts/esror/ci/values-tls.yaml`). Run on 2026-12-30 in the test cluster (namespace `esror-test`, the release moved to the chart of the branch and an image built from `main` at `395439d`; the release was rolled back to 0.2.0 afterwards): a certificate from cert-manager (a self-signed CA and an Issuer of it); the three pods became Ready with the probes on HTTPS; `curl` with the CA answered `/healthz` with 200 (HTTP/2, the certificate checked against `serverName`); plain HTTP to the port got 400, a client without the CA failed (curl exit 60) and TLS 1.1 was refused (exit 35); after the Secret was deleted and cert-manager issued a new one the pod served the new certificate (the serial number changed) with no restart (0 restarts; how long the kubelet needed was not measured); vmagent scraped the three pods over HTTPS with a `VMServiceScrape` with the same `serverName` and `ca`, and `up` was 1 for all three (right after the Secret was re-created two targets were `down` for a short time with "cannot initialize Transport"; the cause was not looked into). Not run: the `ServiceMonitor` object itself (the cluster has the VictoriaMetrics operator, not the Prometheus Operator CRDs), a scrape by the Prometheus Operator, a release image.
- The webhook URL must be `https://`; `webhook.allowInsecure=true` accepts `http://` (see the flag `-allow-insecure-webhook`).
- All values, with their defaults, are in `charts/esror/values.yaml`.

Run on 2026-12-17 in a test cluster (namespace `esror-test`, three nodes, the published chart and image 0.1.0,
pulled without a login): the DaemonSet started on every node and read the real files of the node. A document that
Elasticsearch refused because of a mapping conflict, sent by Fluent Bit, gave the finding
`kind=dropped_event cause=mapping_conflict field=status field_type=long`. Two things found on the way: a node with
no free CPU requests (the default is 20m) keeps the pod pending and blocks the rolling update (lower
`resources.requests.cpu` or free the node); and the namespace needed the Pod Security label `privileged`.
Run on 2026-12-19 in the same cluster: `helm upgrade` of that release to the published chart 0.2.0 (image
`ghcr.io/zystem/esror:0.2.0`, pulled without a login), with sources for Vector, Fluent Bit, Logstash and
Fluentd and a webhook receiver of the test (a small pod that prints each POST). One line that Elasticsearch refused
was sent through each of Vector, Logstash and Fluentd; esror gave the finding
`kind=dropped_event cause=mapping_conflict field=status field_type=long` for each of them, and the receiver got
one message for each (with `includeSample=true`; the sample of Fluentd is the Ruby form of the record, the sample
of Logstash is the action as Logstash printed it). `/metrics` and `/healthz` were read from a pod (the counter
`esror_findings_total` had the label set of the finding). Not run in the cluster: Filebeat, Elastic Agent,
the repeat summary of the webhook, a failing webhook, and `serviceMonitor` (the cluster has no Prometheus
Operator CRDs; only `helm template` was run, and it renders the object).

## Run

Filebeat must write its logs to files, both in one directory (`logging.to_files: true`, no `-e`). Fluent Bit
and Vector write to standard output; give esror a file (a sidecar that shares the file, or the node's container
log) or pipe it in.

```bash
go build -trimpath -buildvcs=false -o esror ./cmd/esror
./esror -file '/usr/share/filebeat/logs/*' -metrics-listen :9201
kubectl logs -f deploy/vector | ./esror -file vector:- -metrics-listen ''
./esror -container-log -file 'vector:/var/log/pods/logging_vector-*/vector/*.log'
```

`-container-log` removes the prefix that the container runtime puts before every line (CRI format) and joins
lines that it cut. `-file` is `[shipper:]path`; the shipper is `filebeat` (default), `fluent-bit`, `vector`, `logstash` or `fluentd`, and `-` reads
standard input. `ESROR_WEBHOOK_URL` or `-webhook-url-file` sets the webhook (the URL is a
secret, so it is not a flag). A message is sent for the first finding of each kind and then one summary per
`-repeat` (default 1 h). The dropped document is in the message only with `-include-sample`.

### Flags

`esror -h` prints the same list. A change of a flag needs its line here: `tools/tests/test_readme_flags.py` fails otherwise.

| Flag | Default | What it does |
|---|---|---|
| `-file [shipper:]path` | none; required | Log file or glob to follow. The shipper is `filebeat` (default), `fluent-bit`, `vector`, `logstash` or `fluentd`; `-` reads standard input. Repeat the flag for more files. |
| `-container-log` | off | The files are container logs in the CRI format (`/var/log/pods/...`): remove the runtime prefix and join cut lines. |
| `-from-start` | off, so files that exist at start are read from their end | Read files that exist at start from their beginning. |
| `-poll duration` | `1s` | How often files are checked for new lines, new files and rotation. |
| `-metrics-listen address` | `:9201` | Address for `/metrics` and `/healthz`; an empty value switches them off. |
| `-metrics-tls-cert file` | none | Certificate (PEM) for `/metrics` and `/healthz`. With `-metrics-tls-key` they are served over HTTPS, TLS 1.2 or newer; without both they are plain HTTP. Give both or neither (otherwise exit code 2). Both files are read again when either changes, so a renewed certificate needs no restart; a pair that fails to load is logged and the old one keeps serving. A wrong path at start stops the program (exit code 1). |
| `-metrics-tls-key file` | none | Private key (PEM) that goes with `-metrics-tls-cert`. |
| `-allow-insecure-webhook` | off | Accept a webhook URL that starts with `http://`; the message and the URL then travel unencrypted. Without this flag only `https://` is accepted and esror exits with code 2 on any other scheme. The error never prints the URL, which is a secret. |
| `-webhook-url-file file` | none; no webhook unless `ESROR_WEBHOOK_URL` is set | File holding the webhook URL. The URL is a secret, so it is not a flag. |
| `-repeat duration` | `1h` | Send a summary of repeated findings at most this often. |
| `-include-sample` | off | Put the dropped event itself into the first message; it may hold secrets. |

A change of any flag takes effect after a restart; esror reads its flags once.

Metrics at `/metrics`: `esror_findings_total{shipper,kind,cause,error_type,field,field_type}`, `esror_lines_total`,
`esror_shipper_dropped_summary_events_total{shipper}`, `esror_webhook_failures_total`. For Filebeat, if the summary
counter grows faster than `esror_findings_total{shipper="filebeat",kind="dropped_event"}`, esror is not reading
the event_data log.

## Releases

A release is made by pushing a signed tag `vMAJOR.MINOR.PATCH` (`git tag -s`; how to check the signature is in `SECURITY.md`; workflow `.github/workflows/release.yml`,
`tools/release/release.py`). The tag must equal `version` and `appVersion` in `charts/esror/Chart.yaml`, and
`CHANGELOG.md` must have a section `## <version> - <date>`: the notes of the release come from it.
The job builds from a clean tree, then the shared workflow `release-program.yml` of `zystem/ci` signs and publishes:

- `esror_<version>_linux_{amd64,arm64}.tar.gz` as release assets (the archives are repeatable:
  the same source gives the same bytes), and `SHA256SUMS` signed with cosign (`SHA256SUMS.sigstore.json`);
- the image `ghcr.io/zystem/esror:<version>` for both architectures (cross-compiled, no emulation); the program
  in it is checked to be, byte for byte, the program in the archive of the same architecture;
- the chart `oci://ghcr.io/zystem/charts/esror` (the packed chart is not byte-repeatable: `helm package` writes times);
- signed build provenance of each file, the image and the chart (GitHub artifact attestations; SLSA Build L2,
  L3 is not claimed), the bundle of each file as a release asset `<file>.intoto.jsonl`, and an SPDX SBOM of the
  source with its attestation.

The job verifies every attestation with `gh attestation verify` before it creates the release. The signer is the
shared workflow, so you name it when you verify:

```bash
gh attestation verify esror_<version>_linux_amd64.tar.gz --repo zystem/esror \
  --signer-workflow zystem/ci/.github/workflows/release-program.yml
gh attestation verify oci://ghcr.io/zystem/esror@sha256:<digest> --repo zystem/esror \
  --signer-workflow zystem/ci/.github/workflows/release-program.yml
```

The releases 0.1.0 and 0.2.0 were made by the earlier release workflow of this repository, which signed itself:
verify them with `--signer-workflow zystem/esror/.github/workflows/release.yml`. The release workflow in its
present form (build job and `release-program.yml`) made 0.2.1 and every release after it.

Run on 2026-12-17: release v0.1.0. The first try failed (the digest that `helm push` prints is on its error
output, fixed in the next change); the tag was made again on the fixed commit and the job passed: archives,
`SHA256SUMS`, image, chart and three attestation bundles are assets of the release. The job's own
`gh attestation verify` passed. Not run by hand: `gh attestation verify` from a machine of a user, and a check
that the image of the other architecture starts (only the build and the byte comparison were run).
The first release creates the packages private; they were made public in the package settings.

Run on 2026-12-19: release v0.2.0 (adds the Logstash and Fluentd parsers). The job passed on the first try. The
release has the two archives, `SHA256SUMS`, the chart `esror-0.2.0.tgz` and three attestation bundles. The job's
own `gh attestation verify` passed. The manifests of `ghcr.io/zystem/esror:0.2.0` and
`ghcr.io/zystem/charts/esror:0.2.0` were read without a login (HTTP 200). Not run: `gh attestation verify` by
hand and a start of the image of the arm64 architecture. The 0.2.0 chart and image were installed in a cluster
on the same day (see "Install in a cluster").

Run on 2026-12-24: release v0.2.1, the first by the shared workflow. The job passed on the first try. The tag is
signed (`git tag -v` with `docs/allowed_signers` says `Good "git" signature`, and GitHub shows it as verified).
The release has the two archives, the chart `esror-0.2.1.tgz` and the bundle `<file>.intoto.jsonl` of each,
`esror-v0.2.1.spdx.json` (SPDX SBOM), `SHA256SUMS` and `SHA256SUMS.sigstore.json`. By hand, from a machine of a user,
`gh attestation verify --signer-workflow zystem/ci/.github/workflows/release-program.yml` passed (exit code 0) for the
amd64 archive, the image `ghcr.io/zystem/esror@sha256:69a9fd21a970a11030bfddb63095a8b633faec6e01ffcc544d5c87c486be19bf`
and the chart `ghcr.io/zystem/charts/esror@sha256:abd6ad10787b1752abcff32ae1e4688fd5d8dae23a120f0d5322015f74950730`;
the SHA-256 of the amd64 archive equals its line in `SHA256SUMS`. Not run: the text that `gh attestation verify` prints
(it prints nothing when its output is not a terminal), `cosign verify-blob` of `SHA256SUMS` by hand, the start of the
image of the arm64 architecture, and an install of 0.2.1 in a cluster (0.2.0 was installed, see "Install in a cluster").

## Documents

- Use: [the webhook message](docs/webhook.md), [secrets](docs/secrets.md), [dependencies](docs/dependencies.md).
- Understand: [architecture](docs/architecture.md), [assurance case](docs/assurance-case.md), [security requirements](docs/security-requirements.md).
- Plan: [roadmap](docs/roadmap.md), [changelog](CHANGELOG.md).
- Contribute: [CONTRIBUTING.md](CONTRIBUTING.md), [GOVERNANCE.md](GOVERNANCE.md), [SECURITY.md](SECURITY.md).

## Not done yet

Elastic Agent logs, and polling of the Elasticsearch API (disk watermarks, ILM).

## Tests

```bash
gotestsum --junitfile results/junit.xml -- -race ./...
python3 -I tools/fuzz.py --seconds 240 --corpus results/corpus --crashes results/crashes --junit results/fuzz-junit.xml
```

The linters are listed in `.golangci.yml` and run in CI on every pull request (workflow `go-checks`, the shared workflow of `zystem/ci`):

```bash
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...
```

A finding is mended in the code; a `//nolint` needs its reason written next to it. Security reports: `SECURITY.md`.

## Fuzzing

The parsers read text that esror does not control, so each has a fuzz target (`internal/shipperlog/fuzz_test.go`,
`internal/tail/fuzz_test.go`): Filebeat, Fluent Bit (a single line and a sequence of lines), Vector, Logstash, Fluentd, and the
cutting of input into lines. The seeds are the real log lines in `testdata/`. Every input must give the same
answer twice and a finding that holds the invariants in `checkFinding`; the line cutter must give the input
back. A crash is kept in `testdata/fuzz/<Target>/` and `go test` replays it from then on.

- One entry point for every runner: `python3 -I tools/fuzz.py --seconds N --corpus DIR --crashes DIR --junit FILE`.
  It divides N seconds among the targets, keeps the corpus of each in `DIR/<Target>/` (seeded from `testdata/fuzz`
  when empty), replays the saved crashes first, writes a failing input to `CRASHES/<Target>/` and not into the
  tree, and exits 0 only when nothing failed and each target ran at least 90 % of its share. The JUnit file has one
  case per target with `seconds_requested`, `seconds_measured`, `execs` and `corpus_files`. Tests of the script:
  `tools/tests/test_fuzz.py` (they run a real `go test -fuzz` on a small module made for the test).
- `--cache DIR` (optional) is the runner's folder for the Go build and module caches (`DIR/gocache`, `DIR/gomod`); it may be
  wiped at any time and only makes the next run slower. Without it the Go cache is a temporary folder of the run.
- Every pull request: the same script for 240 s in all (`ci.yml`, job `fuzz`), with no corpus kept.
- Weekly: on CiNim (the trigger `fuzz-esror-weekly`, Saturday), 8 targets, 450 s each, with the corpus kept on its
  volume. Run on 2026-12-26 (reported by the CiNim session, not checked by me): none failed, each target measured
  450 to 451 s, about 83.4 million executions, no crashes; the corpus went from 1424 to 1578 files. Short runs of 120 to
  300 s on 2026-12-22 and 180 s on 2026-12-24 passed too. Not run: a second weekly run.
- On demand: `fuzz.yml` (`workflow_dispatch`, 18000 s on GitHub). It has no schedule, and the corpus is lost after each run there.
- The measured seconds are the fuzzer's own clock (the build is not counted); `execs` is read from its last
  progress line, the only place where it reports it.
- Found inputs and the grown corpus come back into `testdata/fuzz` by a pull request, never by a write token in a runner.

The targets check properties of the output, not that the parsed values are right: the values are checked by the
tests on the real logs. A differential target (a second implementation) does not exist.
