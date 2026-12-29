# Assurance case

Why esror is believed to be secure enough for what it does, and where it is not. It is an argument, not a proof;
every claim names the file or the check that keeps it true. Requirements are in
[security-requirements.md](security-requirements.md), the parts in [architecture.md](architecture.md).

## Threats

The input is untrusted: a log file that any workload on the node may influence (an application can write a line that a
shipper copies into its own log). The output is a counter, a log line and a webhook message.

| Threat | What keeps it down |
|---|---|
| A crafted line crashes or stalls the parser | Parsers use Go regular expressions (RE2, linear time) and bounded line length; each parser, the line reader and the CRI joiner has a fuzz target and a seed corpus (`FuzzXxx` in `internal/shipperlog`), run on every pull request (240 s) and weekly on CiNim. |
| A flood of distinct field names grows memory | At most 1000 label sets (`internal/metrics`) and 1000 kinds of finding (`internal/notify`); a line is at most 4 MiB. |
| The dropped event leaks a secret | Off by default; only with `-include-sample`, only in the first webhook message. |
| The webhook URL leaks | Read from a file or the environment; not a flag. |
| A compromised esror reaches the cluster | Read-only root filesystem, no capabilities, no privilege escalation, `RuntimeDefault` seccomp, a memory limit; the image is built from `scratch` (`charts/esror/values.yaml`, `Dockerfile`). It does hold read access to the node's pod logs. |
| A vulnerable dependency | None: no third-party module. `govulncheck` runs on every pull request and on a schedule. |
| A tampered release | Signed build provenance of every file, the image and the chart; checked by the release job ([README](../README.md), Releases). |

## Secure design principles

- **Least privilege**: read access to logs, no write access to anything, capabilities dropped.
- **Minimal attack surface**: one port, the only network input is requests to two HTTP paths; no shell, no
  command, no plugin.
- **Fail visible**: a line that no parser knows is ignored and counted in `esror_lines_total`; a webhook that cannot be
  reached is counted in `esror_webhook_failures_total`.
- **Economy of mechanism**: about 1500 lines of Go, the standard library only.

## Input validation

A parser reads a line with a regular expression and takes only what the pattern names (a status, an error type, a field
name and type, a count); a line that does not match gives no finding, and a number that does not parse counts as zero.
The patterns are not anchored to the whole line, because shippers put timestamps and prefixes before the part that
matters. Command-line flags are checked at start (an unknown shipper name is an error, exit code 2). The fuzz targets
check that no input makes a parser, the line reader or the CRI joiner panic.

## Hardening

Go is memory-safe and the program has no `unsafe` or cgo code. The build is `CGO_ENABLED=0 -trimpath`. CI runs
`golangci-lint` (with `gosec` and `staticcheck`), `govulncheck`, the race detector and the fuzz targets.

## Known gaps

`/metrics` has no authentication, and TLS is off unless `-metrics-tls-cert` and `-metrics-tls-key` are given (the chart sets them with `metrics.tls.enabled`). The chart runs as root by default. Statement coverage is 94.3 % (measured on 2026-12-26 with
`go test -race -coverprofile`). Tags are signed from 0.2.1 on; the workflow does not check the tag's signature. See the [roadmap](roadmap.md).
