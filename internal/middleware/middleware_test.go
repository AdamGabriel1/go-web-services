package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimiterReturns429(t *testing.T) {
	rl := NewRateLimiter(RateLimitConfig{Enabled: true, RPS: 1, Burst: 2, KeyHeader: "X-API-Key", IdleTTL: time.Minute})
	h := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	send := func(key string) int {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.RemoteAddr = "10.0.0.1:5555"
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if send("") != 200 || send("") != 200 {
		t.Fatal("o burst deveria permitir 2 requisições")
	}
	if code := send(""); code != http.StatusTooManyRequests {
		t.Fatalf("esperado 429, veio %d", code)
	}
	if code := send("chave-b"); code != 200 {
		t.Fatalf("chave de API deveria ter balde próprio, veio %d", code)
	}
	if rl.Rejected() != 1 {
		t.Fatalf("rejeições: esperado 1, veio %d", rl.Rejected())
	}
}

func TestSweepRemovesIdleClients(t *testing.T) {
	rl := NewRateLimiter(RateLimitConfig{Enabled: true, RPS: 1, Burst: 1, IdleTTL: time.Minute})
	now := time.Unix(1000, 0)
	rl.now = func() time.Time { return now }
	rl.Allow("ip:1")
	now = now.Add(2 * time.Minute)
	rl.Allow("ip:2")
	if removed := rl.Sweep(); removed != 1 || rl.Tracked() != 1 {
		t.Fatalf("sweep removeu %d, rastreados %d", removed, rl.Tracked())
	}
}

func TestRequestIDGeneratesAndPreserves(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get(RequestIDHeader)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if len(seen) != 32 || rec.Header().Get(RequestIDHeader) != seen {
		t.Fatalf("ID gerado inválido: %q", seen)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(RequestIDHeader, "abc-123")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if seen != "abc-123" {
		t.Fatalf("ID recebido deveria ser preservado, veio %q", seen)
	}
}
