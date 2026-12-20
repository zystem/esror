package shipperlog

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// seed adds every line of the real logs under testdata/ as a starting input.
func seed(f *testing.F, files ...string) {
	f.Helper()
	for _, name := range files {
		fh, err := os.Open("testdata/" + name) //nolint:gosec // G304: a file name of this package's own test data
		if err != nil {
			f.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			f.Add(append([]byte(nil), sc.Bytes()...))
		}
		_ = fh.Close() // read only
	}
	f.Add([]byte(""))
	f.Add([]byte("{"))
	f.Add([]byte(`{"@timestamp":"x","message":"Cannot index event '"}`))
}

var (
	kinds  = map[Kind]bool{KindDropped: true, KindDropSummary: true, KindThrottled: true, KindConnect: true}
	causes = map[Cause]bool{CauseMappingConflict: true, CauseFieldLimit: true, CauseStrictMapping: true,
		CauseWriteOverload: true, CauseDiskFloodStage: true, CauseOther: true, CauseUnknown: true}
)

// checkFinding states what must hold for every finding, whatever the input was.
func checkFinding(t *testing.T, shipper string, line []byte, f Finding) {
	t.Helper()
	if f.Shipper != shipper {
		t.Fatalf("shipper = %q, want %q", f.Shipper, shipper)
	}
	if !kinds[f.Kind] || !causes[f.Cause] {
		t.Fatalf("unknown kind or cause: %+v", f)
	}
	if f.Count < 0 {
		t.Fatalf("negative count: %+v", f)
	}
	// JSON decoding turns each invalid UTF-8 byte into U+FFFD, which is 3 bytes, so a decoded
	// text can be up to three times as long as the line it came from, and not longer.
	if len(f.Sample) > 3*len(line) || len(f.Reason) > 3*len(line) {
		t.Fatalf("sample or reason longer than three times the line: %+v", f)
	}
	if f.Cause == CauseMappingConflict && (f.Field == "" || f.FieldType == "") {
		t.Fatalf("mapping_conflict without field or type: %+v", f)
	}
	_ = f.Key()
}

// fuzzShipper feeds the input to a fresh parser twice (the answer must not depend on
// anything but the input), then as the second line after a fixed first line (a parser
// that keeps state must still hold the invariants).
func fuzzShipper(f *testing.F, shipper string, files ...string) {
	seed(f, files...)
	f.Fuzz(func(t *testing.T, line []byte) {
		a, _ := New(shipper)
		b, _ := New(shipper)
		fa, oka := a.Parse(line)
		fb, okb := b.Parse(line)
		if oka != okb || fa != fb {
			t.Fatalf("not deterministic: %+v/%v vs %+v/%v", fa, oka, fb, okb)
		}
		if oka {
			checkFinding(t, shipper, line, fa)
		}
		// A stateful parser sees many lines: run the input after itself.
		if f2, ok2 := a.Parse(line); ok2 {
			checkFinding(t, shipper, line, f2)
		}
	})
}

func FuzzFilebeat(f *testing.F)  { fuzzShipper(f, Filebeat, "event_data.ndjson", "stderr_warn.ndjson") }
func FuzzFluentBit(f *testing.F) { fuzzShipper(f, FluentBit, "fluentbit.log") }
func FuzzVector(f *testing.F)    { fuzzShipper(f, Vector, "vector.log") }
func FuzzLogstash(f *testing.F)  { fuzzShipper(f, Logstash, "logstash.log") }
func FuzzFluentd(f *testing.F)   { fuzzShipper(f, Fluentd, "fluentd.log") }

// FuzzFluentBitSequence sends several lines in a row: the give-up line takes the
// reason kept from an earlier line, so order and repetition matter.
func FuzzFluentBitSequence(f *testing.F) {
	seed(f, "fluentbit.log")
	f.Add([]byte(strings.Join([]string{
		"[2026/12/16 21:21:37.329] [error] [output:es:es.0] bulk response reported errors: 1/3 items failed, first error: status=400 type='document_parsing_exception' reason='failed to parse field [status] of type [long]'; retrying 1 record(s)",
		"[2026/12/16 21:21:45.517] [error] [engine] chunk '1-1.flb' cannot be retried: task_id=0, input=tail.0 > output=es.0",
	}, "\n")))
	f.Fuzz(func(t *testing.T, data []byte) {
		p, _ := New(FluentBit)
		for _, line := range strings.Split(string(data), "\n") {
			if fd, ok := p.Parse([]byte(line)); ok {
				checkFinding(t, FluentBit, []byte(line), fd)
			}
		}
	})
}
