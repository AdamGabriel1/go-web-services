// Package probe executa sondagens HTTP, TCP, DNS e TLS com timeout rígido.
package probe

import (
	"context"
	"net"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
)

// Result é o resultado de uma sondagem.
type Result struct {
	Target     string
	Type       string
	CheckedAt  time.Time
	OK         bool
	Err        string
	StatusCode int

	DNSMs     float64
	ConnectMs float64
	TLSMs     float64
	TTFBMs    float64
	TotalMs   float64

	// CertDaysLeft é nil quando o alvo não tem certificado (TCP, DNS).
	CertDaysLeft *int
	CertSubject  string
	CertIssuer   string
	CertSANs     []string
}

// Run executa a sondagem do alvo, limitada por t.Timeout.
func Run(ctx context.Context, t config.Target) Result {
	ctx, cancel := context.WithTimeout(ctx, t.Timeout.Duration)
	defer cancel()

	start := time.Now()
	var r Result
	switch t.Type {
	case config.TypeHTTP:
		r = probeHTTP(ctx, t)
	case config.TypeTCP:
		r = probeTCP(ctx, t)
	case config.TypeDNS:
		r = probeDNS(ctx, t)
	case config.TypeTLS:
		r = probeTLS(ctx, t)
	default:
		r.Err = "tipo de sondagem desconhecido: " + t.Type
	}
	r.Target = t.Name
	r.Type = t.Type
	r.CheckedAt = start
	r.TotalMs = ms(time.Since(start))
	return r
}

func ms(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

// hostOf devolve o host sem porta; aceita "host" ou "host:porta".
func hostOf(target string) string {
	if h, _, err := net.SplitHostPort(target); err == nil {
		return h
	}
	return target
}
