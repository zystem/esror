package metrics

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestIncAddGet(t *testing.T) {
	r := New()
	r.Inc("a_total")
	r.Add("a_total", 4)
	r.Inc("b_total", "shipper", "vector", "kind", "dropped_event")
	r.Add("b_total", 2, "shipper", "vector", "kind", "dropped_event")
	r.Inc("b_total", "shipper", "filebeat", "kind", "dropped_event")
	for _, c := range []struct {
		name   string
		labels []string
		want   uint64
	}{
		{"a_total", nil, 5},
		{"b_total", []string{"shipper", "vector", "kind", "dropped_event"}, 3},
		{"b_total", []string{"shipper", "filebeat", "kind", "dropped_event"}, 1},
		{"b_total", []string{"shipper", "fluentd", "kind", "dropped_event"}, 0},
		{"missing_total", nil, 0},
	} {
		if got := r.Get(c.name, c.labels...); got != c.want {
			t.Errorf("Get(%s, %v) = %d, want %d", c.name, c.labels, got, c.want)
		}
	}
}

func TestWriteText(t *testing.T) {
	r := New()
	r.Describe("b_total", "Things.")
	r.Inc("b_total", "x", "2")
	r.Inc("b_total", "x", "1")
	r.Inc("a_total")
	var buf bytes.Buffer
	r.WriteText(&buf)
	want := "# HELP a_total \n# TYPE a_total counter\na_total 1\n" +
		"# HELP b_total Things.\n# TYPE b_total counter\n" +
		"b_total{x=\"1\"} 1\nb_total{x=\"2\"} 1\n"
	if buf.String() != want {
		t.Errorf("WriteText =\n%q\nwant\n%q", buf.String(), want)
	}
}

func TestLabelValueIsQuoted(t *testing.T) {
	r := New()
	r.Inc("c_total", "field", "a\"b\\c\nd")
	var buf bytes.Buffer
	r.WriteText(&buf)
	if !strings.Contains(buf.String(), `c_total{field="a\"b\\c\nd"} 1`) {
		t.Errorf("label value not escaped: %q", buf.String())
	}
}

func TestOddLabelIsIgnored(t *testing.T) {
	r := New()
	r.Inc("d_total", "k", "v", "dangling")
	if got := r.Get("d_total", "k", "v"); got != 1 {
		t.Errorf("a trailing key without a value changed the series: got %d", got)
	}
}

func TestSeriesAreBounded(t *testing.T) {
	r := New()
	for i := 0; i < maxSeries+50; i++ {
		r.Inc("e_total", "index", fmt.Sprintf("idx-%d", i))
	}
	var buf bytes.Buffer
	r.WriteText(&buf)
	lines := strings.Count(buf.String(), "\ne_total{") + strings.Count(buf.String(), "\ne_total ")
	if lines > maxSeries+1 {
		t.Errorf("%d series, want at most %d (the bound plus the overflow series)", lines, maxSeries+1)
	}
	if got := r.Get("e_total", "index", "other"); got != 50 {
		t.Errorf("overflow series = %d, want 50", got)
	}
	// a series that exists keeps counting under its own labels
	r.Inc("e_total", "index", "idx-0")
	if got := r.Get("e_total", "index", "idx-0"); got != 2 {
		t.Errorf("existing series = %d, want 2", got)
	}
}

func TestConcurrentUse(t *testing.T) {
	r := New()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				r.Inc("f_total", "w", "x")
				r.Describe("f_total", "F.")
				var buf bytes.Buffer
				r.WriteText(&buf)
			}
		}()
	}
	wg.Wait()
	if got := r.Get("f_total", "w", "x"); got != 1600 {
		t.Errorf("f_total = %d, want 1600", got)
	}
}
