package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSplitSpec(t *testing.T) {
	for spec, want := range map[string][2]string{
		"/logs/*":                 {"filebeat", "/logs/*"},
		"-":                       {"filebeat", "-"},
		"vector:/var/log/v.log":   {"vector", "/var/log/v.log"},
		"logstash:/var/log/l.log": {"logstash", "/var/log/l.log"},
		"fluentd:/var/log/f.log":  {"fluentd", "/var/log/f.log"},
		"fluent-bit:-":            {"fluent-bit", "-"},
		"filebeat:/x":             {"filebeat", "/x"},
	} {
		s, p := splitSpec(spec)
		if s != want[0] || p != want[1] {
			t.Errorf("%q = %q %q, want %v", spec, s, p, want)
		}
	}
}

func TestLooksLikeShipper(t *testing.T) {
	for spec, want := range map[string]bool{
		"logstach:/x": true, "fluentbit:-": true,
		"/logs/*": false, "-": false, "./a:b": false, "/var/log/a:b.log": false,
	} {
		if got := looksLikeShipper(spec); got != want {
			t.Errorf("%q = %v, want %v", spec, got, want)
		}
	}
}

func TestCount(t *testing.T) {
	for in, want := range map[int]uint64{-5: 0, 0: 0, 1: 1, 42: 42} {
		if got := count(in); got != want {
			t.Errorf("count(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestWebhookURL(t *testing.T) {
	t.Setenv("ESROR_WEBHOOK_URL", "https://env.example/hook")
	if got, err := webhookURL("", false); err != nil || got != "https://env.example/hook" {
		t.Errorf("from the environment: %q, %v", got, err)
	}
	f := filepath.Join(t.TempDir(), "url")
	if err := os.WriteFile(f, []byte("  https://file.example/hook\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := webhookURL(f, false); err != nil || got != "https://file.example/hook" {
		t.Errorf("from the file (the file wins and is trimmed): %q, %v", got, err)
	}
	if _, err := webhookURL(filepath.Join(t.TempDir(), "missing"), false); err == nil {
		t.Error("a missing file must be an error")
	}
}

func TestWebhookURLScheme(t *testing.T) {
	for _, c := range []struct {
		url      string
		insecure bool
		ok       bool
	}{
		{"https://hooks.example/x", false, true},
		{"https://hooks.example/x", true, true},
		{"http://hooks.example/x", false, false},
		{"http://hooks.example/x", true, true},
		{"ftp://hooks.example/x", true, false},
		{"hooks.example/x", true, false},
		{"https://", true, false},
		{"", false, true}, // no webhook is not an error
	} {
		t.Setenv("ESROR_WEBHOOK_URL", c.url)
		got, err := webhookURL("", c.insecure)
		if (err == nil) != c.ok {
			t.Errorf("%q insecure=%v: error %v, want ok=%v", c.url, c.insecure, err, c.ok)
		}
		if err != nil && c.url != "" && strings.Contains(err.Error(), c.url) {
			t.Errorf("the error holds the URL, which is a secret: %v", err)
		}
		if err == nil && got != c.url {
			t.Errorf("%q: got %q", c.url, got)
		}
	}
}

func TestRunRefusesHTTPWebhook(t *testing.T) {
	hookFile := filepath.Join(t.TempDir(), "hook-url")
	if err := os.WriteFile(hookFile, []byte("http://hooks.example/secret-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	code := run(context.Background(), []string{"-file", "-", "-metrics-listen", "", "-webhook-url-file", hookFile}, strings.NewReader(""), io.Discard, &errOut, nil)
	if code != 2 || !strings.Contains(errOut.String(), "-allow-insecure-webhook") || strings.Contains(errOut.String(), "secret-token") {
		t.Errorf("code %d, error output %q", code, errOut.String())
	}
}

func TestRunSmallCommands(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"version"}, strings.NewReader(""), &out, &errOut, nil); code != 0 || !strings.HasPrefix(out.String(), "esror ") {
		t.Errorf("version: code %d, output %q", code, out.String())
	}
	for name, c := range map[string]struct {
		args []string
		want int
		msg  string
	}{
		"help":           {[]string{"-h"}, 0, "-metrics-listen"},
		"unknown flag":   {[]string{"-nope"}, 2, "flag provided but not defined"},
		"no file":        {nil, 2, "no -file given"},
		"missing hook":   {[]string{"-file", "-", "-webhook-url-file", filepath.Join(t.TempDir(), "none")}, 2, "webhook url"},
		"shipper typo":   {[]string{"-file", "logstach:/x", "-metrics-listen", ""}, 2, "unknown shipper"},
		"bad listen":     {[]string{"-file", "-", "-metrics-listen", "256.0.0.1:1"}, 1, "metrics server"},
		"empty stdin ok": {[]string{"-file", "vector:-", "-metrics-listen", ""}, 0, "esror started"},
	} {
		out.Reset()
		errOut.Reset()
		code := run(context.Background(), c.args, strings.NewReader(""), &out, &errOut, nil)
		if code != c.want || !strings.Contains(errOut.String(), c.msg) {
			t.Errorf("%s: code %d (want %d), error output %q (want it to contain %q)", name, code, c.want, errOut.String(), c.msg)
		}
	}
}

func TestListenAddressInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	var errOut bytes.Buffer
	code := run(context.Background(), []string{"-file", "-", "-metrics-listen", ln.Addr().String()}, strings.NewReader(""), io.Discard, &errOut, nil)
	if code != 1 || !strings.Contains(errOut.String(), "metrics server") {
		t.Errorf("code %d, error output %q", code, errOut.String())
	}
}

// started runs the program in the background and returns the address of its metrics server.
type started struct {
	addr string
	done chan int
}

func start(t *testing.T, ctx context.Context, stdin io.Reader, args ...string) *started {
	t.Helper()
	s := &started{done: make(chan int, 1)}
	ready := make(chan string, 1)
	go func() {
		s.done <- run(ctx, append(args, "-metrics-listen", "127.0.0.1:0"), stdin, io.Discard, io.Discard, func(a string) { ready <- a })
	}()
	select {
	case s.addr = <-ready:
	case code := <-s.done:
		t.Fatalf("the program ended with code %d before it listened", code)
	case <-time.After(10 * time.Second):
		t.Fatal("the metrics server did not start")
	}
	return s
}

func (s *started) get(t *testing.T, path string) string {
	t.Helper()
	resp, err := http.Get("http://" + s.addr + path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// waitFor polls /metrics until it holds want.
func (s *started) waitFor(t *testing.T, want string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		m := s.get(t, "/metrics")
		if strings.Contains(m, want) {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("/metrics never held %q:\n%s", want, m)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s *started) wait(t *testing.T) int {
	t.Helper()
	select {
	case code := <-s.done:
		return code
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not stop")
		return -1
	}
}

func firstLine(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "internal", "shipperlog", "testdata", name)) //nolint:gosec // G304: a fixed folder of the repository and a name written in this file
	if err != nil {
		t.Fatal(err)
	}
	return strings.SplitN(string(b), "\n", 2)[0]
}

func TestStandardInputFindingMetricsAndWebhook(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
	}))
	defer hook.Close()
	hookFile := filepath.Join(t.TempDir(), "hook-url")
	if err := os.WriteFile(hookFile, []byte(hook.URL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	pr, pw := io.Pipe()
	s := start(t, context.Background(), pr, "-file", "-", "-webhook-url-file", hookFile, "-allow-insecure-webhook") // the test server is plain HTTP
	if got := strings.TrimSpace(s.get(t, "/healthz")); got != "ok" {
		t.Errorf("/healthz = %q", got)
	}
	line := firstLine(t, "event_data.ndjson")
	if _, err := pw.Write([]byte(line + "\nnot a finding\n")); err != nil {
		t.Fatal(err)
	}
	m := s.waitFor(t, "esror_lines_total 2")
	if !strings.Contains(m, `esror_findings_total{shipper="filebeat",kind="dropped_event"`) {
		t.Errorf("no dropped_event finding in /metrics:\n%s", m)
	}
	if !strings.Contains(m, "# HELP esror_lines_total Log lines read.") {
		t.Errorf("no help text in /metrics:\n%s", m)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := len(bodies)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no webhook message arrived")
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = pw.Close()
	if code := s.wait(t); code != 0 {
		t.Errorf("exit code %d", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 || strings.Contains(bodies[0], `"sample"`) {
		t.Errorf("want one message without the event sample, got %d: %v", len(bodies), bodies)
	}
}

func TestFollowContainerLogFile(t *testing.T) {
	dir := t.TempDir()
	line := firstLine(t, "event_data.ndjson")
	// A CRI line: time, stream, flag (F: full, P: partial), text. The event is cut in two.
	half := len(line) / 2
	content := "2026-12-16T19:40:27.7Z stderr P " + line[:half] + "\n" +
		"2026-12-16T19:40:27.8Z stderr F " + line[half:] + "\n"
	if err := os.WriteFile(filepath.Join(dir, "a.log"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := start(t, ctx, strings.NewReader(""), "-file", filepath.Join(dir, "*.log"), "-container-log", "-from-start", "-poll", "20ms")
	m := s.waitFor(t, `esror_findings_total{shipper="filebeat",kind="dropped_event"`)
	if !strings.Contains(m, "esror_lines_total 1\n") {
		t.Errorf("the two CRI parts must be one line:\n%s", m)
	}
	cancel()
	if code := s.wait(t); code != 0 {
		t.Errorf("exit code %d", code)
	}
}
