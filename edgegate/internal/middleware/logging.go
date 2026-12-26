package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// Info é preenchido pelo proxy e incluído no log da requisição.
type Info struct {
	Route    string
	Upstream string
}

type infoKey struct{}

func WithInfo(ctx context.Context) (context.Context, *Info) {
	info := &Info{}
	return context.WithValue(ctx, infoKey{}, info), info
}

func InfoFrom(ctx context.Context) *Info {
	info, _ := ctx.Value(infoKey{}).(*Info)
	return info
}

// Logging emite um log estruturado por requisição.
func Logging(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ctx, info := WithInfo(r.Context())
			sw := NewStatusWriter(w)
			next.ServeHTTP(sw, r.WithContext(ctx))
			log.Info("request",
				"request_id", r.Header.Get(RequestIDHeader),
				"method", r.Method,
				"path", r.URL.Path,
				"status", sw.Status(),
				"duration_ms", float64(time.Since(start).Microseconds())/1000,
				"client", r.RemoteAddr,
				"route", info.Route,
				"upstream", info.Upstream,
			)
		})
	}
}
