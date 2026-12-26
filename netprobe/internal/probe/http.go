package probe

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
)

// maxBody limita quanto do corpo é lido, para medir o total sem baixar páginas grandes.
const maxBody = 64 << 10

func probeHTTP(ctx context.Context, t config.Target) Result {
	var tm timings
	tm.start = time.Now()

	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, tm.trace()), http.MethodGet, t.Target, nil)
	if err != nil {
		return Result{Err: err.Error()}
	}

	client := &http.Client{
		Transport: &http.Transport{
			Proxy:             nil, // sem proxy de ambiente: medimos a rota direta
			DialContext:       (&net.Dialer{}).DialContext,
			DisableKeepAlives: true, // cada sondagem mede uma conexão nova
			// Verificamos o certificado em inspectCert para poder ler a validade
			// mesmo quando ela já venceu.
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true},
			ResponseHeaderTimeout: t.Timeout.Duration,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()

	var r Result
	resp, err := client.Do(req)
	tm.fill(&r)
	if err != nil {
		r.Err = err.Error()
		return r
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))

	r.StatusCode = resp.StatusCode
	if resp.TLS != nil {
		if cerr := inspectCert(*resp.TLS, req.URL.Hostname(), &r); cerr != nil {
			r.Err = "certificado: " + cerr.Error()
		}
	}
	if r.Err == "" && resp.StatusCode != t.ExpectStatus {
		r.Err = fmt.Sprintf("status %d, esperado %d", resp.StatusCode, t.ExpectStatus)
	}
	r.OK = r.Err == ""
	return r
}
