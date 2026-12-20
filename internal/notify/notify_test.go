package notify

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/zystem/esror/internal/shipperlog"
)

type hook struct {
	mu   sync.Mutex
	msgs []message
}

func newHook(t *testing.T, status int) (*hook, string) {
	h := &hook{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m message
		if err := json.Unmarshal(b, &m); err != nil {
			t.Errorf("webhook body is not JSON: %v", err)
		}
		h.mu.Lock()
		h.msgs = append(h.msgs, m)
		h.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(s.Close)
	return h, s.URL
}

var conflict = shipperlog.Finding{Shipper: "filebeat", Kind: shipperlog.KindDropped, Cause: shipperlog.CauseMappingConflict,
	Field: "status", FieldType: "long", Count: 1, Sample: `{"secret":"x"}`}

func TestFirstAtOnceThenOneSummary(t *testing.T) {
	h, url := newHook(t, 200)
	now := time.Unix(1000, 0)
	n := New(url, http.DefaultClient, time.Hour, false, slog.New(slog.DiscardHandler))
	n.now = func() time.Time { return now }
	ctx := context.Background()

	n.Observe(ctx, conflict)
	for i := 0; i < 5; i++ {
		n.Observe(ctx, conflict)
	}
	if len(h.msgs) != 1 || h.msgs[0].Finding.Repeat {
		t.Fatalf("want one first message, got %+v", h.msgs)
	}
	n.Flush(ctx)
	if len(h.msgs) != 1 {
		t.Fatal("no summary before the repeat interval")
	}
	now = now.Add(time.Hour)
	n.Flush(ctx)
	if len(h.msgs) != 2 || !h.msgs[1].Finding.Repeat || h.msgs[1].Finding.Events != 5 {
		t.Fatalf("want a summary of 5, got %+v", h.msgs)
	}
	n.Flush(ctx)
	if len(h.msgs) != 2 {
		t.Fatal("nothing pending, nothing sent")
	}
}

func TestSampleOnlyWhenAsked(t *testing.T) {
	for _, include := range []bool{false, true} {
		h, url := newHook(t, 200)
		n := New(url, http.DefaultClient, time.Hour, include, slog.New(slog.DiscardHandler))
		n.Observe(context.Background(), conflict)
		got := h.msgs[0].Finding.Sample
		if include && got == "" || !include && got != "" {
			t.Errorf("include=%v sample=%q", include, got)
		}
	}
}

func TestDifferentFieldsAreDifferentMessages(t *testing.T) {
	h, url := newHook(t, 200)
	n := New(url, http.DefaultClient, time.Hour, false, slog.New(slog.DiscardHandler))
	other := conflict
	other.Field = "user_id"
	n.Observe(context.Background(), conflict)
	n.Observe(context.Background(), other)
	if len(h.msgs) != 2 {
		t.Fatalf("messages = %d, want 2", len(h.msgs))
	}
}

func TestFailureIsReported(t *testing.T) {
	_, url := newHook(t, 500)
	n := New(url, http.DefaultClient, time.Hour, false, slog.New(slog.DiscardHandler))
	failed := 0
	n.OnSendFailure = func() { failed++ }
	n.Observe(context.Background(), conflict)
	if failed != 1 {
		t.Fatalf("failures = %d, want 1", failed)
	}
}

func TestSummaryLineIsNotNotified(t *testing.T) {
	h, url := newHook(t, 200)
	n := New(url, http.DefaultClient, time.Hour, false, slog.New(slog.DiscardHandler))
	n.Observe(context.Background(), shipperlog.Finding{Kind: shipperlog.KindDropSummary, Count: 3})
	if len(h.msgs) != 0 {
		t.Fatal("the summary line goes to metrics only")
	}
}
