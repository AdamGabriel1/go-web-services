package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/domain"
)

// RegisterBuiltins registra http_webhook, sleep_demo e fail_demo.
func RegisterBuiltins(r *Registry, client *http.Client) error {
	if err := r.Register("http_webhook", webhookHandler{client: client}); err != nil {
		return err
	}
	if err := r.Register("sleep_demo", HandlerFunc(sleepDemo)); err != nil {
		return err
	}
	return r.Register("fail_demo", HandlerFunc(failDemo))
}

type webhookHandler struct{ client *http.Client }

type webhookPayload struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

func (h webhookHandler) Handle(ctx context.Context, job domain.Job) error {
	var p webhookPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return Permanent(fmt.Errorf("payload inválido: %w", err))
	}
	u, err := url.Parse(p.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Permanent(errors.New("url deve ser http(s) absoluta"))
	}
	method := p.Method
	if method == "" {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, p.URL, bytes.NewReader(p.Body))
	if err != nil {
		return Permanent(err)
	}
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	if len(p.Body) > 0 && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("webhook: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return fmt.Errorf("webhook respondeu %d", resp.StatusCode)
	default:
		return Permanent(fmt.Errorf("webhook respondeu %d", resp.StatusCode))
	}
}

type sleepPayload struct {
	Duration string `json:"duration"`
}

func sleepDemo(ctx context.Context, job domain.Job) error {
	var p sleepPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return Permanent(err)
	}
	if p.Duration == "" {
		p.Duration = "0s"
	}
	d, err := time.ParseDuration(p.Duration)
	if err != nil || d < 0 || d > time.Hour {
		return Permanent(errors.New("duration inválida (0s a 1h)"))
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

type failPayload struct {
	Message string `json:"message"`
}

func failDemo(_ context.Context, job domain.Job) error {
	var p failPayload
	_ = json.Unmarshal(job.Payload, &p)
	if p.Message == "" {
		p.Message = "falha simulada (fail_demo)"
	}
	return errors.New(p.Message)
}
