// Package alert mantém a máquina de estados por alvo e gera eventos de incidente.
package alert

import (
	"fmt"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
)

// State é o estado de um alvo.
type State string

const (
	Up       State = "UP"
	Degraded State = "DEGRADED"
	Down     State = "DOWN"
)

// Tipos de evento. DOWN, DEGRADED e CERT_EXPIRING também são tipos de incidente.
const (
	EventDown         = "DOWN"
	EventDegraded     = "DEGRADED"
	EventCertExpiring = "CERT_EXPIRING"
	EventResolved     = "RESOLVED"
)

// Event é uma transição que deve ser registrada e, opcionalmente, notificada.
type Event struct {
	Target      string    `json:"target"`
	Event       string    `json:"event"`
	Incident    string    `json:"incident,omitempty"`
	At          time.Time `json:"at"`
	Reason      string    `json:"reason,omitempty"`
	DurationSec float64   `json:"duration_seconds,omitempty"`
	DaysLeft    *int      `json:"days_left,omitempty"`
}

// Machine avalia os resultados de um alvo em sequência. Não é concorrente:
// use uma instância por alvo, em uma única goroutine.
type Machine struct {
	cfg       config.Target
	state     State
	since     time.Time
	fails     int
	certLevel int
	certSince time.Time
}

// NewMachine cria a máquina de um alvo, começando em UP.
func NewMachine(t config.Target) *Machine {
	return &Machine{cfg: t, state: Up}
}

// State devolve o estado atual.
func (m *Machine) State() State { return m.state }

// Observe aplica um resultado e devolve os eventos gerados.
// Falhas abaixo de failure_threshold não mudam o estado: isso evita alarme falso.
func (m *Machine) Observe(r probe.Result) []Event {
	var evs []Event
	if r.OK {
		m.fails = 0
		next, reason := Up, "serviço voltou"
		if m.cfg.DegradedLatency.Duration > 0 && r.TotalMs > msOf(m.cfg.DegradedLatency.Duration) {
			next = Degraded
			reason = fmt.Sprintf("latência %.0f ms acima de %s", r.TotalMs, m.cfg.DegradedLatency.Duration)
		}
		evs = m.transition(next, r.CheckedAt, reason)
	} else {
		m.fails++
		if m.fails >= m.cfg.FailureThreshold {
			evs = m.transition(Down, r.CheckedAt, r.Err)
		}
	}
	return append(evs, m.observeCert(r)...)
}

// transition troca de estado e fecha o incidente anterior, se houver.
func (m *Machine) transition(to State, at time.Time, reason string) []Event {
	if m.state == to {
		return nil
	}
	var evs []Event
	if m.state != Up {
		evs = append(evs, m.event(EventResolved, string(m.state), at, "recuperado", at.Sub(m.since)))
	}
	m.state, m.since = to, at
	if to != Up {
		evs = append(evs, m.event(string(to), "", at, reason, 0))
	}
	return evs
}

// observeCert dispara um alerta por faixa de validade (ex.: 30, 15, 7 dias).
// Só dispara ao entrar em uma faixa mais estreita, não a cada sondagem.
func (m *Machine) observeCert(r probe.Result) []Event {
	if r.CertDaysLeft == nil {
		return nil
	}
	days := *r.CertDaysLeft

	// cert_warn_days está em ordem decrescente: a última faixa que casa é a mais estreita.
	level := 0
	for _, w := range m.cfg.CertWarnDays {
		if days <= w {
			level = w
		}
	}

	if level == 0 {
		if m.certLevel == 0 {
			return nil
		}
		// Certificado renovado: fecha o incidente de validade.
		ev := m.event(EventResolved, EventCertExpiring, r.CheckedAt, "certificado renovado", r.CheckedAt.Sub(m.certSince))
		m.certLevel = 0
		return []Event{ev}
	}
	if m.certLevel != 0 && level >= m.certLevel {
		return nil
	}

	if m.certLevel == 0 {
		m.certSince = r.CheckedAt
	}
	m.certLevel = level
	reason := fmt.Sprintf("certificado vence em %d dias (faixa de %d)", days, level)
	if days < 0 {
		reason = "certificado vencido"
	}
	ev := m.event(EventCertExpiring, "", r.CheckedAt, reason, 0)
	ev.DaysLeft = &days
	return []Event{ev}
}

func (m *Machine) event(kind, incident string, at time.Time, reason string, d time.Duration) Event {
	return Event{
		Target:      m.cfg.Name,
		Event:       kind,
		Incident:    incident,
		At:          at,
		Reason:      reason,
		DurationSec: d.Seconds(),
	}
}

func msOf(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}
