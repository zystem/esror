package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writePair writes a self-signed certificate for 127.0.0.1 with the given serial number and its key,
// and returns the paths and the certificate. A different serial makes a different certificate.
func writePair(t *testing.T, dir string, serial int64) (certPath, keyPath string, cert *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "esror test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath = filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		t.Fatal(err)
	}
	cert, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath, cert
}

// tlsGet fetches https://addr/path trusting only want, and returns the body and the serial number of
// the certificate the server showed.
func tlsGet(t *testing.T, addr, path string, trust *x509.Certificate, min uint16) (body string, serial int64, err error) {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(trust)
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{RootCAs: pool, MaxVersion: min},
	}}
	resp, err := c.Get("https://" + addr + path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		serial = resp.TLS.PeerCertificates[0].SerialNumber.Int64()
	}
	if resp.StatusCode != http.StatusOK {
		return "", serial, errors.New(resp.Status)
	}
	b, _ := io.ReadAll(resp.Body)
	return string(b), serial, nil
}

func startTLS(t *testing.T, certPath, keyPath string) *started {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe() // standard input stays open, so the program runs until the test ends
	t.Cleanup(func() { cancel(); _ = pw.Close() })
	return start(t, ctx, pr, "-file", "-", "-metrics-tls-cert", certPath, "-metrics-tls-key", keyPath)
}

func TestMetricsOverTLS(t *testing.T) {
	certPath, keyPath, cert := writePair(t, t.TempDir(), 1)
	s := startTLS(t, certPath, keyPath)
	// No line was read, so /metrics may be empty: the status 200 and the certificate are what is checked.
	for path, want := range map[string]string{"/healthz": "ok", "/metrics": ""} {
		body, serial, err := tlsGet(t, s.addr, path, cert, tls.VersionTLS13)
		if err != nil || !strings.Contains(body, want) || serial != 1 {
			t.Errorf("%s over TLS: body %q, serial %d, error %v", path, body, serial, err)
		}
	}
	// Plain HTTP to the TLS port must not be served.
	resp, err := http.Get("http://" + s.addr + "/metrics")
	if err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Errorf("plain HTTP to the TLS port got %s", resp.Status)
		}
	}
	// A client that does not trust the certificate is refused.
	other := x509.NewCertPool()
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: other}}}
	if resp, err := c.Get("https://" + s.addr + "/metrics"); err == nil {
		_ = resp.Body.Close()
		t.Error("an untrusted certificate was accepted")
	}
}

func TestTLSOlderThan12IsRefused(t *testing.T) {
	certPath, keyPath, cert := writePair(t, t.TempDir(), 1)
	s := startTLS(t, certPath, keyPath)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, MaxVersion: tls.VersionTLS11}, //nolint:gosec // G402: the test checks that an old version is refused
	}}
	if resp, err := c.Get("https://" + s.addr + "/healthz"); err == nil {
		_ = resp.Body.Close()
		t.Error("TLS 1.1 was accepted")
	}
}

func TestCertificateIsReloaded(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath, first := writePair(t, dir, 1)
	s := startTLS(t, certPath, keyPath)
	if _, serial, err := tlsGet(t, s.addr, "/healthz", first, tls.VersionTLS13); err != nil || serial != 1 {
		t.Fatalf("first certificate: serial %d, error %v", serial, err)
	}
	// Renewal: new files in place, with a later modification time (a coarse clock must not hide it).
	_, _, second := writePair(t, dir, 2)
	later := time.Now().Add(time.Minute)
	for _, p := range []string{certPath, keyPath} {
		if err := os.Chtimes(p, later, later); err != nil {
			t.Fatal(err)
		}
	}
	if _, serial, err := tlsGet(t, s.addr, "/healthz", second, tls.VersionTLS13); err != nil || serial != 2 {
		t.Errorf("after the renewal: serial %d, error %v (the new certificate must be served without a restart)", serial, err)
	}
}

func TestBrokenRenewalKeepsTheOldCertificate(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath, first := writePair(t, dir, 1)
	var seen []error
	r, err := newCertReloader(certPath, keyPath, func(err error) { seen = append(seen, err) })
	if err != nil {
		t.Fatal(err)
	}
	// A key that does not match the certificate (the two files are renewed one after the other).
	other := t.TempDir()
	_, otherKey, _ := writePair(t, other, 9)
	b, _ := os.ReadFile(otherKey)                           //nolint:gosec // G304: a file this test just wrote
	if err := os.WriteFile(keyPath, b, 0o600); err != nil { //nolint:gosec // G703: a path in the temporary folder of this test
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(keyPath, later, later); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // it is reported and tried again on each handshake
		got, err := r.GetCertificate(nil)
		if err != nil || got == nil || got.Leaf != nil && got.Leaf.SerialNumber.Int64() != 1 {
			t.Fatalf("the old certificate must stay: %v, %v", got, err)
		}
		parsed, perr := x509.ParseCertificate(got.Certificate[0])
		if perr != nil || parsed.SerialNumber.Int64() != first.SerialNumber.Int64() {
			t.Fatalf("serial changed: %v, %v", parsed, perr)
		}
	}
	if len(seen) != 2 {
		t.Errorf("reported %d times, want 2: %v", len(seen), seen)
	}
}

func TestTLSFlagsGoTogether(t *testing.T) {
	certPath, keyPath, _ := writePair(t, t.TempDir(), 1)
	for name, args := range map[string][]string{
		"cert only": {"-file", "-", "-metrics-tls-cert", certPath},
		"key only":  {"-file", "-", "-metrics-tls-key", keyPath},
	} {
		var errOut bytes.Buffer
		code := run(context.Background(), args, strings.NewReader(""), io.Discard, &errOut, nil)
		if code != 2 || !strings.Contains(errOut.String(), "go together") {
			t.Errorf("%s: code %d, error output %q", name, code, errOut.String())
		}
	}
}

func TestTLSFilesThatCannotBeLoaded(t *testing.T) {
	dir := t.TempDir()
	certPath, _, _ := writePair(t, dir, 1)
	_, wrongKey, _ := writePair(t, t.TempDir(), 2)
	for name, args := range map[string][]string{
		"missing files": {"-metrics-tls-cert", filepath.Join(dir, "no.crt"), "-metrics-tls-key", filepath.Join(dir, "no.key")},
		"wrong key":     {"-metrics-tls-cert", certPath, "-metrics-tls-key", wrongKey},
	} {
		var errOut bytes.Buffer
		code := run(context.Background(), append([]string{"-file", "-", "-metrics-listen", "127.0.0.1:0"}, args...), strings.NewReader(""), io.Discard, &errOut, nil)
		if code != 1 || !strings.Contains(errOut.String(), "metrics tls") {
			t.Errorf("%s: code %d, error output %q", name, code, errOut.String())
		}
	}
}
