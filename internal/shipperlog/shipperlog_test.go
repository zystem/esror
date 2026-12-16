package shipperlog

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

func parseFile(t *testing.T, shipper, path string) []Finding {
	t.Helper()
	p, err := New(shipper)
	if err != nil {
		t.Fatal(err)
	}
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	var out []Finding
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if f, ok := p.Parse(sc.Bytes()); ok {
			out = append(out, f)
		}
	}
	return out
}

// tally counts events by "kind/cause[/field/type]".
func tally(fs []Finding) map[string]int {
	m := map[string]int{}
	for _, f := range fs {
		k := string(f.Kind) + "/" + string(f.Cause)
		if f.Field != "" {
			k += "/" + f.Field + "/" + f.FieldType
		}
		m[k] += f.Count
	}
	return m
}

func same(t *testing.T, got, want map[string]int) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) { // fmt prints maps sorted by key
		keys := func(m map[string]int) string {
			var s []string
			for k, v := range m {
				s = append(s, fmt.Sprintf("%s=%d", k, v))
			}
			sort.Strings(s)
			return strings.Join(s, "\n  ")
		}
		t.Errorf("got:\n  %s\nwant:\n  %s", keys(got), keys(want))
	}
}

// testdata/ holds lines the shippers wrote on the test stand on 2026-12-16
// (Filebeat 9.5.8, Fluent Bit 5.2.2, Vector 0.64.0).

func TestFilebeatEventDataFile(t *testing.T) {
	got := parseFile(t, Filebeat, "testdata/event_data.ndjson")
	if len(got) != 2 {
		t.Fatalf("findings = %d, want 2", len(got))
	}
	a, b := got[0], got[1]
	if a.Kind != KindDropped || a.Cause != CauseMappingConflict || a.Field != "status" || a.FieldType != "long" ||
		a.Status != 400 || a.ErrorType != "document_parsing_exception" {
		t.Errorf("mapping conflict = %+v", a)
	}
	if !strings.Contains(a.Sample, `"status":"not-a-number"`) || !strings.Contains(a.Sample, `"msg":"BAD"`) {
		t.Errorf("sample = %q", a.Sample)
	}
	if b.Cause != CauseFieldLimit || b.Kind != KindDropped {
		t.Errorf("field limit = %+v", b)
	}
}

func TestFilebeatMainLogFile(t *testing.T) {
	same(t, tally(parseFile(t, Filebeat, "testdata/stderr_warn.ndjson")), map[string]int{
		"dropped_summary/unknown":  2,
		"throttled/unknown":        5,
		"throttled/write_overload": 8,
		"connect_error/unknown":    12,
	})
}

func TestFilebeatStrictAndFlood(t *testing.T) {
	p, _ := New(Filebeat)
	strict := `{"@timestamp":"2026-12-16T20:00:00Z","message":"Cannot index event '{\"a\":1}\n, Meta: none' (status=400): {\"type\":\"strict_dynamic_mapping_exception\",\"reason\":\"mapping set to strict, dynamic introduction of [a] within [_doc] is not allowed\"}, dropping event!"}`
	f, ok := p.Parse([]byte(strict))
	if !ok || f.Cause != CauseStrictMapping || f.Field != "a" {
		t.Errorf("strict = %+v ok=%v", f, ok)
	}
	flood := `{"@timestamp":"2026-12-16T20:00:00Z","message":"failed to publish events: 429 Too Many Requests: {\"error\":{\"type\":\"cluster_block_exception\",\"reason\":\"index [x] blocked by: [TOO_MANY_REQUESTS/12/disk usage exceeded flood-stage watermark\"}}"}`
	f, ok = p.Parse([]byte(flood))
	if !ok || f.Kind != KindThrottled || f.Cause != CauseDiskFloodStage {
		t.Errorf("flood = %+v ok=%v", f, ok)
	}
}

func TestFluentBitLog(t *testing.T) {
	// Three events were given up on; the flood stage was also seen twice as a retried 429.
	same(t, tally(parseFile(t, FluentBit, "testdata/fluentbit.log")), map[string]int{
		"dropped_event/mapping_conflict/status/long": 1,
		"dropped_event/field_limit":                  1,
		"dropped_event/disk_flood_stage":             1,
		"throttled/disk_flood_stage":                 2,
	})
}

func TestVectorLog(t *testing.T) {
	// Vector's own summary counts 3+1+1 events: it counts whole requests, so the 3 of the
	// conflict is more than the one event that was refused.
	same(t, tally(parseFile(t, Vector, "testdata/vector.log")), map[string]int{
		"dropped_event/mapping_conflict/status/long": 1,
		"dropped_event/field_limit":                  1,
		"dropped_event/disk_flood_stage":             1,
		"dropped_summary/unknown":                    5,
	})
}

func TestNotFindings(t *testing.T) {
	for _, shipper := range []string{Filebeat, FluentBit, Vector} {
		p, _ := New(shipper)
		for _, l := range []string{
			``, `not json`, `{"message":""}`,
			`{"log.level":"info","@timestamp":"2026-12-16T19:38:55.511Z","message":"Starting metrics logging every 30s"}`,
			`[2026/12/16 21:19:22.193] [ info] [output:es:es.0] worker #0 started`,
			`2026-12-16T21:20:56.959Z  INFO vector::app: Log level is enabled. level="info"`,
		} {
			if f, ok := p.Parse([]byte(l)); ok {
				t.Errorf("%s: %q gave %+v", shipper, l, f)
			}
		}
	}
}

func TestUnknownShipper(t *testing.T) {
	if _, err := New("logstash"); err == nil {
		t.Fatal("want an error")
	}
}
