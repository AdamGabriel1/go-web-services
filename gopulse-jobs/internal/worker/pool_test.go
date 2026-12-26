package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/domain"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/metrics"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/store"
)

type harness struct {
	t      *testing.T
	st     *store.Store
	m      *metrics.Metrics
	cancel context.CancelFunc
	done   chan error
	once   sync.Once
	err    error
}

func newHarness(t *testing.T, reg *Registry, shutdown time.Duration) *harness {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m := &metrics.Metrics{}
	cfg := Config{
		Concurrency: 2, PollInterval: 5 * time.Millisecond, LeaseDuration: time.Second,
		BackoffBase: time.Millisecond, BackoffMax: 5 * time.Millisecond, ShutdownTimeout: shutdown,
	}
	pool := NewPool(st, reg, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), m)
	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{t: t, st: st, m: m, cancel: cancel, done: make(chan error, 1)}
	go func() { h.done <- pool.Run(ctx) }()
	t.Cleanup(func() { h.stop() })
	return h
}

func (h *harness) stop() error {
	h.once.Do(func() {
		h.cancel()
		h.err = <-h.done
	})
	return h.err
}

func (h *harness) enqueue(typ string, maxRetries int) domain.Job {
	h.t.Helper()
	now := time.Now().UTC()
	j, _, err := h.st.Enqueue(context.Background(), domain.Job{
		ID: domain.NewID(), Type: typ, Payload: []byte(`{}`), Status: domain.StatusPending,
		MaxRetries: maxRetries, RunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return j
}

func (h *harness) job(id string) domain.Job {
	h.t.Helper()
	j, err := h.st.Get(context.Background(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return j
}

func waitFor(t *testing.T, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condição não atingida no prazo")
}

func TestPoolRetriesThenSucceeds(t *testing.T) {
	reg := NewRegistry()
	var calls atomic.Int32
	reg.Register("flaky", HandlerFunc(func(ctx context.Context, j domain.Job) error {
		if calls.Add(1) <= 2 {
			return errors.New("transitório")
		}
		return nil
	}))
	h := newHarness(t, reg, time.Second)
	j := h.enqueue("flaky", 3)
	waitFor(t, 5*time.Second, func() bool { return h.job(j.ID).Status == domain.StatusSucceeded })
	if got := h.job(j.ID); got.Attempts != 3 {
		t.Fatalf("esperava 3 tentativas, veio %d", got.Attempts)
	}
}

func TestPoolMovesToDLQAfterRetries(t *testing.T) {
	reg := NewRegistry()
	reg.Register("fail", HandlerFunc(func(ctx context.Context, j domain.Job) error {
		return errors.New("sempre falha")
	}))
	h := newHarness(t, reg, time.Second)
	j := h.enqueue("fail", 1)
	waitFor(t, 5*time.Second, func() bool { return h.job(j.ID).Status == domain.StatusDead })
	if got := h.job(j.ID); got.Attempts != 2 {
		t.Fatalf("maxRetries=1 deveria dar 2 tentativas, veio %d", got.Attempts)
	}
	waitFor(t, time.Second, func() bool { return h.m.Dead.Load() == 1 })
}

func TestPermanentErrorGoesStraightToDLQ(t *testing.T) {
	reg := NewRegistry()
	reg.Register("bad", HandlerFunc(func(ctx context.Context, j domain.Job) error {
		return Permanent(errors.New("payload ruim"))
	}))
	h := newHarness(t, reg, time.Second)
	j := h.enqueue("bad", 5)
	waitFor(t, 5*time.Second, func() bool { return h.job(j.ID).Status == domain.StatusDead })
	if got := h.job(j.ID); got.Attempts != 1 {
		t.Fatalf("erro permanente não deve ser repetido, tentativas=%d", got.Attempts)
	}
}

func TestPanicIsRecordedAsFailure(t *testing.T) {
	reg := NewRegistry()
	reg.Register("panic", HandlerFunc(func(ctx context.Context, j domain.Job) error {
		panic("kaboom")
	}))
	h := newHarness(t, reg, time.Second)
	j := h.enqueue("panic", 0)
	waitFor(t, 5*time.Second, func() bool { return h.job(j.ID).Status == domain.StatusDead })
	if got := h.job(j.ID); got.LastError != "panic: kaboom" {
		t.Fatalf("erro inesperado: %q", got.LastError)
	}
}

func TestGracefulShutdownReleasesRunningJob(t *testing.T) {
	reg := NewRegistry()
	started := make(chan struct{}, 1)
	reg.Register("block", HandlerFunc(func(ctx context.Context, j domain.Job) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}))
	h := newHarness(t, reg, 30*time.Millisecond)
	j := h.enqueue("block", 3)

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("handler não iniciou")
	}
	// Shutdown com timeout curto: o erro de "interrompido" é o esperado.
	_ = h.stop()

	got := h.job(j.ID)
	if got.Status != domain.StatusPending || got.Attempts != 0 {
		t.Fatalf("job deveria voltar a pending sem consumir tentativa: %+v", got)
	}
	atts, _ := h.st.Attempts(context.Background(), j.ID)
	if len(atts) != 1 || atts[0].Outcome != "interrupted" {
		t.Fatalf("histórico inesperado: %+v", atts)
	}
}

func TestBackoffWithinBounds(t *testing.T) {
	base, ceiling := 100*time.Millisecond, time.Second
	for attempt := 1; attempt <= 20; attempt++ {
		for i := 0; i < 50; i++ {
			if d := Backoff(attempt, base, ceiling); d < 0 || d > ceiling {
				t.Fatalf("backoff fora do intervalo: %v", d)
			}
		}
	}
	if d := Backoff(1, base, ceiling); d < base/2 || d > base {
		t.Fatalf("primeira tentativa fora de [base/2, base]: %v", d)
	}
	if d := Backoff(10, base, ceiling); d < ceiling/2 || d > ceiling {
		t.Fatalf("tentativa alta deveria saturar no teto: %v", d)
	}
}
