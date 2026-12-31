# Changelog

User-visible changes. The dates are the dates of the tags.

## Unreleased

### Added
- CodeQL (Go) in `.github/workflows/codeql.yml` on every pull request, on pushes to `main` and weekly; it is the static analysis the OpenSSF Scorecard check `SAST` counts (it was 0 of 30 commits). Not run: the first result of the workflow; the pull request checks are the run. It is not a required check of `main` yet.

## 0.3.0 - 2026-12-30

### Added
- Chart: `metrics.tls.enabled` and `metrics.tls.existingSecret` mount a Secret with `tls.crt` and `tls.key`, start esror with the TLS flags and set `scheme: HTTPS` in the probes; with the ServiceMonitor, `metrics.serviceMonitor.tlsConfig` (required then) gives `scheme: https` and the `tlsConfig` for Prometheus. Off by default. The CI job `chart` also lints and renders `charts/esror/ci/values-tls.yaml`. Run: `helm lint` and `helm template` with and without TLS, and the two required-value messages. Run on 2026-12-30 in a test cluster with cert-manager (image from `main`): install, HTTPS, refusals of plain HTTP, no CA and TLS 1.1, a renewal with no restart, a scrape of the three pods over HTTPS by vmagent (`VMServiceScrape`), see the README. Not run: the `ServiceMonitor` object itself and a scrape by the Prometheus Operator, a release image.
- `-allow-insecure-webhook` (chart: `webhook.allowInsecure`, default false).
- `-metrics-tls-cert` and `-metrics-tls-key`: `/metrics` and `/healthz` over HTTPS (TLS 1.2 or newer). The files are read again when they change, so a renewed certificate needs no restart; a pair that fails to load is logged and the old one keeps serving. One flag without the other exits with 2, a pair that cannot be loaded at start exits with 1. Off by default. Run: `go test -race` of `cmd/esror` (new tests: HTTPS, plain HTTP refused, TLS 1.1 refused, untrusted certificate, renewal, broken renewal, flags), `golangci-lint` v2.16.0 0 issues, `tools/tests` 8 tests, statement coverage 94.2 %. The chart and the cluster run are in the entry above.

### Changed
- **Breaking:** esror now accepts only an `https://` webhook URL. An `http://` URL stops the program at start with exit code 2 unless `-allow-insecure-webhook` is given; a URL with another scheme or without a host is refused always. The error never contains the URL (it is a secret). Run: `go test -race` (URL schemes, the process refuses `http://` without the flag, the secret is not in the error), `helm lint`. Not run: an install of the chart with `webhook.allowInsecure`.
- The shared workflows of `zystem/ci` are called at v0.1.4 (`3a8d3bd`, the commit of the signed tag, checked with `gh api`); the pins moved from v0.1.3. Not run: a release by v0.1.4; the checks of the pull request are the run.
- The second signing key in `docs/allowed_signers` has `namespaces="git"`: it counts only for git signatures. Not run: a tag signed with it.
- `docs/allowed_signers` holds a second signing key, of the second maintainer, with the principal `*` (no e-mail address in the repository). Not run: a tag signed with it, and `git tag -v` for it.
- The shared workflows of `zystem/ci` are called at v0.1.3 (`65abc5d`, the commit of the signed tag, checked with `gh api`); the pins of `dco`, `go-checks`, `scorecard`, the short fuzz run and the release moved from v0.1.2. Not run: a release by v0.1.3 (the next tag); the pull request checks of this change are the run.
- `main` is now a thin wrapper of `run(ctx, args, stdin, stdout, stderr, onListen)`, so that the program can be tested in a process: the flags, the exit codes, standard input, the container log, `/metrics`, `/healthz` and the webhook. The behaviour is the same, except that a metrics address that cannot be opened now stops the program at once with exit code 1 (before, a moment later).
- Tests for `internal/metrics` (0 % before) and `cmd/esror` (4.8 % before). Statement coverage of the module: 94.3 % (60.0 % before), measured with `go test -race -coverprofile`. `golangci-lint` v2.16.0: 0 issues.
- The weekly long fuzz run is on CiNim, with its corpus kept (the docs said Buildbot). The schedule of `fuzz.yml` is removed; the workflow stays for a run on demand (`workflow_dispatch`). Run on CiNim on 2026-12-26 (reported by the CiNim session): 8 targets, 450 s each, none failed, no crashes. Not run: a second weekly run; the workflow change itself (the next scheduled run would have been Saturday).

## 0.2.1 - 2026-12-24

### Fixed
- `tools/fuzz.py` read the fuzzer's "elapsed: 7m57s" as 57 seconds (it dropped the minutes and hours), so every run longer than a minute failed the 90 % rule. Found by the first long run on Buildbot on 2026-12-20 (8 targets, 450 s each, all measured as 57 s). A test now reads `7m57s`, `1h2m3s`, `5m0s` and `0s`. Run: `tools/tests` (8 tests). Not run: a long run after the fix.

### Changed
- The shared workflows of `zystem/ci` are called at v0.1.2 (`39804df`); the short fuzz run uses its cache again (`cache: true`; v0.1.1 failed on the cache key of a repository without `go.sum`). Run: the short fuzz check of the pull request passed with the cache on 2026-12-23.
- The release is signed by the shared workflow `release-program.yml` of `zystem/ci` v0.1.2: a provenance and a bundle `<file>.intoto.jsonl` for each file, an SPDX SBOM with its attestation, `SHA256SUMS` signed with cosign (`SHA256SUMS.sigstore.json`), cosign and provenance of the image and the chart. The release notes come from the `CHANGELOG.md` section of the version, and `release.py build` stops when it is missing. The verify commands now name `--signer-workflow zystem/ci/.github/workflows/release-program.yml` (the releases 0.1.0 and 0.2.0 keep the old signer). Run: `tools/release` (11 tests). Not run: a release by the new workflow.
- Scorecard, govulncheck and golangci-lint (`go-checks`) and the short fuzz run of a pull request are now the shared workflows of `zystem/ci` v0.1.2, called by commit hash; the long fuzz run (`fuzz.yml`) and the release stay as they were. The names of the checks changed (`go-checks / govulncheck`, `go-checks / golangci-lint`, `fuzz / tools/fuzz.py`), and the branch protection of `main` must name them.

### Added
- `docs/webhook.md` (the fields of the webhook message), `docs/dependencies.md` and `docs/secrets.md`.
- `SECURITY.md`: how to report a vulnerability, answer and fix times, scope, supported versions.
- `golangci-lint` (v2.16.0) in CI as its own job; 22 findings of the first run were fixed in the code, none was
  switched off.
- `tools/fuzz.py`: one entry point for fuzzing (`--seconds`, `--corpus`, `--crashes`, `--cache`, `--junit`), used by
  the pull request run and the long run.
- `GOVERNANCE.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`.
- Release tags are signed with the maintainer's SSH key from the next release; the key and how to check it are in `SECURITY.md` and `docs/allowed_signers`.
- A DCO sign-off check of every commit of a pull request (`DCO.md`, workflow `dco`).
- `docs/`: architecture, roadmap, security requirements and assurance case; badges in the README.
- A table of every flag in the README, with its default; a test fails when it differs from `esror -h`.

## 0.2.0 - 2026-12-19

### Added
- Parsers for Logstash and Fluentd logs, with the lines they were made from and a test stand manifest for each.
- The README describes the install of the published chart and what was run in a cluster.

## 0.1.0 - 2026-12-17

First release: the parsers for Filebeat, Fluent Bit and Vector logs, Prometheus counters on `/metrics`, a webhook
message for each new kind of problem, the container image `ghcr.io/zystem/esror`, the chart
`oci://ghcr.io/zystem/charts/esror`, archives for linux amd64 and arm64 with `SHA256SUMS`, and signed build
provenance of every file.
