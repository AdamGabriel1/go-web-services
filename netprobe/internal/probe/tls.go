package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"math"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
)

// probeTLS faz o handshake TLS e valida o certificado do alvo host:porta.
func probeTLS(ctx context.Context, t config.Target) Result {
	host := hostOf(t.Target)
	dialer := tls.Dialer{Config: &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: host,
		// Verificamos em inspectCert para registrar o certificado mesmo se inválido.
		InsecureSkipVerify: true,
	}}

	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", t.Target)
	// Inclui o TCP: é o tempo até o canal TLS estar pronto.
	r := Result{TLSMs: ms(time.Since(start))}
	if err != nil {
		r.Err = err.Error()
		return r
	}
	defer conn.Close()

	tc, ok := conn.(*tls.Conn)
	if !ok {
		r.Err = "conexão TLS inesperada"
		return r
	}
	if cerr := inspectCert(tc.ConnectionState(), host, &r); cerr != nil {
		r.Err = "certificado: " + cerr.Error()
		return r
	}
	r.OK = true
	return r
}

// inspectCert preenche os dados do certificado folha em r e devolve o erro
// de verificação (cadeia, nome ou validade), ou nil se estiver válido.
// Os dias restantes são gravados mesmo quando o certificado já venceu (valor negativo).
func inspectCert(cs tls.ConnectionState, host string, r *Result) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("servidor não apresentou certificado")
	}
	leaf := cs.PeerCertificates[0]

	days := int(math.Floor(time.Until(leaf.NotAfter).Hours() / 24))
	r.CertDaysLeft = &days
	r.CertSubject = leaf.Subject.CommonName
	r.CertIssuer = leaf.Issuer.CommonName
	r.CertSANs = leaf.DNSNames

	inter := x509.NewCertPool()
	for _, c := range cs.PeerCertificates[1:] {
		inter.AddCert(c)
	}
	_, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: inter})
	return err
}
