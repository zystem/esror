package shipperlog

import (
	"encoding/json"
	"regexp"
	"strconv"
	"time"
)

// filebeat reads Filebeat's JSON log and its event_data log.
type filebeat struct{}

type fbLine struct {
	Time    string `json:"@timestamp"`
	Message string `json:"message"`
}

var (
	reFBDropped  = regexp.MustCompile(`(?s)^Cannot index event '(.*)\n?, Meta: [^']*' \(status=(\d+)\): (.*), dropping event!$`)
	reFBSummary  = regexp.MustCompile(`^Failed to index (\d+) events in last \d+s: events were dropped!`)
	reFBThrottle = regexp.MustCompile(`429 Too Many Requests`)
	reFBConnect  = regexp.MustCompile(`^(Failed to connect to backoff|Error dialing)`)
)

func (filebeat) Parse(line []byte) (f Finding, ok bool) {
	var l fbLine
	if json.Unmarshal(line, &l) != nil || l.Message == "" {
		return f, false
	}
	t, _ := time.Parse(time.RFC3339Nano, l.Time)
	msg := l.Message

	if m := reFBDropped.FindStringSubmatch(msg); m != nil {
		status, _ := strconv.Atoi(m[2])
		f = Finding{Shipper: Filebeat, Time: t, Kind: KindDropped, Status: status, Count: 1, Sample: m[1]}
		var e struct{ Type, Reason string }
		_ = json.Unmarshal([]byte(m[3]), &e)
		f.ErrorType, f.Reason = e.Type, e.Reason
		classify(&f)
		return f, true
	}
	if m := reFBSummary.FindStringSubmatch(msg); m != nil {
		n, _ := strconv.Atoi(m[1])
		return Finding{Shipper: Filebeat, Time: t, Kind: KindDropSummary, Cause: CauseUnknown, Count: n}, true
	}
	if reFBThrottle.MatchString(msg) {
		f = Finding{Shipper: Filebeat, Time: t, Kind: KindThrottled, Status: 429, Count: 1, Cause: CauseUnknown}
		if reRejected.MatchString(msg) || reFlood.MatchString(msg) {
			f.Reason = msg
			classify(&f)
			f.Reason = ""
		}
		return f, true
	}
	if reFBConnect.MatchString(msg) {
		return Finding{Shipper: Filebeat, Time: t, Kind: KindConnect, Cause: CauseUnknown, Count: 1,
			Reason: firstLine(msg, 200)}, true
	}
	return f, false
}
