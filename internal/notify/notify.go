// Package notify sends findings to a webhook: the first one of each kind at once,
// the rest as one summary per repeat interval, so a flood of lines is one message.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/zystem/esror/internal/shipperlog"
)

const maxKeys = 1000 // bound on distinct kinds of findings kept in memory

type group struct {
	last    time.Time // when a message about this key was sent
	pending int       // events seen since then
	first   shipperlog.Finding
}

type Notifier struct {
	url           string
	client        *http.Client
	repeat        time.Duration
	includeSample bool
	log           *slog.Logger
	now           func() time.Time
	mu            sync.Mutex
	groups        map[string]*group
	OnSendFailure func()
}

func New(url string, client *http.Client, repeat time.Duration, includeSample bool, log *slog.Logger) *Notifier {
	return &Notifier{url: url, client: client, repeat: repeat, includeSample: includeSample,
		log: log, now: time.Now, groups: map[string]*group{}}
}

// Observe records a finding and sends a message when it is the first of its kind
// or the first since the repeat interval.
func (n *Notifier) Observe(ctx context.Context, f shipperlog.Finding) {
	if f.Kind == shipperlog.KindDropSummary {
		return // the per-event lines carry the detail; the summary only goes to metrics
	}
	n.mu.Lock()
	k := f.Key()
	g := n.groups[k]
	if g == nil {
		if len(n.groups) >= maxKeys {
			n.mu.Unlock()
			return
		}
		g = &group{first: f}
		n.groups[k] = g
	}
	g.pending += f.Count
	send := g.last.IsZero()
	var msg message
	if send {
		msg = n.build(g, false)
		g.last, g.pending = n.now(), 0
	}
	n.mu.Unlock()
	if send {
		n.post(ctx, msg)
	}
}

// Flush sends a summary for every kind that has unreported events and whose repeat
// interval has passed. Call it from a ticker.
func (n *Notifier) Flush(ctx context.Context) {
	n.mu.Lock()
	var out []message
	keys := make([]string, 0, len(n.groups))
	for k := range n.groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := n.groups[k]
		if g.pending > 0 && n.now().Sub(g.last) >= n.repeat {
			out = append(out, n.build(g, true))
			g.last, g.pending = n.now(), 0
		}
	}
	n.mu.Unlock()
	for _, m := range out {
		n.post(ctx, m)
	}
}

type message struct {
	Text    string         `json:"text"`
	Finding findingPayload `json:"finding"`
}

type findingPayload struct {
	Shipper   string `json:"shipper"`
	Kind      string `json:"kind"`
	Cause     string `json:"cause"`
	ErrorType string `json:"error_type,omitempty"`
	Field     string `json:"field,omitempty"`
	FieldType string `json:"field_type,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Events    int    `json:"events"`
	Repeat    bool   `json:"repeat"`
	Sample    string `json:"sample,omitempty"`
}

func (n *Notifier) build(g *group, repeat bool) message {
	f := g.first
	p := findingPayload{Shipper: f.Shipper, Kind: string(f.Kind), Cause: string(f.Cause), ErrorType: f.ErrorType, Field: f.Field,
		FieldType: f.FieldType, Reason: f.Reason, Events: g.pending, Repeat: repeat}
	if n.includeSample && !repeat {
		p.Sample = f.Sample
	}
	return message{Text: text(p), Finding: p}
}

func text(p findingPayload) string {
	what := fmt.Sprintf("esror: %s %s (%s)", p.Shipper, p.Kind, p.Cause)
	if p.Field != "" {
		what += fmt.Sprintf(", field %q", p.Field)
		if p.FieldType != "" {
			what += " of type " + p.FieldType
		}
	}
	if p.Repeat {
		return fmt.Sprintf("%s: %d more since the last message", what, p.Events)
	}
	return what
}

func (n *Notifier) post(ctx context.Context, m message) {
	body, _ := json.Marshal(m)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.url, bytes.NewReader(body))
	if err != nil {
		n.fail(err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		n.fail(err)
		return
	}
	defer func() { _ = resp.Body.Close() }() // the answer was read (or not needed); a failed close changes nothing
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode/100 != 2 {
		n.fail(fmt.Errorf("webhook answered %d", resp.StatusCode))
	}
}

func (n *Notifier) fail(err error) {
	n.log.Error("webhook failed", "err", err.Error())
	if n.OnSendFailure != nil {
		n.OnSendFailure()
	}
}
