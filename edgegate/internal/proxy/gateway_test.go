package proxy

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/config"
)

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func gatewayFor(t *testing.T, raw string) *Gateway {
	t.Helper()
	cfg, err := config.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	g, err := NewGateway(cfg, quietLogger())
	if err != nil {
		t.Fatalf("gateway: %v", err)
	}
	return g
}

func do(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func echoServer(t *testing.T, name string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s:%s", name, r.URL.Path)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestRoundRobinThroughGateway(t *testing.T) {
	a, b := echoServer(t, "A"), echoServer(t, "B")
	g := gatewayFor(t, fmt.Sprintf(`{"rate_limit":{"enabled":false},"routes":[{"name":"api","path_prefix":"/api/","upstreams":[%q,%q]}]}`, a.URL, b.URL))
	counts := map[string]int{}
	for i := 0; i < 4; i++ {
		rec := do(g.Handler(), "/api/users")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d", rec.Code)
		}
		counts[rec.Body.String()[:1]]++
	}
	if counts["A"] != 2 || counts["B"] != 2 {
		t.Fatalf("distribuição incorreta: %v", counts)
	}
}

func TestUnknownRouteIs404(t *testing.T) {
	a := echoServer(t, "A")
	g := gatewayFor(t, fmt.Sprintf(`{"rate_limit":{"enabled":false},"routes":[{"name":"api","path_prefix":"/api/","upstreams":[%q]}]}`, a.URL))
	if rec := do(g.Handler(), "/nada"); rec.Code != http.StatusNotFound {
		t.Fatalf("esperado 404, veio %d", rec.Code)
	}
}

func TestCircuitBreakerOpensAndRejects(t *testing.T) {
	var hits atomic.Int32
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(failing.Close)
	g := gatewayFor(t, fmt.Sprintf(`{"rate_limit":{"enabled":false},"routes":[{"name":"api","path_prefix":"/api/","upstreams":[%q],"circuit_breaker":{"failure_threshold":2,"cooldown":"1h"}}]}`, failing.URL))
	h := g.Handler()
	if c := do(h, "/api/x").Code; c != 500 {
		t.Fatalf("1ª: esperado 500, veio %d", c)
	}
	if c := do(h, "/api/x").Code; c != 500 {
		t.Fatalf("2ª: esperado 500, veio %d", c)
	}
	if c := do(h, "/api/x").Code; c != http.StatusServiceUnavailable {
		t.Fatalf("3ª: circuito aberto deveria dar 503, veio %d", c)
	}
	if n := hits.Load(); n != 2 {
		t.Fatalf("upstream deveria receber 2 chamadas, recebeu %d", n)
	}
}

func TestSlowUpstreamReturns504(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(slow.Close)
	g := gatewayFor(t, fmt.Sprintf(`{"timeouts":{"upstream":"100ms"},"rate_limit":{"enabled":false},"routes":[{"name":"s","path_prefix":"/s/","upstreams":[%q]}]}`, slow.URL))
	start := time.Now()
	if c := do(g.Handler(), "/s/x").Code; c != http.StatusGatewayTimeout {
		t.Fatalf("esperado 504, veio %d", c)
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatal("timeout não foi respeitado")
	}
}

func TestHotReloadSwapsRoutes(t *testing.T) {
	a, b := echoServer(t, "A"), echoServer(t, "B")
	g := gatewayFor(t, fmt.Sprintf(`{"rate_limit":{"enabled":false},"routes":[{"name":"a","path_prefix":"/a/","upstreams":[%q]}]}`, a.URL))
	if c := do(g.Handler(), "/a/1").Code; c != 200 {
		t.Fatalf("antes do reload: %d", c)
	}
	cfg, err := config.Parse([]byte(fmt.Sprintf(`{"rate_limit":{"enabled":false},"routes":[{"name":"b","path_prefix":"/b/","upstreams":[%q]}]}`, b.URL)))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Reload(cfg); err != nil {
		t.Fatal(err)
	}
	if c := do(g.Handler(), "/a/1").Code; c != http.StatusNotFound {
		t.Fatalf("rota removida deveria dar 404, veio %d", c)
	}
	rec := do(g.Handler(), "/b/1")
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "B:") {
		t.Fatalf("rota nova incorreta: %d %q", rec.Code, rec.Body.String())
	}
}

func TestInternalEndpoints(t *testing.T) {
	a := echoServer(t, "A")
	g := gatewayFor(t, fmt.Sprintf(`{"routes":[{"name":"api","path_prefix":"/api/","upstreams":[%q]}]}`, a.URL))
	h := g.Handler()
	if c := do(h, "/_health").Code; c != 200 {
		t.Fatalf("/_health: %d", c)
	}
	if rec := do(h, "/_status"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"routes"`) {
		t.Fatalf("/_status incorreto: %d", rec.Code)
	}
	if rec := do(h, "/_metrics"); !strings.Contains(rec.Body.String(), "edgegate_requests_total") {
		t.Fatal("/_metrics sem métricas")
	}
}

func TestUIIsServedWithoutTakingOverRoutes(t *testing.T) {
	a := echoServer(t, "A")
	g := gatewayFor(t, fmt.Sprintf(`{"rate_limit":{"enabled":false},"routes":[{"name":"raiz","path_prefix":"/","upstreams":[%q]}]}`, a.URL))
	h := g.Handler()
	if rec := do(h, "/_ui/"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "app.js") {
		t.Fatalf("/_ui/: %d", rec.Code)
	}
	if rec := do(h, "/app.js"); rec.Body.String() != "A:/app.js" {
		t.Fatalf("rota do usuário não chegou ao upstream: %q", rec.Body.String())
	}
}

func TestRoutePortAndLogin(t *testing.T) {
	a, b := echoServer(t, "A"), echoServer(t, "B")
	t.Setenv("EDGEGATE_PASSWORD", "senha-bem-longa")
	raw := fmt.Sprintf(`{"rate_limit":{"enabled":false},"routes":[
		{"name":"a","path_prefix":"/","upstreams":[%q]},
		{"name":"b","path_prefix":"/","listen":":8081","upstreams":[%q]}]}`, a.URL, b.URL)
	g := gatewayFor(t, raw)
	on := func(port int) string {
		r := httptest.NewRequest("GET", "/x", nil)
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{Port: port}))
		w := httptest.NewRecorder()
		g.Handler().ServeHTTP(w, r)
		return w.Body.String()
	}
	if on(8080) != "A:/x" || on(8081) != "B:/x" {
		t.Fatalf("porta não escolheu a rota: %q %q", on(8080), on(8081))
	}

	g = gatewayFor(t, strings.Replace(raw, `{"rate_limit"`, `{"auth":{"enabled":true},"rate_limit"`, 1))
	for path, want := range map[string]int{"/x": 401, "/_status": 401, "/_metrics": 401, "/_ui/": 401, "/_health": 200, "/_login": 200} {
		if c := do(g.Handler(), path).Code; c != want {
			t.Errorf("%s: esperava %d, veio %d", path, want, c)
		}
	}
}
