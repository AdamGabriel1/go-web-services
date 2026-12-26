package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
)

func TestStoreRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "teste.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Now()
	days := 12
	bad := probe.Result{Target: "site", Type: "http", CheckedAt: now, OK: false,
		Err: "timeout", TotalMs: 100, CertDaysLeft: &days}
	good := probe.Result{Target: "site", Type: "http", CheckedAt: now, OK: true, TotalMs: 50}
	if err := st.SaveResult(bad); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveResult(good); err != nil {
		t.Fatal(err)
	}

	samples, err := st.Samples(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 2 {
		t.Fatalf("amostras = %d, quer 2", len(samples))
	}

	if err := st.OpenIncident("site", "DOWN", now, "timeout"); err != nil {
		t.Fatal(err)
	}
	incs, err := st.Incidents(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(incs) != 1 || incs[0].ResolvedAt != nil {
		t.Fatalf("incidente aberto esperado: %+v", incs)
	}

	if err := st.CloseIncident("site", "DOWN", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	incs, err = st.Incidents(now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(incs) != 1 || incs[0].ResolvedAt == nil {
		t.Fatalf("incidente deveria estar fechado: %+v", incs)
	}
}

func TestCloseOpenIncidentsOnStartup(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	if err := st.OpenIncident("site", "DOWN", now.Add(-time.Hour), "caiu"); err != nil {
		t.Fatal(err)
	}
	if err := st.CloseOpenIncidents(now); err != nil {
		t.Fatal(err)
	}
	ins, err := st.Incidents(now.Add(-2 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(ins) != 1 || ins[0].ResolvedAt == nil {
		t.Fatalf("incidente deveria estar fechado: %+v", ins)
	}
}
