package balancer

import (
	"errors"
	"fmt"
	"sync/atomic"
)

type Strategy string

const (
	RoundRobin       Strategy = "round_robin"
	LeastConnections Strategy = "least_connections"
)

type Pool struct {
	strategy Strategy
	backends []*Backend
	cursor   atomic.Uint64
}

func NewPool(s Strategy, backends []*Backend) (*Pool, error) {
	if len(backends) == 0 {
		return nil, errors.New("pool sem upstreams")
	}
	switch s {
	case RoundRobin, LeastConnections:
	default:
		return nil, fmt.Errorf("estratégia desconhecida %q", s)
	}
	return &Pool{strategy: s, backends: backends}, nil
}

func (p *Pool) Backends() []*Backend { return p.backends }

// Next devolve um upstream saudável com circuito admitindo requisições, ou nil.
func (p *Pool) Next() *Backend {
	tried := make([]bool, len(p.backends))
	for range p.backends {
		i := p.pick(tried)
		if i < 0 {
			return nil
		}
		tried[i] = true
		if p.backends[i].Breaker.Allow() {
			return p.backends[i]
		}
	}
	return nil
}

func (p *Pool) pick(tried []bool) int {
	n := uint64(len(p.backends))
	if p.strategy == LeastConnections {
		best := -1
		for i, b := range p.backends {
			if tried[i] || !b.Healthy() || !b.Breaker.Ready() {
				continue
			}
			if best < 0 || b.Active() < p.backends[best].Active() {
				best = i
			}
		}
		return best
	}
	start := (p.cursor.Add(1) - 1) % n
	for k := uint64(0); k < n; k++ {
		i := int((start + k) % n)
		if !tried[i] && p.backends[i].Healthy() && p.backends[i].Breaker.Ready() {
			return i
		}
	}
	return -1
}
