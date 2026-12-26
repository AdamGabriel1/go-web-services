package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/balancer"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/config"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/middleware"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/web"
)

// Gateway une registro, tabela atual, rate limiter e endpoints internos.
type Gateway struct {
	table   atomic.Pointer[Table]
	reg     *Registry
	fwd     *httputil.ReverseProxy
	limiter *middleware.RateLimiter
	log     *slog.Logger
	started time.Time
	reloads atomic.Uint64
	handler http.Handler
	auth    *middleware.Auth // nil = sem login
	monitor string
}

type rateLimitStatus struct {
	Enabled  bool   `json:"enabled"`
	Tracked  int    `json:"tracked_clients"`
	Rejected uint64 `json:"rejected"`
}

type statusDoc struct {
	Uptime    string          `json:"uptime"`
	Reloads   uint64          `json:"config_reloads"`
	RateLimit rateLimitStatus `json:"rate_limit"`
	Auth      bool            `json:"auth"`
	Routes    []RouteStatus   `json:"routes"`
}

func NewGateway(cfg *config.Config, log *slog.Logger) (*Gateway, error) {
	g := &Gateway{
		reg:     NewRegistry(),
		fwd:     newReverseProxy(newTransport(cfg.Timeouts.Upstream.D()), log),
		limiter: middleware.NewRateLimiter(rateConfig(cfg)),
		log:     log,
		started: time.Now(),
		monitor: strings.TrimRight(cfg.MonitorURL, "/"),
	}
	if a := cfg.Auth; a.Enabled {
		var err error
		if g.auth, err = middleware.NewAuth(middleware.AuthConfig{
			Password: os.Getenv(a.PasswordEnv), APIKey: os.Getenv(a.APIKeyEnv),
			KeyHeader: cfg.RateLimit.APIKeyHeader, TTL: a.SessionTTL.D(), Secure: a.SecureCookie,
		}); err != nil {
			return nil, fmt.Errorf("auth (%s, %s): %w", a.PasswordEnv, a.APIKeyEnv, err)
		}
	}
	if err := g.install(cfg); err != nil {
		return nil, err
	}
	g.handler = g.buildHandler()
	return g, nil
}

// Reload aplica uma nova configuração de forma atômica.
func (g *Gateway) Reload(cfg *config.Config) error {
	if err := g.install(cfg); err != nil {
		return err
	}
	g.reloads.Add(1)
	return nil
}

func (g *Gateway) install(cfg *config.Config) error {
	t, err := Build(cfg, g.reg, g.fwd)
	if err != nil {
		return err
	}
	keep := make(map[string]bool)
	for _, b := range t.Backends() {
		keep[b.URL.String()] = true
	}
	g.reg.Retain(keep)
	g.table.Store(t)
	g.limiter.Reconfigure(rateConfig(cfg))
	return nil
}

func rateConfig(cfg *config.Config) middleware.RateLimitConfig {
	rl := cfg.RateLimit
	return middleware.RateLimitConfig{
		Enabled:   rl.Enabled,
		RPS:       rl.RPS,
		Burst:     rl.Burst,
		KeyHeader: rl.APIKeyHeader,
		IdleTTL:   rl.IdleTTL.D(),
	}
}

func (g *Gateway) Handler() http.Handler { return g.handler }

func (g *Gateway) Backends() []*balancer.Backend { return g.reg.All() }

// RunMaintenance remove periodicamente clientes ociosos do rate limiter.
func (g *Gateway) RunMaintenance(ctx context.Context) {
	if g.auth != nil {
		go g.auth.Run(ctx)
	}
	g.limiter.Run(ctx, 30*time.Second)
}

func (g *Gateway) buildHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_health", g.handleHealth)
	mux.HandleFunc("GET /_status", g.handleStatus)
	mux.HandleFunc("GET /_metrics", g.handleMetrics)
	mux.HandleFunc("GET /_monitor", g.handleMonitor)
	mux.Handle("GET /_ui/", http.StripPrefix("/_ui", web.Handler()))
	proxied := g.limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.table.Load().ServeHTTP(w, r)
	}))
	mux.Handle("/", proxied)
	var h http.Handler = mux
	if g.auth != nil {
		h = g.auth.Middleware(h)
	}
	return middleware.RequestID(middleware.Logging(g.log)(h))
}

func (g *Gateway) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleMonitor junta o estado atual e as últimas 24 h do netprobe.
func (g *Gateway) handleMonitor(w http.ResponseWriter, r *http.Request) {
	out := map[string]json.RawMessage{}
	if g.monitor != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		for name, path := range map[string]string{"live": "/api/targets", "report": "/api/report?since=24h"} {
			body, err := fetchJSON(ctx, g.monitor+path)
			if err != nil {
				g.log.Warn("falha ao consultar o monitor", "err", err)
				writeJSON(w, http.StatusBadGateway, map[string]string{"error": "o netprobe não respondeu"})
				return
			}
			out[name] = body
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func fetchJSON(ctx context.Context, target string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s respondeu %d", target, resp.StatusCode)
	}
	var body json.RawMessage
	err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&body)
	return body, err
}

func (g *Gateway) handleStatus(w http.ResponseWriter, _ *http.Request) {
	rl := g.limiter.Config()
	writeJSON(w, http.StatusOK, statusDoc{
		Uptime:    time.Since(g.started).Round(time.Second).String(),
		Reloads:   g.reloads.Load(),
		Auth:      g.auth != nil,
		RateLimit: rateLimitStatus{Enabled: rl.Enabled, Tracked: g.limiter.Tracked(), Rejected: g.limiter.Rejected()},
		Routes:    g.table.Load().Status(),
	})
}

func (g *Gateway) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	var sb strings.Builder
	fmt.Fprintf(&sb, "edgegate_config_reloads_total %d\n", g.reloads.Load())
	fmt.Fprintf(&sb, "edgegate_rate_limited_total %d\n", g.limiter.Rejected())
	fmt.Fprintf(&sb, "edgegate_rate_limit_tracked_clients %d\n", g.limiter.Tracked())
	for _, rt := range g.table.Load().Status() {
		fmt.Fprintf(&sb, "edgegate_requests_total{route=%q} %d\n", rt.Name, rt.Requests)
		fmt.Fprintf(&sb, "edgegate_upstream_failures_total{route=%q} %d\n", rt.Name, rt.Failures)
		fmt.Fprintf(&sb, `edgegate_latency_ms{route=%q,quantile="0.5"} %.3f`+"\n", rt.Name, rt.Latency.P50ms)
		fmt.Fprintf(&sb, `edgegate_latency_ms{route=%q,quantile="0.95"} %.3f`+"\n", rt.Name, rt.Latency.P95ms)
		fmt.Fprintf(&sb, `edgegate_latency_ms{route=%q,quantile="0.99"} %.3f`+"\n", rt.Name, rt.Latency.P99ms)
		for _, up := range rt.Upstreams {
			healthy, open := 0, 0
			if up.Healthy {
				healthy = 1
			}
			if up.Circuit == "open" {
				open = 1
			}
			fmt.Fprintf(&sb, "edgegate_upstream_healthy{route=%q,upstream=%q} %d\n", rt.Name, up.URL, healthy)
			fmt.Fprintf(&sb, "edgegate_upstream_active{route=%q,upstream=%q} %d\n", rt.Name, up.URL, up.Active)
			fmt.Fprintf(&sb, "edgegate_circuit_open{route=%q,upstream=%q} %d\n", rt.Name, up.URL, open)
		}
	}
	_, _ = io.WriteString(w, sb.String())
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
