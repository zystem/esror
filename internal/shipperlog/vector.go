package shipperlog

import (
	"regexp"
	"strconv"
	"time"
)

// vector reads Vector's text log. "Not retriable; dropping the request" carries the
// reason; "Events dropped" carries Vector's own count (of the whole request, so it
// can be larger than the number of refused events).
type vector struct{}

var (
	reVecDrop = regexp.MustCompile(`^(\S+)\s+ERROR sink\{[^}]*component_id=(\S+) [^}]*\}.*vector::sinks::util::retries: ` +
		`Not retriable; dropping the request\. reason="error type: ([^,]+), reason: (.*)"\s*$`)
	reVecSummary = regexp.MustCompile(`^(\S+)\s+ERROR sink\{[^}]*component_id=(\S+) [^}]*\}.*component_events_dropped: ` +
		`Events dropped intentional=false count=(\d+)`)
)

func (vector) Parse(line []byte) (Finding, bool) {
	if m := reVecDrop.FindSubmatch(line); m != nil {
		t, _ := time.Parse(time.RFC3339Nano, string(m[1]))
		f := Finding{Shipper: Vector, Time: t, Kind: KindDropped, ErrorType: string(m[3]),
			Reason: string(m[4]), Count: 1}
		classify(&f)
		return f, true
	}
	if m := reVecSummary.FindSubmatch(line); m != nil {
		t, _ := time.Parse(time.RFC3339Nano, string(m[1]))
		n, _ := strconv.Atoi(string(m[3]))
		return Finding{Shipper: Vector, Time: t, Kind: KindDropSummary, Cause: CauseUnknown, Count: n}, true
	}
	return Finding{}, false
}
