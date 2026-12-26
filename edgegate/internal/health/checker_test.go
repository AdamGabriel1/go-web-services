package health

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/balancer"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/config"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/resilience"
)

func TestCheckerMarksUnhealthyAndRecovers(t *testing.T) {
	var up atomic.Bool
	up.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	u, _ := url.Parse(srv.URL)
	b := balancer.NewBackend(u, resilience.NewBreaker(3, time.Second))
	c := New(config.Health{
		Path:     "/healthz",
		Interval: config.Duration(time.Second),
		Timeout:  config.Duration(time.Second),
	}, func() []*balancer.Backend { return []*balancer.Backend{b} }, slog.New(slog.NewTextHandler(io.Discard, nil)))

	up.Store(false)
	c.CheckAll(context.Background())
	if b.Healthy() {
		t.Fatal("upstream com 500 deveria ser marcado como indisponível")
	}
	up.Store(true)
	c.CheckAll(context.Background())
	if !b.Healthy() {
		t.Fatal("upstream recuperado deveria voltar ao pool")
	}
}
