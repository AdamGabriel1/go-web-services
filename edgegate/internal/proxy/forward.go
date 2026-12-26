package proxy

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/balancer"
)

type backendKey struct{}

func withBackend(ctx context.Context, b *balancer.Backend) context.Context {
	return context.WithValue(ctx, backendKey{}, b)
}

func backendFrom(ctx context.Context) *balancer.Backend {
	b, _ := ctx.Value(backendKey{}).(*balancer.Backend)
	return b
}

// newTransport: responseHeaderTimeout limita a espera pelos cabeçalhos do upstream.
// Não há timeout total, para não cortar respostas em streaming.
func newTransport(responseHeaderTimeout time.Duration) *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	return &http.Transport{
		DialContext:           dialer.DialContext,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
		ResponseHeaderTimeout: responseHeaderTimeout,
	}
}

func newReverseProxy(transport http.RoundTripper, log *slog.Logger) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(backendFrom(pr.In.Context()).URL)
			pr.SetXForwarded()
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.Request == nil {
				return nil
			}
			if b := backendFrom(resp.Request.Context()); b != nil {
				if resp.StatusCode >= 500 {
					b.Breaker.OnFailure()
				} else {
					b.Breaker.OnSuccess()
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			b := backendFrom(r.Context())
			if r.Context().Err() != nil {
				// O cliente desistiu: não é falha do upstream.
				if b != nil {
					b.Breaker.Abort()
				}
				w.WriteHeader(499)
				return
			}
			code := http.StatusBadGateway
			if isTimeout(err) {
				code = http.StatusGatewayTimeout
			}
			if b != nil {
				b.Breaker.OnFailure()
				log.Warn("falha no upstream", "upstream", b.URL.String(), "status", code, "err", err)
			}
			http.Error(w, http.StatusText(code), code)
		},
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
