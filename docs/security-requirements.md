# Security requirements

What a user can and cannot expect of esror, as a reference for people who judge whether to run it. How to report a
vulnerability is in [SECURITY.md](../SECURITY.md).

## What esror protects

- **The cluster**: esror only reads files and answers on one port. It writes no file, runs no command and talks to
  nothing but the webhook the operator names.
- **Secrets in logs**: the dropped event can hold secrets, so it is in a webhook message only with
  `-include-sample` (off by default) and never in a metric label or a log line of esror.
- **The webhook URL**: it is a secret, so it is read from a file or the environment, never from a flag, which a
  process list would show.

## What esror asks of its operator

- Read access to the shippers' log files. The chart mounts the node's pod logs read-only and runs as root by default,
  because the log files of other pods are readable by root only; this needs the Pod Security level `privileged`.
- `/metrics` and `/healthz` are plain HTTP by default, with no authentication: keep the port inside the cluster
  (a NetworkPolicy), switch it off with `-metrics-listen ''`, or serve them over HTTPS with `-metrics-tls-cert` and
  `-metrics-tls-key` (TLS 1.2 or newer; the files are read again when they change). There is still no client
  authentication (no mTLS, no token). The chart mounts the certificate with `metrics.tls.existingSecret` (see the README).
- An `https` webhook URL where the message must not be read on the way. From the next release esror refuses `http://` unless `-allow-insecure-webhook` (chart: `webhook.allowInsecure`) is given; the error does not print the URL.

## What esror does not do

It does not authenticate readers of `/metrics`, does not encrypt that port, and does not check that a log line is
really written by the shipper: whoever can write to a log file can make esror report a finding. It bounds what such
a line can cost (a line of at most 4 MiB, 1000 label sets, 1000 kinds of finding) but cannot tell a forged line from a
real one.
