package probe

import (
	"context"
	"net"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
)

// probeTCP mede só a abertura da conexão TCP na porta.
func probeTCP(ctx context.Context, t config.Target) Result {
	start := time.Now()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", t.Target)
	r := Result{ConnectMs: ms(time.Since(start))}
	if err != nil {
		r.Err = err.Error()
		return r
	}
	_ = conn.Close()
	r.OK = true
	return r
}
