// Package balancer escolhe o upstream de cada requisição.
package balancer

import (
	"net/url"
	"sync/atomic"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/resilience"
)

type Backend struct {
	URL     *url.URL
	Breaker *resilience.Breaker
	healthy atomic.Bool
	active  atomic.Int64
}

func NewBackend(u *url.URL, br *resilience.Breaker) *Backend {
	b := &Backend{URL: u, Breaker: br}
	b.healthy.Store(true)
	return b
}

func (b *Backend) Healthy() bool     { return b.healthy.Load() }
func (b *Backend) SetHealthy(v bool) { b.healthy.Store(v) }
func (b *Backend) Active() int64     { return b.active.Load() }
func (b *Backend) Acquire()          { b.active.Add(1) }
func (b *Backend) Release()          { b.active.Add(-1) }
