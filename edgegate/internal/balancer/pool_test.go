package balancer

import (
	"net/url"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/resilience"
)

func backend(t *testing.T, raw string) *Backend {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return NewBackend(u, resilience.NewBreaker(2, time.Minute))
}

func TestRoundRobinDistributesEvenly(t *testing.T) {
	bs := []*Backend{backend(t, "http://a:1"), backend(t, "http://b:1"), backend(t, "http://c:1")}
	p, err := NewPool(RoundRobin, bs)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for i := 0; i < 9; i++ {
		b := p.Next()
		if b == nil {
			t.Fatal("Next() retornou nil")
		}
		counts[b.URL.Host]++
	}
	for _, h := range []string{"a:1", "b:1", "c:1"} {
		if counts[h] != 3 {
			t.Errorf("%s recebeu %d, esperado 3", h, counts[h])
		}
	}
}

func TestRoundRobinSkipsUnhealthy(t *testing.T) {
	bs := []*Backend{backend(t, "http://a:1"), backend(t, "http://b:1")}
	bs[1].SetHealthy(false)
	p, _ := NewPool(RoundRobin, bs)
	for i := 0; i < 5; i++ {
		if b := p.Next(); b != bs[0] {
			t.Fatalf("deveria escolher apenas o saudável, veio %v", b)
		}
	}
}

func TestLeastConnectionsPrefersIdle(t *testing.T) {
	a, b := backend(t, "http://a:1"), backend(t, "http://b:1")
	a.Acquire()
	a.Acquire()
	p, _ := NewPool(LeastConnections, []*Backend{a, b})
	if got := p.Next(); got != b {
		t.Fatal("deveria escolher o upstream com menos conexões")
	}
}

func TestSkipsOpenCircuitAndNilWhenNoneLeft(t *testing.T) {
	a, b := backend(t, "http://a:1"), backend(t, "http://b:1")
	a.Breaker.OnFailure()
	a.Breaker.OnFailure()
	p, _ := NewPool(RoundRobin, []*Backend{a, b})
	for i := 0; i < 4; i++ {
		if got := p.Next(); got != b {
			t.Fatal("circuito aberto deveria ser ignorado")
		}
	}
	b.Breaker.OnFailure()
	b.Breaker.OnFailure()
	if got := p.Next(); got != nil {
		t.Fatal("sem upstreams disponíveis deveria retornar nil")
	}
}
