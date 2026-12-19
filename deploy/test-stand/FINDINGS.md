# Reproduced on the test stand, 2026-12-16

Stand: a Kubernetes test cluster, namespace `esror-test`, `stand.yaml` in this folder.
Elasticsearch 9.5.8 (1 node, security off, no ingress), Filebeat 9.5.8 (filestream + ndjson).
Events were written by hand into `/logs/*.log` inside the Filebeat pod. Each result below was read once.
Not run: a cluster of two or more nodes, Elasticsearch 8.x, OpenSearch, real disk fill (the flood stage was
reached by setting the watermarks above the free space).

| # | Case | What Elasticsearch does | What Filebeat shows | Event |
|---|------|-------------------------|---------------------|-------|
| 1 | `status` is `long` in the mapping, one line sends `"not-a-number"` | 400 for that item only | stderr: `Failed to index 1 events in last 10s: events were dropped! Check the event_data log ...`. The cause and the document are only in `logs/filebeat-events-data-*.ndjson` (mode 0600, inside the pod, not in stderr). Error type here is `document_parsing_exception`. | lost, the lines around it arrive |
| 2 | 70 dynamic keys, index limit 60 | 400 `Limit of total fields [60] has been exceeded` | same: only in the event_data file | lost; the index was not even created |
| 3 | disk flood stage (watermarks set above free space) | `read_only_allow_delete` block on the index, 429 `cluster_block_exception ... flood-stage watermark` | stderr: `Elasticsearch returned error 429 Too Many Requests, throttling connection`. No word about the disk. | kept and retried, everything behind it waits; after the block was removed one earlier event was sent twice (duplicate) |
| 4 | indexing pressure limit 2 kb, one 5 KB line | 429 `es_rejected_execution_exception ... coordinating` | stderr: `failed to perform any bulk index operations: 429 Too Many Requests` | kept and retried |

Cases 3 and 4 look the same in the Filebeat console. The reason is only in the response body.

## Fluent Bit 5.2.2 and Vector 0.64.0 on the same stand, 2026-12-16

Same Elasticsearch, same lines. Manifest: `shippers.yaml`. Defaults of both were used (no retry settings changed).
Not run: Fluentd, Elastic Agent, OpenTelemetry Collector; the 429 of case 4 (indexing pressure).

| Case | Fluent Bit | Vector |
|------|-----------|--------|
| 1 mapping conflict (400 for one item) | log has index-less reason with field and type, says "retrying 1 record(s)", tries once more, then `chunk ... cannot be retried`. Document is lost; the document itself is not in the log. | log has the reason with field and type, `Not retriable; dropping the request`, then `Events dropped ... count=3`. Only 1 of the 3 was refused (2 were indexed), so the count is wrong. The document is not in the log. |
| 2 field limit | same, reason `Limit of total fields [60] has been exceeded` | same |
| 3 flood stage (per-item 429 `cluster_block_exception` inside a 200 bulk answer) | one retry after 11 s, then `cannot be retried`: **the event is lost** | `Not retriable; dropping the request`: **the event is lost at once** |

Filebeat keeps and retries the same case-3 event, so the same disk problem loses data in Fluent Bit and Vector and not in Filebeat.

## Logstash 9.5.8 on the same stand, 2026-12-17

Same Elasticsearch. Manifest: `logstash.yaml` (file input, `elasticsearch` output with the defaults; the indices
`logstash-app` with `status` as `long` and `logstash-wide` with the limit 60 were made by hand). The lines used by
the parser are in `internal/shipperlog/testdata/logstash.log`. Logstash writes its log to standard output as plain text.

| Case | What Logstash logs | Event |
|------|--------------------|-------|
| 1 mapping conflict (400 for one item) | WARN `Could not index event to Elasticsearch. {status: 400, action: [..., <the whole event>], response: {... "type" => "document_parsing_exception", "reason" => "... failed to parse field [status] of type [long] ..."}}` | lost (the dead letter queue is off by default) |
| 2 field limit | same line, reason `Limit of total fields [60] has been exceeded` | lost |
| 3 flood stage (watermarks above the free space) | **INFO**, not WARN: `Retrying failed action {status: 429, ..., error: {"type" => "cluster_block_exception", "reason" => "... flood-stage watermark ..."}}`, then `Retrying individual bulk actions ... {count: 1}`, again after 2, 4, 8, 16 s | **kept**: after the block was removed the event arrived once |
| 4 Elasticsearch stopped for a minute | WARN `Marking url as dead`, ERROR `Attempted to send a bulk request but Elasticsearch appears to be unreachable or down` and `... no living connections in the pool`, with a growing wait | kept (retried) |

A log that is read only at WARN and above misses the flood stage in Logstash. Not run: the 429 of indexing
pressure, the dead letter queue, the JSON log format, a Logstash pipeline with several workers.

## Fluentd 1.20.1 on the same stand, 2026-12-19

Image `fluent/fluentd-kubernetes-daemonset:v1.20.1-debian-elasticsearch8-1.1` (fluent-plugin-elasticsearch 5.4.4),
manifest `fluentd.yaml`, the output with the defaults (the buffer waits are shortened). The indices `fluentd-app`
(`status` as `long`) and `fluentd-wide` (limit 60) were made by hand. The lines used by the parser are in
`internal/shipperlog/testdata/fluentd.log`. The `tail` input looks for new files only every 60 s.

| Case | What Fluentd logs | Event |
|------|-------------------|-------|
| 1 mapping conflict (400) | default: WARN `dump an error event: error_class=...ElasticsearchError error="400 - Rejected by Elasticsearch" ... tag="app" ... record={...}`. **No type, no reason.** With `log_es_400_reason true`: `error="400 - Rejected by Elasticsearch [error type]: document_parsing_exception [reason]: '... failed to parse field [status] of type [long] ...'"` | lost; the document is in the line |
| 2 field limit | same two forms; the reason `Limit of total fields [60] has been exceeded` is there only with `log_es_400_reason true` | lost |
| 3 flood stage | **no line at all** at the default log level | kept; it arrived once, after the block was removed |
| 4 Elasticsearch stopped for a minute | WARN `failed to flush the buffer. retry_times=N next_retry_time=... error="could not push logs to Elasticsearch cluster (...): ... (Errno::EPERM)"`, the wait grows | kept (retried) |

With the default config esror sees that a document was lost but not why (cause `unknown`); the reason needs
`log_es_400_reason true`. It cannot see the flood stage of Fluentd at all. Not run: the debug log level (it may say
more about 429), `retry_max_times` and the line when Fluentd gives up on a chunk, `@type elasticsearch_data_stream`,
a `<label @ERROR>` that sends the events away, a Fluentd with several workers.
