package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/api"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/metrics"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/store"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/worker"
)

type config struct {
	Addr            string
	DBPath          string
	Concurrency     int
	PollInterval    time.Duration
	LeaseDuration   time.Duration
	BackoffBase     time.Duration
	BackoffMax      time.Duration
	ShutdownTimeout time.Duration
	WebhookTimeout  time.Duration
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := loadConfig()
	if err != nil {
		logger.Error("configuração inválida", "err", err)
		os.Exit(2)
	}
	if err := run(cfg, logger); err != nil {
		logger.Error("falha fatal", "err", err)
		os.Exit(1)
	}
}

func loadConfig() (config, error) {
	c := config{Addr: envString("HTTP_ADDR", ":8080"), DBPath: envString("DB_PATH", "gopulse.db")}
	var err error
	if c.Concurrency, err = envInt("WORKER_CONCURRENCY", 4); err != nil {
		return c, err
	}
	if c.PollInterval, err = envDuration("POLL_INTERVAL", 500*time.Millisecond); err != nil {
		return c, err
	}
	if c.LeaseDuration, err = envDuration("LEASE_DURATION", 5*time.Minute); err != nil {
		return c, err
	}
	if c.BackoffBase, err = envDuration("BACKOFF_BASE", time.Second); err != nil {
		return c, err
	}
	if c.BackoffMax, err = envDuration("BACKOFF_MAX", 5*time.Minute); err != nil {
		return c, err
	}
	if c.ShutdownTimeout, err = envDuration("SHUTDOWN_TIMEOUT", 30*time.Second); err != nil {
		return c, err
	}
	if c.WebhookTimeout, err = envDuration("WEBHOOK_TIMEOUT", 10*time.Second); err != nil {
		return c, err
	}
	if c.Concurrency < 1 {
		return c, errors.New("WORKER_CONCURRENCY deve ser >= 1")
	}
	if c.WebhookTimeout <= 0 {
		return c, errors.New("WEBHOOK_TIMEOUT deve ser > 0")
	}
	if c.PollInterval <= 0 || c.LeaseDuration < 3*time.Millisecond {
		return c, errors.New("POLL_INTERVAL deve ser > 0 e LEASE_DURATION >= 3ms")
	}
	return c, nil
}

func run(cfg config, logger *slog.Logger) error {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()

	m := &metrics.Metrics{}
	reg := worker.NewRegistry()
	if err := worker.RegisterBuiltins(reg, &http.Client{Timeout: cfg.WebhookTimeout}); err != nil {
		return err
	}
	pool := worker.NewPool(st, reg, worker.Config{
		Concurrency: cfg.Concurrency, PollInterval: cfg.PollInterval, LeaseDuration: cfg.LeaseDuration,
		BackoffBase: cfg.BackoffBase, BackoffMax: cfg.BackoffMax, ShutdownTimeout: cfg.ShutdownTimeout,
	}, logger, m)

	apiSrv := api.NewServer(api.Options{
		Store: st, Notify: pool.Notify, IsKnown: reg.Has, Metrics: m,
		Logger: logger, DefaultMaxRetries: 3,
	})
	httpSrv := &http.Server{
		Addr: cfg.Addr, Handler: apiSrv.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	poolDone := make(chan error, 1)
	go func() { poolDone <- pool.Run(ctx) }()

	httpErr := make(chan error, 1)
	go func() { httpErr <- httpSrv.ListenAndServe() }()
	logger.Info("gopulse escutando", "addr", cfg.Addr)

	select {
	case err := <-httpErr:
		stop()
		<-poolDone
		return err
	case <-ctx.Done():
	}

	logger.Info("sinal recebido: iniciando graceful shutdown")
	apiSrv.SetDraining(true)
	shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shCtx); err != nil {
		logger.Warn("shutdown HTTP incompleto", "err", err)
	}
	if err := <-poolDone; err != nil {
		logger.Warn("shutdown com jobs interrompidos", "err", err)
	}
	return nil
}

func envString(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

func envDuration(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}
