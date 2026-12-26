// Package health executa health checks ativos nos upstreams.
package health

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/balancer"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/config"
)

type Checker struct {
	client   *http.Client
	path     string
	interval time.Duration
	timeout  time.Duration
	source   func() []*balancer.Backend
	log      *slog.Logger
}

func New(cfg config.Health, source func() []*balancer.Backend, log *slog.Logger) *Checker {
	return &Checker{
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		path:     cfg.Path,
		interval: cfg.Interval.D(),
		timeout:  cfg.Timeout.D(),
		source:   source,
		log:      log,
	}
}

func (c *Checker) Run(ctx context.Context) {
	c.CheckAll(ctx)
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.CheckAll(ctx)
		}
	}
}

func (c *Checker) CheckAll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, b := range c.source() {
		wg.Add(1)
		go func(b *balancer.Backend) {
			defer wg.Done()
			c.update(b, c.Probe(ctx, b.URL))
		}(b)
	}
	wg.Wait()
}

func (c *Checker) update(b *balancer.Backend, ok bool) {
	if b.Healthy() == ok {
		return
	}
	b.SetHealthy(ok)
	if ok {
		c.log.Info("upstream recuperado", "upstream", b.URL.String())
	} else {
		c.log.Warn("upstream removido do pool", "upstream", b.URL.String())
	}
}

// Probe considera saudável qualquer resposta com status menor que 500.
func (c *Checker) Probe(ctx context.Context, base *url.URL) bool {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	target := url.URL{Scheme: base.Scheme, Host: base.Host, Path: strings.TrimRight(base.Path, "/") + c.path}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return false
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode < 500
}
