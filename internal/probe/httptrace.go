package probe

import (
	"crypto/tls"
	"net/http/httptrace"
	"sync"
	"time"
)

// timings guarda os instantes marcados pelo httptrace.
// Os callbacks podem rodar em outras goroutines, por isso o mutex.
type timings struct {
	mu           sync.Mutex
	start        time.Time
	dnsStart     time.Time
	dnsDone      time.Time
	connStart    time.Time
	connDone     time.Time
	tlsStart     time.Time
	tlsDone      time.Time
	gotFirstByte time.Time
}

func (tm *timings) stamp(p *time.Time) {
	tm.mu.Lock()
	*p = time.Now()
	tm.mu.Unlock()
}

// stampFirst grava só a primeira vez: com retentativas, mede a primeira conexão.
func (tm *timings) stampFirst(p *time.Time) {
	tm.mu.Lock()
	if p.IsZero() {
		*p = time.Now()
	}
	tm.mu.Unlock()
}

func (tm *timings) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		DNSStart:             func(httptrace.DNSStartInfo) { tm.stamp(&tm.dnsStart) },
		DNSDone:              func(httptrace.DNSDoneInfo) { tm.stamp(&tm.dnsDone) },
		ConnectStart:         func(_, _ string) { tm.stampFirst(&tm.connStart) },
		ConnectDone:          func(_, _ string, _ error) { tm.stamp(&tm.connDone) },
		TLSHandshakeStart:    func() { tm.stamp(&tm.tlsStart) },
		TLSHandshakeDone:     func(tls.ConnectionState, error) { tm.stamp(&tm.tlsDone) },
		GotFirstResponseByte: func() { tm.stamp(&tm.gotFirstByte) },
	}
}

// fill preenche as fases de latência que foram medidas.
// Fases que não ocorreram (ex.: conexão reutilizada) ficam em zero.
func (tm *timings) fill(r *Result) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if !tm.dnsStart.IsZero() && !tm.dnsDone.IsZero() {
		r.DNSMs = ms(tm.dnsDone.Sub(tm.dnsStart))
	}
	if !tm.connStart.IsZero() && !tm.connDone.IsZero() {
		r.ConnectMs = ms(tm.connDone.Sub(tm.connStart))
	}
	if !tm.tlsStart.IsZero() && !tm.tlsDone.IsZero() {
		r.TLSMs = ms(tm.tlsDone.Sub(tm.tlsStart))
	}
	if !tm.gotFirstByte.IsZero() {
		r.TTFBMs = ms(tm.gotFirstByte.Sub(tm.start))
	}
}
