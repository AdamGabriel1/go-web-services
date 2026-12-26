package probe

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
)

func target(typ, addr string, timeout time.Duration) config.Target {
	return config.Target{
		Name:         "t",
		Type:         typ,
		Target:       addr,
		Timeout:      config.Duration{Duration: timeout},
		ExpectStatus: 200,
	}
}

func TestHTTPOKRecordsTimings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	r := Run(context.Background(), target(config.TypeHTTP, srv.URL, 2*time.Second))
	if !r.OK {
		t.Fatalf("OK = false, erro: %s", r.Err)
	}
	if r.StatusCode != 200 {
		t.Errorf("StatusCode = %d", r.StatusCode)
	}
	if r.ConnectMs <= 0 {
		t.Errorf("ConnectMs = %v, quer > 0 (httptrace)", r.ConnectMs)
	}
	if r.TTFBMs <= 0 {
		t.Errorf("TTFBMs = %v, quer > 0 (httptrace)", r.TTFBMs)
	}
	if r.TotalMs < r.TTFBMs {
		t.Errorf("TotalMs (%v) < TTFBMs (%v)", r.TotalMs, r.TTFBMs)
	}
	if r.CertDaysLeft != nil {
		t.Error("HTTP sem TLS não deveria trazer dados de certificado")
	}
}

func TestHTTPStatusMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	r := Run(context.Background(), target(config.TypeHTTP, srv.URL, 2*time.Second))
	if r.OK {
		t.Fatal("OK = true para status 503")
	}
	if !strings.Contains(r.Err, "status 503") {
		t.Errorf("Err = %q", r.Err)
	}
}

func TestHTTPTimeoutIsEnforced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	r := Run(context.Background(), target(config.TypeHTTP, srv.URL, 100*time.Millisecond))
	if r.OK || r.Err == "" {
		t.Fatalf("esperava falha por timeout, OK=%v Err=%q", r.OK, r.Err)
	}
	if r.TotalMs >= 1000 {
		t.Errorf("TotalMs = %v ms, o timeout não foi respeitado", r.TotalMs)
	}
}

func TestHTTPSCertificateIsReadEvenWhenUntrusted(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()

	r := Run(context.Background(), target(config.TypeHTTP, srv.URL, 2*time.Second))
	if r.CertDaysLeft == nil {
		t.Fatal("CertDaysLeft = nil, quer o valor do certificado")
	}
	if r.OK {
		t.Error("OK = true com certificado autoassinado")
	}
	if !strings.Contains(r.Err, "certificado") {
		t.Errorf("Err = %q, quer mencionar certificado", r.Err)
	}
	if len(r.CertSANs) == 0 {
		t.Error("CertSANs vazio")
	}
}

func TestTLSProbeReadsCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "https://")
	r := Run(context.Background(), target(config.TypeTLS, addr, 2*time.Second))
	if r.CertDaysLeft == nil {
		t.Fatal("CertDaysLeft = nil")
	}
	if r.OK {
		t.Error("OK = true com certificado autoassinado")
	}
}

func TestTCPOpenAndClosedPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	open := ln.Addr().String()
	defer ln.Close()

	r := Run(context.Background(), target(config.TypeTCP, open, time.Second))
	if !r.OK {
		t.Fatalf("porta aberta marcada como falha: %s", r.Err)
	}

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := closed.Addr().String()
	_ = closed.Close()

	r = Run(context.Background(), target(config.TypeTCP, addr, time.Second))
	if r.OK || r.Err == "" {
		t.Fatalf("porta fechada marcada como OK (Err=%q)", r.Err)
	}
}

func TestDNSLocalhost(t *testing.T) {
	r := Run(context.Background(), target(config.TypeDNS, "localhost", time.Second))
	if !r.OK {
		t.Fatalf("localhost não resolveu: %s", r.Err)
	}
}

func TestHostOf(t *testing.T) {
	if got := hostOf("a.com:443"); got != "a.com" {
		t.Errorf("hostOf(a.com:443) = %q", got)
	}
	if got := hostOf("a.com"); got != "a.com" {
		t.Errorf("hostOf(a.com) = %q", got)
	}
}
