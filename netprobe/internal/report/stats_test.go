package report

import (
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/store"
)

func TestPercentileNearestRank(t *testing.T) {
	xs := make([]float64, 100)
	for i := range xs {
		xs[i] = float64(i + 1)
	}
	cases := map[float64]float64{1: 1, 50: 50, 95: 95, 99: 99, 100: 100}
	for p, want := range cases {
		if got := Percentile(xs, p); got != want {
			t.Errorf("Percentile(p=%v) = %v, quer %v", p, got, want)
		}
	}
}

func TestPercentileEmpty(t *testing.T) {
	if got := Percentile(nil, 95); got != 0 {
		t.Errorf("Percentile(vazio) = %v, quer 0", got)
	}
}

func TestBuildUptimeAndLatency(t *testing.T) {
	samples := []store.Sample{
		{Target: "a", OK: true, TotalMs: 10},
		{Target: "a", OK: true, TotalMs: 20},
		{Target: "a", OK: true, TotalMs: 30},
		{Target: "a", OK: false},
	}
	rep := Build(time.Now(), samples, nil)
	if len(rep.Targets) != 1 {
		t.Fatalf("alvos = %d", len(rep.Targets))
	}
	s := rep.Targets[0]
	if s.UptimePct != 75 {
		t.Errorf("UptimePct = %v, quer 75", s.UptimePct)
	}
	if s.AvgMs != 20 {
		t.Errorf("AvgMs = %v, quer 20", s.AvgMs)
	}
	if s.P50Ms != 20 || s.P95Ms != 30 {
		t.Errorf("p50=%v p95=%v", s.P50Ms, s.P95Ms)
	}
}
