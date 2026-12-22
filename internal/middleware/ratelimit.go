package middleware

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
)

type RateLimitConfig struct {
	Enabled   bool
	RPS       float64
	Burst     int
	KeyHeader string
	IdleTTL   time.Duration
}

type client struct {
	lim  *rate.Limiter
	seen time.Time
}

// RateLimiter aplica token bucket por cliente (chave de API ou IP).
type RateLimiter struct {
	mu       sync.Mutex
	cfg      RateLimitConfig
	clients  map[string]*client
	rejected atomic.Uint64
	now      func() time.Time
}

func NewRateLimiter(cfg RateLimitConfig) *RateLimiter {
	return &RateLimiter{cfg: cfg, clients: make(map[string]*client), now: time.Now}
}

func (rl *RateLimiter) Config() RateLimitConfig {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return rl.cfg
}

// Reconfigure aplica novos parâmetros aos baldes existentes.
func (rl *RateLimiter) Reconfigure(cfg RateLimitConfig) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.cfg = cfg
	for _, c := range rl.clients {
		c.lim.SetLimit(rate.Limit(cfg.RPS))
		c.lim.SetBurst(cfg.Burst)
	}
}

func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	c, ok := rl.clients[key]
	if !ok {
		c = &client{lim: rate.NewLimiter(rate.Limit(rl.cfg.RPS), rl.cfg.Burst)}
		rl.clients[key] = c
	}
	c.seen = rl.now()
	if !c.lim.Allow() {
		rl.rejected.Add(1)
		return false
	}
	return true
}

// Sweep remove clientes ociosos para evitar vazamento de memória.
func (rl *RateLimiter) Sweep() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.now()
	removed := 0
	for k, c := range rl.clients {
		if now.Sub(c.seen) > rl.cfg.IdleTTL {
			delete(rl.clients, k)
			removed++
		}
	}
	return removed
}

func (rl *RateLimiter) Tracked() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.clients)
}

func (rl *RateLimiter) Rejected() uint64 { return rl.rejected.Load() }

func (rl *RateLimiter) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			rl.Sweep()
		}
	}
}

// Middleware responde 429 quando o cliente excede o limite.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := rl.Config()
		if cfg.Enabled && !rl.Allow(ClientKey(r, cfg.KeyHeader)) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, http.StatusText(http.StatusTooManyRequests), http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ClientKey usa a chave de API quando existe; senão, o IP do socket.
// X-Forwarded-For não é confiável aqui, pois o cliente pode forjá-lo.
func ClientKey(r *http.Request, header string) string {
	if header != "" {
		if v := strings.TrimSpace(r.Header.Get(header)); v != "" {
			return "key:" + v
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return "ip:" + host
}
