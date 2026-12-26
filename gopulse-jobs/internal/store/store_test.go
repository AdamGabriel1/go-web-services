package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/domain"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func newJob(typ string, maxRetries int, key string) domain.Job {
	now := time.Now().UTC()
	return domain.Job{
		ID: domain.NewID(), Type: typ, Payload: []byte(`{}`), Status: domain.StatusPending,
		MaxRetries: maxRetries, RunAt: now, IdempotencyKey: key, CreatedAt: now, UpdatedAt: now,
	}
}

func TestEnqueueIdempotencyKey(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	a, created, err := st.Enqueue(ctx, newJob("sleep_demo", 3, "k1"))
	if err != nil || !created {
		t.Fatalf("primeiro enqueue: created=%v err=%v", created, err)
	}
	b, created, err := st.Enqueue(ctx, newJob("sleep_demo", 3, "k1"))
	if err != nil || created {
		t.Fatalf("segundo enqueue deveria reaproveitar: created=%v err=%v", created, err)
	}
	if a.ID != b.ID {
		t.Fatalf("ids diferentes: %s vs %s", a.ID, b.ID)
	}
}

func TestClaimIsExclusiveAndRespectsRunAt(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	j := newJob("sleep_demo", 3, "")
	j.RunAt = time.Now().Add(time.Hour)
	if _, _, err := st.Enqueue(ctx, j); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := st.Claim(ctx, time.Now(), time.Minute); ok {
		t.Fatal("job com run_at futuro não deveria ser reivindicado")
	}
	future := time.Now().Add(2 * time.Hour)
	if _, _, ok, _ := st.Claim(ctx, future, time.Minute); !ok {
		t.Fatal("job deveria ser reivindicado após run_at")
	}
	if _, _, ok, _ := st.Claim(ctx, future, time.Minute); ok {
		t.Fatal("o mesmo job não pode ser reivindicado duas vezes")
	}
}

func TestRetryThenDeadLetter(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	j, _, _ := st.Enqueue(ctx, newJob("fail_demo", 1, ""))

	now := time.Now()
	_, att, _, _ := st.Claim(ctx, now, time.Minute)
	if err := st.RecordFailure(ctx, j.ID, att, "boom", now, false, now); err != nil {
		t.Fatal(err)
	}
	_, att, ok, _ := st.Claim(ctx, now, time.Minute)
	if !ok {
		t.Fatal("job com retry disponível deveria ser reivindicado")
	}
	if err := st.RecordFailure(ctx, j.ID, att, "boom", now, true, now); err != nil {
		t.Fatal(err)
	}

	got, _ := st.Get(ctx, j.ID)
	if got.Status != domain.StatusDead || got.Attempts != 2 || got.LastError != "boom" {
		t.Fatalf("estado inesperado: %+v", got)
	}
	atts, _ := st.Attempts(ctx, j.ID)
	if len(atts) != 2 || atts[0].Outcome != "failed" {
		t.Fatalf("histórico inesperado: %+v", atts)
	}
}

func TestReleaseDoesNotConsumeAttempt(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	j, _, _ := st.Enqueue(ctx, newJob("sleep_demo", 3, ""))
	_, att, _, _ := st.Claim(ctx, time.Now(), time.Minute)
	if err := st.Release(ctx, j.ID, att, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Get(ctx, j.ID)
	if got.Status != domain.StatusPending || got.Attempts != 0 {
		t.Fatalf("release inesperado: %+v", got)
	}
}

func TestExpiredLeaseIsReclaimed(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	st.Enqueue(ctx, newJob("sleep_demo", 3, ""))
	if _, _, ok, _ := st.Claim(ctx, time.Now(), time.Millisecond); !ok {
		t.Fatal("primeiro claim falhou")
	}
	if _, _, ok, _ := st.Claim(ctx, time.Now().Add(time.Second), time.Minute); !ok {
		t.Fatal("lease expirado deveria permitir reivindicação")
	}
}

func TestRequeueAndCancel(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	j, _, _ := st.Enqueue(ctx, newJob("fail_demo", 0, ""))
	_, att, _, _ := st.Claim(ctx, time.Now(), time.Minute)
	st.RecordFailure(ctx, j.ID, att, "x", time.Now(), true, time.Now())

	if _, err := st.Requeue(ctx, j.ID); err != nil {
		t.Fatalf("requeue de dead falhou: %v", err)
	}
	if _, err := st.Requeue(ctx, j.ID); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("requeue de pending deveria falhar com ErrInvalidState, veio %v", err)
	}
	if _, err := st.Cancel(ctx, j.ID); err != nil {
		t.Fatalf("cancel de pending falhou: %v", err)
	}
	if _, _, ok, _ := st.Claim(ctx, time.Now(), time.Minute); ok {
		t.Fatal("job cancelado não deve ser reivindicado")
	}
}
