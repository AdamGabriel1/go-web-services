// Package worker implementa o pool de execução, retry com backoff e graceful shutdown.
package worker

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/domain"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/metrics"
)

// Store é a porta de persistência do pool (implementada por store.Store).
type Store interface {
	Claim(ctx context.Context, now time.Time, lease time.Duration) (domain.Job, int64, bool, error)
	Heartbeat(ctx context.Context, jobID string, until time.Time) error
	MarkSucceeded(ctx context.Context, jobID string, attemptID int64, at time.Time) error
	RecordFailure(ctx context.Context, jobID string, attemptID int64, errMsg string,
		at time.Time, dead bool, nextRun time.Time) error
	Release(ctx context.Context, jobID string, attemptID int64, at time.Time) error
}

type Config struct {
	Concurrency     int
	PollInterval    time.Duration
	LeaseDuration   time.Duration
	BackoffBase     time.Duration
	BackoffMax      time.Duration
	ShutdownTimeout time.Duration
}

type Pool struct {
	store    Store
	registry *Registry
	cfg      Config
	log      *slog.Logger
	metrics  *metrics.Metrics
	notify   chan struct{}
	sem      chan struct{}
	wg       sync.WaitGroup
}

func NewPool(st Store, reg *Registry, cfg Config, log *slog.Logger, m *metrics.Metrics) *Pool {
	return &Pool{
		store: st, registry: reg, cfg: cfg, log: log, metrics: m,
		notify: make(chan struct{}, 1),
		sem:    make(chan struct{}, cfg.Concurrency),
	}
}

// Notify acorda o despachante quando entra um job novo. Não bloqueia.
func (p *Pool) Notify() {
	select {
	case p.notify <- struct{}{}:
	default:
	}
}

// Run despacha jobs até ctx ser cancelado e então executa o shutdown gracioso.
func (p *Pool) Run(ctx context.Context) error {
	execCtx, cancelExec := context.WithCancel(context.Background())
	defer cancelExec()

	ticker := time.NewTicker(p.cfg.PollInterval)
	defer ticker.Stop()

	p.log.Info("worker pool iniciado", "concurrency", p.cfg.Concurrency)
	for {
		if ctx.Err() != nil {
			return p.drain(cancelExec)
		}
		select {
		case <-ctx.Done():
			return p.drain(cancelExec)
		case p.sem <- struct{}{}:
		}

		job, attemptID, ok, err := p.store.Claim(ctx, time.Now(), p.cfg.LeaseDuration)
		if err != nil || !ok {
			<-p.sem
			if err != nil {
				p.log.Error("falha ao reivindicar job", "err", err)
			}
			p.wait(ctx, ticker.C)
			continue
		}
		p.wg.Add(1)
		go p.execute(execCtx, job, attemptID)
	}
}

// wait dorme sem busy-wait até chegar job novo, tick do poll ou cancelamento.
func (p *Pool) wait(ctx context.Context, tick <-chan time.Time) {
	select {
	case <-ctx.Done():
	case <-p.notify:
	case <-tick:
	}
}

// drain espera os workers até ShutdownTimeout; depois interrompe a execução.
func (p *Pool) drain(cancelExec context.CancelFunc) error {
	p.log.Info("shutdown: aguardando workers", "timeout", p.cfg.ShutdownTimeout)
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()

	timer := time.NewTimer(p.cfg.ShutdownTimeout)
	defer timer.Stop()
	select {
	case <-done:
		p.log.Info("shutdown concluído sem interrupções")
		return nil
	case <-timer.C:
	}

	p.log.Warn("timeout de shutdown: interrompendo jobs em execução")
	cancelExec()
	select {
	case <-done:
		return fmt.Errorf("jobs interrompidos por timeout de shutdown")
	case <-time.After(5 * time.Second):
		return fmt.Errorf("workers não responderam ao cancelamento")
	}
}

func (p *Pool) execute(ctx context.Context, job domain.Job, attemptID int64) {
	defer p.wg.Done()
	defer func() { <-p.sem }()
	p.metrics.Running.Add(1)
	defer p.metrics.Running.Add(-1)

	hbCtx, stopHB := context.WithCancel(ctx)
	go p.heartbeat(hbCtx, job.ID)
	err := p.invoke(ctx, job)
	stopHB()

	p.settle(ctx, job, attemptID, err)
}

func (p *Pool) heartbeat(ctx context.Context, jobID string) {
	t := time.NewTicker(p.cfg.LeaseDuration / 3)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := p.store.Heartbeat(ctx, jobID, time.Now().Add(p.cfg.LeaseDuration)); err != nil {
				p.log.Warn("heartbeat falhou", "job_id", jobID, "err", err)
			}
		}
	}
}

// invoke chama o handler e converte panic em erro.
func (p *Pool) invoke(ctx context.Context, job domain.Job) (err error) {
	h, ok := p.registry.Get(job.Type)
	if !ok {
		return Permanent(fmt.Errorf("handler não registrado para tipo %q", job.Type))
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return h.Handle(ctx, job)
}

func (p *Pool) settle(ctx context.Context, job domain.Job, attemptID int64, runErr error) {
	dbCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	now := time.Now()
	log := p.log.With("job_id", job.ID, "type", job.Type, "attempt", job.Attempts)

	switch {
	case runErr == nil:
		if err := p.store.MarkSucceeded(dbCtx, job.ID, attemptID, now); err != nil {
			log.Error("falha ao marcar sucesso", "err", err)
			return
		}
		p.metrics.Succeeded.Add(1)
		log.Info("job concluído")

	case ctx.Err() != nil:
		// Interrompido pelo shutdown: não consome uma tentativa.
		if err := p.store.Release(dbCtx, job.ID, attemptID, now); err != nil {
			log.Error("falha ao liberar job", "err", err)
			return
		}
		p.metrics.Interrupted.Add(1)
		log.Warn("job liberado por shutdown")

	default:
		p.metrics.HandlerErrors.Add(1)
		dead := IsPermanent(runErr) || job.Attempts > job.MaxRetries
		next := now
		if !dead {
			next = now.Add(Backoff(job.Attempts, p.cfg.BackoffBase, p.cfg.BackoffMax))
		}
		if err := p.store.RecordFailure(dbCtx, job.ID, attemptID, runErr.Error(), now, dead, next); err != nil {
			log.Error("falha ao registrar erro", "err", err)
			return
		}
		if dead {
			p.metrics.Dead.Add(1)
			log.Error("job movido para DLQ", "err", runErr)
		} else {
			p.metrics.Retried.Add(1)
			log.Warn("falha; retry agendado", "next_run", next, "err", runErr)
		}
	}
}

// Backoff = base·2^(n-1) limitado a ceiling, com jitter igual (entre metade e o valor).
func Backoff(attempt int, base, ceiling time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := base
	for i := 1; i < attempt && d < ceiling; i++ {
		d *= 2
	}
	if d > ceiling {
		d = ceiling
	}
	half := d / 2
	return half + time.Duration(rand.Int64N(int64(half)+1))
}
