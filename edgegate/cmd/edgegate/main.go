package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/AdamGabriel1/go-web-services/edgegate/internal/config"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/health"
	"github.com/AdamGabriel1/go-web-services/edgegate/internal/proxy"
)

func main() {
	path := flag.String("config", "config.json", "caminho do arquivo de configuração")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(*path, logger); err != nil {
		logger.Error("edgegate encerrou com erro", "err", err)
		os.Exit(1)
	}
}

func run(path string, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	gw, err := proxy.NewGateway(cfg, log)
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		config.Watch(ctx, path, 2*time.Second, log, func(c *config.Config) {
			if err := gw.Reload(c); err != nil {
				log.Error("falha ao aplicar configuração", "err", err)
				return
			}
			log.Info("configuração recarregada")
		})
	}()
	go func() {
		defer wg.Done()
		health.New(cfg.Health, gw.Backends, log).Run(ctx)
	}()
	go func() {
		defer wg.Done()
		gw.RunMaintenance(ctx)
	}()

	addrs := []string{cfg.Listen}
	for _, rt := range cfg.Routes {
		if rt.Listen != "" && !slices.Contains(addrs, rt.Listen) {
			addrs = append(addrs, rt.Listen)
		}
	}
	srv := &http.Server{
		Handler:           gw.Handler(),
		ReadHeaderTimeout: cfg.Timeouts.ReadHeader.D(),
		IdleTimeout:       cfg.Timeouts.Idle.D(),
	}
	errCh := make(chan error, len(addrs))
	for _, addr := range addrs {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			srv.Close()
			stop()
			wg.Wait()
			return err
		}
		go func() { errCh <- srv.Serve(ln) }()
	}
	log.Info("edgegate ouvindo", "listen", addrs, "login", cfg.Auth.Enabled)

	select {
	case err := <-errCh:
		srv.Close()
		stop()
		wg.Wait()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	log.Info("encerrando graciosamente")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Timeouts.Shutdown.D())
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	stop()
	wg.Wait()
	return err
}
