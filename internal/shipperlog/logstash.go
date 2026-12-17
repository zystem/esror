package shipperlog

import (
	"regexp"
	"strconv"
	"time"
)

// logstash reads Logstash's plain text log (the default of log4j2; the JSON log format is not read).
//
//	[2026-12-17T21:24:27,688][WARN ][logstash.outputs.elasticsearch][main][<id>] Could not index event to Elasticsearch. {status: 400, action: [...], response: {...}}
//
// "Could not index event" is a refusal that Logstash gives up on (a 400 or a 404; the event is lost unless the
// dead letter queue is on). A 429 is retried for ever and is logged at INFO as "Retrying failed action".
type logstash struct{}

const lsOutput = `^\[([^\]]+)\]\[(\w+)\s*\]\[logstash\.outputs\.elasticsearch\]`

var (
	// The action holds the event, which may hold any text, so the greedy ".*" takes the last "], response:".
	reLSDrop = regexp.MustCompile(lsOutput + `.*\] Could not index event to Elasticsearch\. \{status: (\d+), action: \[(.*)\], ` +
		`response: \{"[a-z_]+" => \{"status" => (\d+), "error" => \{"type" => "((?:[^"\\]|\\.)*)", "reason" => "((?:[^"\\]|\\.)*)"`)
	reLSRetry = regexp.MustCompile(lsOutput + `.*\] Retrying failed action \{status: (\d+), action: \[.*\], ` +
		`error: \{"type" => "((?:[^"\\]|\\.)*)", "reason" => "((?:[^"\\]|\\.)*)"`)
	reLSConnect = regexp.MustCompile(lsOutput + `.*\] Attempted to send a bulk request but (Elasticsearch appears to be unreachable or down|there are no living connections)`)
)

// lsTime reads "2026-12-17T21:24:27,688". The log has no zone; UTC is taken (Logstash in a container runs in UTC).
func lsTime(s string) time.Time {
	t, _ := time.Parse("2006-01-02T15:04:05,000", s)
	return t
}

// unescape reads text that Logstash printed between double quotes; if it is not valid, it is returned as it is.
func unescape(s string) string {
	if u, err := strconv.Unquote(`"` + s + `"`); err == nil {
		return u
	}
	return s
}

func (logstash) Parse(line []byte) (Finding, bool) {
	if m := reLSDrop.FindSubmatch(line); m != nil {
		status, _ := strconv.Atoi(string(m[5]))
		f := Finding{Shipper: Logstash, Time: lsTime(string(m[1])), Kind: KindDropped, Status: status, Count: 1,
			ErrorType: unescape(string(m[6])), Reason: unescape(string(m[7])), Sample: string(m[4])}
		classify(&f)
		return f, true
	}
	if m := reLSRetry.FindSubmatch(line); m != nil {
		status, _ := strconv.Atoi(string(m[3]))
		if status != 429 {
			return Finding{}, false
		}
		f := Finding{Shipper: Logstash, Time: lsTime(string(m[1])), Kind: KindThrottled, Status: status, Count: 1,
			Cause: CauseUnknown, ErrorType: unescape(string(m[4])), Reason: unescape(string(m[5]))}
		if f.ErrorType == "es_rejected_execution_exception" || f.ErrorType == "cluster_block_exception" ||
			reRejected.MatchString(f.Reason) || reFlood.MatchString(f.Reason) {
			classify(&f)
		}
		return f, true
	}
	if m := reLSConnect.FindSubmatch(line); m != nil {
		return Finding{Shipper: Logstash, Time: lsTime(string(m[1])), Kind: KindConnect, Cause: CauseUnknown, Count: 1,
			Reason: firstLine(string(m[3]), 200)}, true
	}
	return Finding{}, false
}
