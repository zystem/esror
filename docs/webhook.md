# The webhook message

A reference for what esror sends to the webhook URL (`ESROR_WEBHOOK_URL` or `-webhook-url-file`). Nothing is sent
without a URL. How often is set by `-repeat` (default 1 h): the first finding of each kind is sent at once, and
later ones of the same kind are counted and sent as one summary per `-repeat`.

The message is an HTTP `POST` with `Content-Type: application/json` and this body:

```json
{
  "text": "esror: filebeat dropped_event (mapping_conflict), field \"status\" of type long",
  "finding": {
    "shipper": "filebeat",
    "kind": "dropped_event",
    "cause": "mapping_conflict",
    "error_type": "document_parsing_exception",
    "field": "status",
    "field_type": "long",
    "reason": "failed to parse field [status] of type [long] ...",
    "events": 1,
    "repeat": false
  }
}
```

An example, shortened; the values come from the shipper's log line. A reply with a status other than 2xx, or no
reply, is logged and counted in `esror_webhook_failures_total`.

| Field | Meaning |
|---|---|
| `text` | One line for a person; a chat service shows it as it is. A summary says "N more since the last message". |
| `finding.shipper` | `filebeat`, `fluent-bit`, `vector`, `logstash` or `fluentd`. |
| `finding.kind` | `dropped_event`, `throttled` or `connect_error`. |
| `finding.cause` | `mapping_conflict`, `field_limit`, `strict_mapping`, `write_overload`, `disk_flood_stage`, `other` or `unknown` (the log does not say). |
| `finding.error_type`, `reason` | The Elasticsearch error type and reason, when the log has them; left out otherwise. |
| `finding.field`, `field_type` | The field and its mapping type for a mapping conflict; left out otherwise. |
| `finding.events` | Events covered (a lower bound where the shipper does not count). |
| `finding.repeat` | `true` for a summary of repeated findings, `false` for the first of a kind. |
| `finding.sample` | The dropped event itself. Present only with `-include-sample`, and only in the first message of a kind; it may hold secrets. |
