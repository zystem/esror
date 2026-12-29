// Command esror reads the own logs of log shippers (Filebeat, Fluent Bit, Vector, Logstash, Fluentd) and
// reports what they do not say loudly: documents dropped because of mapping conflicts
// or field limits, events lost while the disk is full, throttling, a lost connection. It exports counters for
// Prometheus and sends a webhook message for each new kind of problem.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/zystem/esror/internal/cri"
	"github.com/zystem/esror/internal/metrics"
	"github.com/zystem/esror/internal/notify"
	"github.com/zystem/esror/internal/shipperlog"
	"github.com/zystem/esror/internal/tail"
)

// Set by -ldflags "-X main.version=... -X main.commit=...".
var (
	version = "dev"
	commit  = "unknown"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, nil)
	stop()
	os.Exit(code)
}

// run is the program: it reads its flags from args and returns the exit code. It returns when
// ctx is done or, if only standard input is read, when standard input ends. onListen, if not
// nil, is called with the address the metrics server listens on.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, onListen func(addr string)) int {
	if len(args) > 0 && args[0] == "version" {
		_, _ = fmt.Fprintf(stdout, "esror %s (%s)\n", version, commit)
		return 0
	}
	var files listFlag
	fs := flag.NewFlagSet("esror", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Var(&files, "file", "log file or glob to follow, as [shipper:]path; shipper is filebeat (default), fluent-bit, vector, logstash or fluentd. Repeat for more. \"-\" reads standard input")
	containerLog := fs.Bool("container-log", false, "the files are container logs in the CRI format (/var/log/pods/...): remove the runtime prefix and join cut lines")
	fromStart := fs.Bool("from-start", false, "read files that exist at start from their beginning, not their end")
	poll := fs.Duration("poll", time.Second, "how often files are checked")
	listen := fs.String("metrics-listen", ":9201", "address for /metrics and /healthz; empty switches it off")
	tlsCert := fs.String("metrics-tls-cert", "", "certificate file (PEM) for /metrics and /healthz; with -metrics-tls-key they are served over HTTPS (TLS 1.2 or newer). The files are read again when they change")
	tlsKey := fs.String("metrics-tls-key", "", "private key file (PEM) that goes with -metrics-tls-cert")
	insecureHook := fs.Bool("allow-insecure-webhook", false, "accept a webhook URL that starts with http:// (the message and the URL travel unencrypted); without this flag only https:// is accepted")
	hookFile := fs.String("webhook-url-file", "", "file holding the webhook URL (or set ESROR_WEBHOOK_URL); the URL is a secret, so it is not a flag")
	repeat := fs.Duration("repeat", time.Hour, "send a summary of repeated findings at most this often")
	sample := fs.Bool("include-sample", false, "put the dropped event itself into the first message; it may hold secrets")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	log := slog.New(slog.NewJSONHandler(stderr, nil))
	if len(files) == 0 {
		log.Error("no -file given")
		return 2
	}
	if (*tlsCert == "") != (*tlsKey == "") {
		log.Error("-metrics-tls-cert and -metrics-tls-key go together: give both or neither")
		return 2
	}
	hook, err := webhookURL(*hookFile, *insecureHook)
	if err != nil {
		log.Error("webhook url", "err", err.Error())
		return 2
	}

	m := metrics.New()
	m.Describe("esror_lines_total", "Log lines read.")
	m.Describe("esror_findings_total", "Events found in the shippers' logs, by shipper, kind and cause.")
	m.Describe("esror_shipper_dropped_summary_events_total", "Events the shipper itself counted as dropped. For Filebeat, if this grows faster than esror_findings_total{kind=\"dropped_event\"}, the event_data log is not being read. Vector counts whole requests, so it can be larger.")
	m.Describe("esror_webhook_failures_total", "Webhook messages that could not be sent.")

	var nt *notify.Notifier
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	if hook != "" {
		nt = notify.New(hook, &http.Client{Timeout: 10 * time.Second}, *repeat, *sample, log)
		nt.OnSendFailure = func() { m.Inc("esror_webhook_failures_total") }
		go func() {
			t := time.NewTicker(time.Minute)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					nt.Flush(ctx)
				}
			}
		}()
	}

	handle := func(p shipperlog.Parser, line []byte) {
		m.Inc("esror_lines_total")
		f, ok := p.Parse(line)
		if !ok {
			return
		}
		if f.Kind == shipperlog.KindDropSummary {
			m.Add("esror_shipper_dropped_summary_events_total", count(f.Count), "shipper", f.Shipper)
		} else {
			m.Add("esror_findings_total", count(f.Count), "shipper", f.Shipper, "kind", string(f.Kind),
				"cause", string(f.Cause), "error_type", f.ErrorType, "field", f.Field, "field_type", f.FieldType)
			log.Warn("finding", "shipper", f.Shipper, "kind", f.Kind, "cause", f.Cause, "error_type", f.ErrorType,
				"field", f.Field, "field_type", f.FieldType, "status", f.Status)
		}
		if nt != nil {
			nt.Observe(ctx, f)
		}
	}

	if *listen != "" {
		if code := serveMetrics(ctx, m, log, *listen, *tlsCert, *tlsKey, onListen); code != 0 {
			return code
		}
	}

	log.Info("esror started", "version", version, "files", []string(files), "webhook", hook != "")
	globs := map[string][]string{} // shipper -> patterns
	var fromStdin []string         // shippers that read standard input
	for _, spec := range files {
		shipper, path := splitSpec(spec)
		if shipper == shipperlog.Filebeat && !strings.HasPrefix(spec, shipperlog.Filebeat+":") && looksLikeShipper(spec) {
			log.Error("bad -file: unknown shipper", "value", spec, "want", "filebeat, fluent-bit, vector, logstash or fluentd")
			return 2
		}
		if _, err := shipperlog.New(shipper); err != nil {
			log.Error("bad -file", "value", spec, "err", err.Error())
			return 2
		}
		if path == "-" {
			fromStdin = append(fromStdin, shipper)
		} else {
			globs[shipper] = append(globs[shipper], path)
		}
	}
	var wg sync.WaitGroup
	for _, shipper := range fromStdin {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, _ := shipperlog.New(shipper)
			if err := tail.Lines(stdin, func(l []byte) { handle(p, l) }); err != nil {
				log.Error("stdin", "err", err.Error())
			}
		}()
	}
	for shipper, patterns := range globs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			type source struct {
				parser shipperlog.Parser
				joiner cri.Joiner
			}
			sources := map[string]*source{} // one per file: parsers and joiners keep state
			tail.Follow(ctx, patterns, *fromStart, *poll, func(path string, l []byte) {
				src := sources[path]
				if src == nil {
					src = &source{}
					src.parser, _ = shipperlog.New(shipper)
					sources[path] = src
				}
				if *containerLog {
					var ok bool
					if l, ok = src.joiner.Line(l); !ok {
						return
					}
				}
				handle(src.parser, l)
			})
		}()
	}
	wg.Wait()
	return 0
}

// serveMetrics opens the metrics address and serves /metrics and /healthz in the background until
// ctx is done, over HTTPS when a certificate is given. It returns 0, or the exit code of the program
// when the certificate or the address cannot be used.
func serveMetrics(ctx context.Context, m *metrics.Registry, log *slog.Logger, listen, tlsCert, tlsKey string, onListen func(addr string)) int {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "ok") // a failed write to the client cannot be reported to the client
	})
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		m.WriteText(w)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	useTLS := tlsCert != ""
	if useTLS {
		cr, err := newCertReloader(tlsCert, tlsKey, func(err error) {
			log.Error("metrics tls: the changed certificate was not loaded, the old one stays", "err", err.Error())
		})
		if err != nil {
			log.Error("metrics tls", "err", err.Error())
			return 1
		}
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: cr.GetCertificate}
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		log.Error("metrics server", "err", err.Error())
		return 1
	}
	if onListen != nil {
		onListen(ln.Addr().String())
	}
	go func() {
		var err error
		if useTLS {
			err = srv.ServeTLS(ln, "", "")
		} else {
			err = srv.Serve(ln)
		}
		if !errors.Is(err, http.ErrServerClosed) {
			log.Error("metrics server", "err", err.Error())
			os.Exit(1)
		}
	}()
	go func() { <-ctx.Done(); _ = srv.Close() }()
	return 0
}

// splitSpec splits "[shipper:]path". Without a known shipper prefix the shipper is filebeat.
func splitSpec(spec string) (shipper, path string) {
	for _, s := range []string{shipperlog.Filebeat, shipperlog.FluentBit, shipperlog.Vector, shipperlog.Logstash, shipperlog.Fluentd} {
		if strings.HasPrefix(spec, s+":") {
			return s, spec[len(s)+1:]
		}
	}
	return shipperlog.Filebeat, spec
}

// looksLikeShipper reports a spec such as "logstach:/x" or "fluentbit:-": a word, a colon,
// and no slash before the colon. It is a typo of a shipper name, not a path.
func looksLikeShipper(spec string) bool {
	i := strings.IndexByte(spec, ':')
	return i > 0 && !strings.ContainsAny(spec[:i], "/.*?[")
}

// count turns a finding's event count into a counter increment; a negative count adds nothing.
func count(n int) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}

// webhookURL returns the webhook URL from the file, or from ESROR_WEBHOOK_URL when no file is given;
// it is empty when there is none. The scheme must be https, or http when allowInsecure is set. The
// URL is a secret, so an error never contains it.
func webhookURL(file string, allowInsecure bool) (string, error) {
	var raw string
	if file != "" {
		b, err := os.ReadFile(file) //nolint:gosec // G304: the operator names this file with a flag; reading it is the job
		if err != nil {
			return "", err
		}
		raw = strings.TrimSpace(string(b))
	} else {
		raw = os.Getenv("ESROR_WEBHOOK_URL")
	}
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", errors.New("the webhook URL is not a valid URL with a host")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowInsecure {
			return "", errors.New("the webhook URL is http://: the message and the URL would travel unencrypted; use https:// or give -allow-insecure-webhook")
		}
	default:
		return "", fmt.Errorf("the webhook URL has the scheme %q: only https (or http with -allow-insecure-webhook) is accepted", u.Scheme)
	}
	return raw, nil
}
