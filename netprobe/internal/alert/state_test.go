package alert

import (
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
)

var base = time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)

func newTarget() config.Target {
	return config.Target{
		Name:             "site",
		FailureThreshold: 3,
		DegradedLatency:  config.Duration{Duration: 500 * time.Millisecond},
		CertWarnDays:     []int{30, 15, 7},
	}
}

func at(i int) time.Time { return base.Add(time.Duration(i) * time.Minute) }

func okAt(i int, ms float64) probe.Result {
	return probe.Result{OK: true, CheckedAt: at(i), TotalMs: ms}
}

func failAt(i int) probe.Result {
	return probe.Result{OK: false, Err: "timeout", CheckedAt: at(i)}
}

func certAt(i, days int) probe.Result {
	d := days
	return probe.Result{OK: true, CheckedAt: at(i), TotalMs: 10, CertDaysLeft: &d}
}

func feed(m *Machine, rs ...probe.Result) []Event {
	var all []Event
	for _, r := range rs {
		all = append(all, m.Observe(r)...)
	}
	return all
}

func TestDownAfterThresholdAndResolved(t *testing.T) {
	m := NewMachine(newTarget())

	if evs := feed(m, failAt(0), failAt(1)); len(evs) != 0 || m.State() != Up {
		t.Fatalf("abaixo do limiar: evs=%v state=%s", evs, m.State())
	}

	evs := feed(m, failAt(2))
	if len(evs) != 1 || evs[0].Event != EventDown || m.State() != Down {
		t.Fatalf("no limiar: evs=%+v state=%s", evs, m.State())
	}

	if evs := feed(m, failAt(3)); len(evs) != 0 {
		t.Fatalf("falha repetida não deve gerar novo evento: %+v", evs)
	}

	evs = feed(m, okAt(4, 10))
	if len(evs) != 1 || evs[0].Event != EventResolved || evs[0].Incident != EventDown {
		t.Fatalf("recuperação: evs=%+v", evs)
	}
	if evs[0].DurationSec != 120 {
		t.Errorf("duração da queda = %v s, quer 120 s", evs[0].DurationSec)
	}
	if m.State() != Up {
		t.Errorf("state = %s, quer UP", m.State())
	}
}

func TestDegradedAndRecovery(t *testing.T) {
	m := NewMachine(newTarget())

	evs := feed(m, okAt(0, 900))
	if len(evs) != 1 || evs[0].Event != EventDegraded || m.State() != Degraded {
		t.Fatalf("lento: evs=%+v state=%s", evs, m.State())
	}

	evs = feed(m, okAt(1, 10))
	if len(evs) != 1 || evs[0].Event != EventResolved || evs[0].Incident != EventDegraded {
		t.Fatalf("voltou ao normal: evs=%+v", evs)
	}
}

func TestDownToDegradedClosesDownFirst(t *testing.T) {
	m := NewMachine(newTarget())
	feed(m, failAt(0), failAt(1), failAt(2))

	evs := feed(m, okAt(3, 900))
	if len(evs) != 2 {
		t.Fatalf("evs = %+v, quer RESOLVED DOWN e depois DEGRADED", evs)
	}
	if evs[0].Event != EventResolved || evs[0].Incident != EventDown {
		t.Errorf("primeiro evento = %+v", evs[0])
	}
	if evs[1].Event != EventDegraded {
		t.Errorf("segundo evento = %+v", evs[1])
	}
}

func TestCertAlertsOncePerTier(t *testing.T) {
	m := NewMachine(newTarget())

	if evs := feed(m, certAt(0, 90)); len(evs) != 0 {
		t.Fatalf("90 dias não deve alertar: %+v", evs)
	}

	evs := feed(m, certAt(1, 20))
	if len(evs) != 1 || evs[0].Event != EventCertExpiring || evs[0].DaysLeft == nil || *evs[0].DaysLeft != 20 {
		t.Fatalf("faixa de 30: evs=%+v", evs)
	}
	if evs := feed(m, certAt(2, 25)); len(evs) != 0 {
		t.Fatalf("mesma faixa não deve repetir: %+v", evs)
	}

	if evs := feed(m, certAt(3, 10)); len(evs) != 1 || evs[0].Event != EventCertExpiring {
		t.Fatalf("faixa de 15: evs=%+v", evs)
	}
	if evs := feed(m, certAt(4, 5)); len(evs) != 1 || evs[0].Event != EventCertExpiring {
		t.Fatalf("faixa de 7: evs=%+v", evs)
	}

	evs = feed(m, certAt(5, 90))
	if len(evs) != 1 || evs[0].Event != EventResolved || evs[0].Incident != EventCertExpiring {
		t.Fatalf("renovado: evs=%+v", evs)
	}
	if evs[0].DurationSec != 240 {
		t.Errorf("duração do alerta = %v s, quer 240 s", evs[0].DurationSec)
	}
}

func TestExpiredCertIsReported(t *testing.T) {
	m := NewMachine(newTarget())
	evs := feed(m, certAt(0, -1))
	if len(evs) != 1 || evs[0].Event != EventCertExpiring || evs[0].Reason != "certificado vencido" {
		t.Fatalf("certificado vencido: evs=%+v", evs)
	}
}
