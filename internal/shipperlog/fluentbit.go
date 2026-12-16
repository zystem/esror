package shipperlog

import (
	"regexp"
	"strconv"
	"time"
)

// fluentBit reads Fluent Bit's text log. Its bulk error line names the reason and
// says "retrying", and a later line says the chunk "cannot be retried" (given up,
// data lost). The reason is kept until the give-up line, per output.
type fluentBit struct {
	pending map[string]Finding // by output name, e.g. "es.0"
}

func newFluentBit() *fluentBit { return &fluentBit{pending: map[string]Finding{}} }

var (
	reFBTBulk = regexp.MustCompile(`\[(\d{4}/\d\d/\d\d \d\d:\d\d:\d\d\.\d+)\] \[error\] \[output:es:(es\.\d+)\] ` +
		`bulk response reported errors: \d+/\d+ items failed, first error: status=(\d+) type='([^']*)' reason='(.*)'; retrying (\d+) record\(s\)`)
	reFBTGiveUp = regexp.MustCompile(`\[(\d{4}/\d\d/\d\d \d\d:\d\d:\d\d\.\d+)\] \[error\] \[engine\] chunk '[^']*' cannot be retried: ` +
		`task_id=\d+, input=\S+ > output=(\S+)`)
)

func fbTime(s string) time.Time {
	t, _ := time.Parse("2006/01/02 15:04:05.000", s)
	return t
}

func (p *fluentBit) Parse(line []byte) (Finding, bool) {
	if m := reFBTBulk.FindSubmatch(line); m != nil {
		status, _ := strconv.Atoi(string(m[3]))
		n, _ := strconv.Atoi(string(m[6]))
		f := Finding{Shipper: FluentBit, Time: fbTime(string(m[1])), Kind: KindDropped, Status: status,
			ErrorType: string(m[4]), Reason: string(m[5]), Count: n}
		classify(&f)
		out := string(m[2])
		if status == 429 {
			// Retried; it becomes a loss only if a give-up line follows. Report the pressure now.
			p.pending[out] = f
			f.Kind = KindThrottled
			return f, true
		}
		p.pending[out] = f
		return Finding{}, false
	}
	if m := reFBTGiveUp.FindSubmatch(line); m != nil {
		out := string(m[2])
		f, ok := p.pending[out]
		delete(p.pending, out)
		if !ok {
			return Finding{Shipper: FluentBit, Time: fbTime(string(m[1])), Kind: KindDropped,
				Cause: CauseUnknown, Count: 1}, true
		}
		f.Kind = KindDropped
		f.Time = fbTime(string(m[1]))
		return f, true
	}
	return Finding{}, false
}
