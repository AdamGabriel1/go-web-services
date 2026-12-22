package proxy

import (
	"math"
	"sort"
	"sync"
	"time"
)

type sample struct {
	at time.Time
	d  time.Duration
}

type Quantiles struct {
	Count         int
	P50, P95, P99 time.Duration
}

// LatencyWindow guarda latências numa janela deslizante de tempo e tamanho limitado.
type LatencyWindow struct {
	mu       sync.Mutex
	span     time.Duration
	capacity int
	samples  []sample
	now      func() time.Time
}

func NewLatencyWindow(span time.Duration, capacity int) *LatencyWindow {
	return &LatencyWindow{span: span, capacity: capacity, now: time.Now}
}

func (w *LatencyWindow) Observe(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	w.prune(now)
	if len(w.samples) >= w.capacity {
		w.samples = w.samples[1:]
	}
	w.samples = append(w.samples, sample{at: now, d: d})
}

func (w *LatencyWindow) prune(now time.Time) {
	cut := now.Add(-w.span)
	i := 0
	for i < len(w.samples) && w.samples[i].at.Before(cut) {
		i++
	}
	w.samples = w.samples[i:]
}

func (w *LatencyWindow) Quantiles() Quantiles {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prune(w.now())
	n := len(w.samples)
	if n == 0 {
		return Quantiles{}
	}
	ds := make([]time.Duration, n)
	for i, s := range w.samples {
		ds[i] = s.d
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	return Quantiles{Count: n, P50: percentile(ds, 0.50), P95: percentile(ds, 0.95), P99: percentile(ds, 0.99)}
}

// percentile usa o método nearest-rank.
func percentile(sorted []time.Duration, p float64) time.Duration {
	rank := int(math.Ceil(p*float64(len(sorted)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(sorted) {
		rank = len(sorted) - 1
	}
	return sorted[rank]
}
