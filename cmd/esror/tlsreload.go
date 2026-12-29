package main

import (
	"crypto/tls"
	"os"
	"sync"
	"time"
)

// certReloader serves a certificate and key from two files and reads them again when either file
// changes (cert-manager renews the Secret in place), so a renewal needs no restart.
type certReloader struct {
	certFile, keyFile string
	onError           func(err error) // called when a changed pair cannot be loaded; the old pair stays

	mu              sync.Mutex
	cert            *tls.Certificate
	certMod, keyMod time.Time
}

// newCertReloader loads the pair once, so that a wrong path or a pair that does not match stops the
// program at start, not at the first scrape.
func newCertReloader(certFile, keyFile string, onError func(error)) (*certReloader, error) {
	r := &certReloader{certFile: certFile, keyFile: keyFile, onError: onError}
	if err := r.load(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *certReloader) load() error {
	c, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		return err
	}
	cs, err := os.Stat(r.certFile)
	if err != nil {
		return err
	}
	ks, err := os.Stat(r.keyFile)
	if err != nil {
		return err
	}
	r.cert, r.certMod, r.keyMod = &c, cs.ModTime(), ks.ModTime()
	return nil
}

// GetCertificate is the tls.Config callback. It checks the two modification times on each handshake
// (two stat calls) and reloads when one changed. A pair that fails to load is reported and the old
// one keeps serving; the next handshake tries again.
func (r *certReloader) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cs, cerr := os.Stat(r.certFile)
	ks, kerr := os.Stat(r.keyFile)
	if cerr == nil && kerr == nil && (!cs.ModTime().Equal(r.certMod) || !ks.ModTime().Equal(r.keyMod)) {
		if err := r.load(); err != nil && r.onError != nil {
			r.onError(err)
		}
	}
	return r.cert, nil
}
