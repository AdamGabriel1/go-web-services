package proxy

import (
	"net/url"
	"sort"
	"sync"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/balancer"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/resilience"
)

// Registry mantém um Backend por URL entre recarregamentos,
// preservando saúde e estado do circuit breaker.
type Registry struct {
	mu    sync.Mutex
	byURL map[string]*balancer.Backend
}

func NewRegistry() *Registry {
	return &Registry{byURL: make(map[string]*balancer.Backend)}
}

func (r *Registry) Get(u *url.URL, threshold int, cooldown time.Duration) *balancer.Backend {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := u.String()
	if b, ok := r.byURL[key]; ok {
		b.Breaker.Reconfigure(threshold, cooldown)
		return b
	}
	b := balancer.NewBackend(u, resilience.NewBreaker(threshold, cooldown))
	r.byURL[key] = b
	return b
}

// Retain descarta upstreams que não existem mais na configuração.
func (r *Registry) Retain(keep map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.byURL {
		if !keep[k] {
			delete(r.byURL, k)
		}
	}
}

func (r *Registry) All() []*balancer.Backend {
	r.mu.Lock()
	defer r.mu.Unlock()
	keys := make([]string, 0, len(r.byURL))
	for k := range r.byURL {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*balancer.Backend, 0, len(keys))
	for _, k := range keys {
		out = append(out, r.byURL[k])
	}
	return out
}
