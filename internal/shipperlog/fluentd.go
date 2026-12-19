package shipperlog

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// fluentd reads Fluentd's text log with fluent-plugin-elasticsearch.
//
//	2026-12-19 14:19:21 +0000 [warn]: #0 dump an error event: error_class=...ElasticsearchError error="400 - Rejected by Elasticsearch" location=nil tag="app" time=... record={...}
//
// "dump an error event" is a document that Elasticsearch refused with 400: the plugin does not retry it and
// the document is lost. By default the line holds no error type and no reason; they are there only with
// `log_es_400_reason true` in the output, and without them the cause is "unknown". A 429 or a flood-stage
// block is retried and, at the default log level, not logged at all (the event is kept).
type fluentd struct{}

var (
	reFDDrop = regexp.MustCompile(`^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d [+-]\d{4}) \[\w+\]: .*dump an error event: ` +
		`error_class=\S*ElasticsearchError error="(\d+) - Rejected by Elasticsearch` +
		`(?: \[error type\]: (\S+) \[reason\]: '(.*?)')?" location=.*? record=(.*)$`)
	reFDFlush = regexp.MustCompile(`^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d [+-]\d{4}) \[\w+\]: .*failed to flush the buffer\. ` +
		`.*error="could not push logs to Elasticsearch cluster \(.*?\): (.*)"\s*$`)
	reFDHTTP = regexp.MustCompile(`^\[(\d+)\] (.*)`)
)

// fdTime reads "2026-12-19 14:19:21 +0000". It returns UTC: for a zone that is not the local one, time.Parse makes a
// new zone object on each call, so the same line would give two values that are not equal.
func fdTime(s string) time.Time {
	t, _ := time.Parse("2006-01-02 15:04:05 -0700", s)
	return t.UTC()
}

func (fluentd) Parse(line []byte) (Finding, bool) {
	if m := reFDDrop.FindSubmatch(line); m != nil {
		status, _ := strconv.Atoi(string(m[2]))
		f := Finding{Shipper: Fluentd, Time: fdTime(string(m[1])), Kind: KindDropped, Status: status, Count: 1,
			ErrorType: string(m[3]), Reason: string(m[4]), Sample: string(m[5])}
		if f.ErrorType == "" && f.Reason == "" {
			f.Cause = CauseUnknown // the default log does not say why
		} else {
			classify(&f)
		}
		return f, true
	}
	if m := reFDFlush.FindSubmatch(line); m != nil {
		why := string(m[2])
		t := fdTime(string(m[1]))
		if h := reFDHTTP.FindStringSubmatch(why); h != nil {
			if h[1] != "429" {
				return Finding{}, false // an answer of Elasticsearch that is not a refusal of the load
			}
			f := Finding{Shipper: Fluentd, Time: t, Kind: KindThrottled, Status: 429, Count: 1, Cause: CauseUnknown}
			if reRejected.MatchString(h[2]) || reFlood.MatchString(h[2]) {
				f.Reason = h[2]
				classify(&f)
				f.Reason = ""
			}
			return f, true
		}
		return Finding{Shipper: Fluentd, Time: t, Kind: KindConnect, Cause: CauseUnknown, Count: 1,
			Reason: firstLine(strings.TrimSpace(why), 200)}, true
	}
	return Finding{}, false
}
