package probe

import (
	"context"
	"net"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
)

// probeDNS resolve o nome do alvo e confirma que há ao menos um endereço.
func probeDNS(ctx context.Context, t config.Target) Result {
	start := time.Now()
	addrs, err := net.DefaultResolver.LookupHost(ctx, hostOf(t.Target))
	r := Result{DNSMs: ms(time.Since(start))}
	if err != nil {
		r.Err = err.Error()
		return r
	}
	if len(addrs) == 0 {
		r.Err = "nenhum endereço retornado"
		return r
	}
	r.OK = true
	return r
}
