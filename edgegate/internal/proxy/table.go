package proxy

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/balancer"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/config"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/middleware"
)

type route struct {
	name     string
	prefix   string
	port     string // "" = endereço principal
	strategy string
	pool     *balancer.Pool
	window   *LatencyWindow
	requests atomic.Uint64
	failures atomic.Uint64
}

// Table é a tabela de roteamento imutável de uma configuração.
// A troca na recarga é atômica; requisições em voo mantêm a tabela antiga.
type Table struct {
	routes []*route
	ports  map[string]bool // portas próprias de alguma rota
	fwd    *httputil.ReverseProxy
}

// Build monta a tabela. Rotas com prefixo mais longo vêm primeiro.
func Build(cfg *config.Config, reg *Registry, fwd *httputil.ReverseProxy) (*Table, error) {
	t := &Table{fwd: fwd, ports: map[string]bool{"": true}}
	for _, rc := range cfg.Routes {
		backends := make([]*balancer.Backend, 0, len(rc.Upstreams))
		for _, raw := range rc.Upstreams {
			u, err := url.Parse(raw)
			if err != nil {
				return nil, fmt.Errorf("rota %q: upstream %q: %w", rc.Name, raw, err)
			}
			backends = append(backends, reg.Get(u, rc.Breaker.FailureThreshold, rc.Breaker.Cooldown.D()))
		}
		pool, err := balancer.NewPool(balancer.Strategy(rc.Strategy), backends)
		if err != nil {
			return nil, fmt.Errorf("rota %q: %w", rc.Name, err)
		}
		if p := rc.Port(); p != "" {
			t.ports[p] = true
		}
		t.routes = append(t.routes, &route{
			port:     rc.Port(),
			name:     rc.Name,
			prefix:   rc.PathPrefix,
			strategy: rc.Strategy,
			pool:     pool,
			window:   NewLatencyWindow(time.Minute, 4096),
		})
	}
	sort.SliceStable(t.routes, func(i, j int) bool {
		return len(t.routes[i].prefix) > len(t.routes[j].prefix)
	})
	return t, nil
}

// localPort é a porta em que a requisição chegou.
func localPort(r *http.Request) string {
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		_, port, _ := net.SplitHostPort(a.String())
		return port
	}
	return ""
}

func (t *Table) match(port, path string) *route {
	if !t.ports[port] {
		port = ""
	}
	for _, rt := range t.routes {
		if rt.port == port && strings.HasPrefix(path, rt.prefix) {
			return rt
		}
	}
	return nil
}

func (t *Table) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rt := t.match(localPort(r), r.URL.Path)
	if rt == nil {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/_ui/", http.StatusSeeOther)
			return
		}
		http.NotFound(w, r)
		return
	}
	info := middleware.InfoFrom(r.Context())
	if info != nil {
		info.Route = rt.name
	}
	rt.requests.Add(1)

	b := rt.pool.Next()
	if b == nil {
		rt.failures.Add(1)
		w.Header().Set("Retry-After", "1")
		http.Error(w, "nenhum upstream disponível", http.StatusServiceUnavailable)
		return
	}
	b.Acquire()
	defer b.Release()
	if info != nil {
		info.Upstream = b.URL.Host
	}

	sw := middleware.NewStatusWriter(w)
	start := time.Now()
	t.fwd.ServeHTTP(sw, r.WithContext(withBackend(r.Context(), b)))
	rt.window.Observe(time.Since(start))
	if sw.Status() >= 500 {
		rt.failures.Add(1)
	}
}

func (t *Table) Backends() []*balancer.Backend {
	var out []*balancer.Backend
	for _, rt := range t.routes {
		out = append(out, rt.pool.Backends()...)
	}
	return out
}

type UpstreamStatus struct {
	URL     string `json:"url"`
	Healthy bool   `json:"healthy"`
	Circuit string `json:"circuit"`
	Active  int64  `json:"active_requests"`
}

type LatencyStatus struct {
	Samples int     `json:"samples"`
	P50ms   float64 `json:"p50_ms"`
	P95ms   float64 `json:"p95_ms"`
	P99ms   float64 `json:"p99_ms"`
}

type RouteStatus struct {
	Name      string           `json:"name"`
	Prefix    string           `json:"path_prefix"`
	Port      string           `json:"port,omitempty"`
	Strategy  string           `json:"strategy"`
	Requests  uint64           `json:"requests"`
	Failures  uint64           `json:"failures"`
	Latency   LatencyStatus    `json:"latency"`
	Upstreams []UpstreamStatus `json:"upstreams"`
}

func (t *Table) Status() []RouteStatus {
	out := make([]RouteStatus, 0, len(t.routes))
	for _, rt := range t.routes {
		q := rt.window.Quantiles()
		rs := RouteStatus{
			Name:     rt.name,
			Prefix:   rt.prefix,
			Port:     rt.port,
			Strategy: rt.strategy,
			Requests: rt.requests.Load(),
			Failures: rt.failures.Load(),
			Latency: LatencyStatus{
				Samples: q.Count,
				P50ms:   ms(q.P50),
				P95ms:   ms(q.P95),
				P99ms:   ms(q.P99),
			},
		}
		for _, b := range rt.pool.Backends() {
			rs.Upstreams = append(rs.Upstreams, UpstreamStatus{
				URL:     b.URL.String(),
				Healthy: b.Healthy(),
				Circuit: b.Breaker.State().String(),
				Active:  b.Active(),
			})
		}
		out = append(out, rs)
	}
	return out
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
