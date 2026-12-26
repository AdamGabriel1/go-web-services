// Package metrics expõe contadores atômicos no formato texto do Prometheus.
package metrics

import (
	"fmt"
	"io"
	"sort"
	"sync/atomic"
)

type Metrics struct {
	Enqueued      atomic.Int64
	Succeeded     atomic.Int64
	Retried       atomic.Int64
	Dead          atomic.Int64
	Interrupted   atomic.Int64
	HandlerErrors atomic.Int64
	Running       atomic.Int64
}

func (m *Metrics) WritePrometheus(w io.Writer, jobsByStatus map[string]int64) {
	write := func(kind, name, help string, v int64) {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n%s %d\n", name, help, name, kind, name, v)
	}
	write("counter", "gopulse_jobs_enqueued_total", "Jobs enfileirados.", m.Enqueued.Load())
	write("counter", "gopulse_jobs_succeeded_total", "Jobs concluídos com sucesso.", m.Succeeded.Load())
	write("counter", "gopulse_jobs_retried_total", "Falhas que agendaram retry.", m.Retried.Load())
	write("counter", "gopulse_jobs_dead_total", "Jobs enviados para a DLQ.", m.Dead.Load())
	write("counter", "gopulse_jobs_interrupted_total", "Jobs liberados por shutdown.", m.Interrupted.Load())
	write("counter", "gopulse_handler_errors_total", "Erros retornados pelos handlers.", m.HandlerErrors.Load())
	write("gauge", "gopulse_jobs_running", "Jobs em execução agora.", m.Running.Load())

	fmt.Fprint(w, "# HELP gopulse_jobs_by_status Jobs persistidos por status.\n# TYPE gopulse_jobs_by_status gauge\n")
	keys := make([]string, 0, len(jobsByStatus))
	for k := range jobsByStatus {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "gopulse_jobs_by_status{status=%q} %d\n", k, jobsByStatus[k])
	}
}
