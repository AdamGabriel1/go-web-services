package report

import (
	"fmt"
	"io"
	"sort"
	"text/tabwriter"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/store"
)

// TargetStats resume um alvo no período.
// Latência (média e percentis) considera só as sondagens bem-sucedidas.
type TargetStats struct {
	Target    string  `json:"target"`
	Checks    int     `json:"checks"`
	Up        int     `json:"up"`
	UptimePct float64 `json:"uptime_pct"`
	AvgMs     float64 `json:"avg_ms"`
	P50Ms     float64 `json:"p50_ms"`
	P95Ms     float64 `json:"p95_ms"`
	P99Ms     float64 `json:"p99_ms"`
}

// Report é o relatório de um período.
type Report struct {
	Since     time.Time        `json:"since"`
	Targets   []TargetStats    `json:"targets"`
	Incidents []store.Incident `json:"incidents"`
}

// Build agrega as sondagens por alvo e mantém os incidentes recebidos.
func Build(since time.Time, samples []store.Sample, incidents []store.Incident) Report {
	type acc struct {
		checks, up int
		lat        []float64
	}
	byTarget := map[string]*acc{}
	for _, s := range samples {
		a := byTarget[s.Target]
		if a == nil {
			a = &acc{}
			byTarget[s.Target] = a
		}
		a.checks++
		if s.OK {
			a.up++
			a.lat = append(a.lat, s.TotalMs)
		}
	}

	names := make([]string, 0, len(byTarget))
	for name := range byTarget {
		names = append(names, name)
	}
	sort.Strings(names)

	stats := make([]TargetStats, 0, len(names))
	for _, name := range names {
		a := byTarget[name]
		sort.Float64s(a.lat)
		stats = append(stats, TargetStats{
			Target:    name,
			Checks:    a.checks,
			Up:        a.up,
			UptimePct: float64(a.up) / float64(a.checks) * 100,
			AvgMs:     Mean(a.lat),
			P50Ms:     Percentile(a.lat, 50),
			P95Ms:     Percentile(a.lat, 95),
			P99Ms:     Percentile(a.lat, 99),
		})
	}
	return Report{Since: since, Targets: stats, Incidents: incidents}
}

// WriteTable escreve o relatório como tabela para o terminal.
func (r Report) WriteTable(w io.Writer) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ALVO\tCHECAGENS\tUPTIME\tMÉDIA\tp50\tp95\tp99")
	for _, t := range r.Targets {
		fmt.Fprintf(tw, "%s\t%d\t%.2f%%\t%.1f ms\t%.1f ms\t%.1f ms\t%.1f ms\n",
			t.Target, t.Checks, t.UptimePct, t.AvgMs, t.P50Ms, t.P95Ms, t.P99Ms)
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	fmt.Fprintf(w, "\nIncidentes desde %s: %d\n", r.Since.Format("2006-01-02 15:04"), len(r.Incidents))
	for _, in := range r.Incidents {
		status := "aberto"
		if in.ResolvedAt != nil {
			status = "resolvido em " + in.ResolvedAt.Sub(in.StartedAt).Round(time.Second).String()
		}
		fmt.Fprintf(w, "  [%s] %s  %s  (%s)\n",
			in.Kind, in.Target, in.StartedAt.Format("2006-01-02 15:04:05"), status)
	}
	return nil
}
