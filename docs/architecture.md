# Architecture

esror reads the own logs of log shippers and reports what they do not say loudly. It sends nothing to
Elasticsearch and sits on no data path: if esror stops, the shippers go on as before. This page is an
explanation of the parts; the flags are in the [README](../README.md).

```
log files / stdin ──> tail ──> cri (optional) ──> shipperlog parser ──> metrics (/metrics)
                                                          │
                                                          └──────────> notify ──> webhook
```

| Part | Package | What it does |
|---|---|---|
| main | `cmd/esror` | Reads the flags, starts one reader for each shipper and the metrics server, wires the parts together. |
| tail | `internal/tail` | Follows files that match glob patterns, polls them, handles rotation and truncation, hands out complete lines; a line longer than 4 MiB is cut. Also reads standard input. |
| cri | `internal/cri` | With `-container-log`: removes the container runtime's prefix and joins lines the runtime cut; a joined line is at most 4 MiB. |
| shipperlog | `internal/shipperlog` | One parser for each shipper (Filebeat, Fluent Bit, Vector, Logstash, Fluentd). A line becomes a finding (kind, cause, error type, field) or nothing. Where the log does not say why, the cause is `unknown`. |
| metrics | `internal/metrics` | Counters in the Prometheus text format; at most 1000 label sets, so a flood of new field names cannot grow memory without end. |
| notify | `internal/notify` | Sends a webhook message for the first finding of each kind, then one summary per `-repeat`; at most 1000 kinds are kept. The dropped event is in the message only with `-include-sample`. |

Each file has its own parser and joiner, because both keep state between lines. The program has no
third-party dependency (`go.mod` lists none).

## Where it runs

As a DaemonSet (the chart in `charts/esror`) with the node's pod logs mounted read-only, or as a plain process that
reads a file or a pipe. It listens on one port for `/metrics` and `/healthz`, which can be switched off.
