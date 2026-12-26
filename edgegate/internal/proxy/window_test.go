package proxy

import (
	"testing"
	"time"
)

func TestLatencyQuantiles(t *testing.T) {
	w := NewLatencyWindow(time.Minute, 4096)
	for i := 1; i <= 100; i++ {
		w.Observe(time.Duration(i) * time.Millisecond)
	}
	q := w.Quantiles()
	if q.Count != 100 || q.P50 != 50*time.Millisecond || q.P95 != 95*time.Millisecond || q.P99 != 99*time.Millisecond {
		t.Fatalf("quantis incorretos: %+v", q)
	}
}
