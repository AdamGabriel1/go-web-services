// Comando netprobe: check (sondagem única), watch (monitor contínuo) e report (histórico).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/alert"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/dashboard"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/minidb"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/report"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/store"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/web"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "check":
		err = runCheck(os.Args[2:])
	case "watch":
		err = runWatch(os.Args[2:])
	case "report":
		err = runReport(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `uso:
  netprobe check [--json] [--timeout 5s] [--expect 200] <url|host:porta>
  netprobe watch --config targets.json [--log-level info] [--http 127.0.0.1:8090]
  netprobe report [--db netprobe.db] [--since 24h] [--json]

As opções devem vir antes do alvo.
`)
}

// runCheck faz uma sondagem única e imprime o resultado.
func runCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "saída em JSON")
	timeout := fs.Duration("timeout", config.DefaultTimeout, "timeout da sondagem")
	expect := fs.Int("expect", config.DefaultExpectStatus, "status HTTP esperado")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("informe um alvo: URL http(s) ou host:porta")
	}

	t, err := config.AdHoc(fs.Arg(0), *timeout, *expect)
	if err != nil {
		return err
	}
	r := probe.Run(context.Background(), t)

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(r); err != nil {
			return err
		}
	} else {
		printCheck(os.Stdout, r)
	}
	if !r.OK {
		return fmt.Errorf("alvo falhou: %s", r.Err)
	}
	return nil
}

func printCheck(w io.Writer, r probe.Result) {
	estado := "OK"
	if !r.OK {
		estado = "FALHA"
	}
	fmt.Fprintf(w, "%s  %s  (%s)\n", estado, r.Target, r.Type)
	line(w, "DNS", r.DNSMs)
	line(w, "TCP connect", r.ConnectMs)
	line(w, "TLS handshake", r.TLSMs)
	line(w, "TTFB", r.TTFBMs)
	line(w, "Total", r.TotalMs)
	if r.StatusCode != 0 {
		fmt.Fprintf(w, "HTTP status:  %d\n", r.StatusCode)
	}
	if r.CertDaysLeft != nil {
		fmt.Fprintf(w, "Certificado:  %s (emissor: %s)\n", r.CertSubject, r.CertIssuer)
		fmt.Fprintf(w, "SANs:         %s\n", strings.Join(r.CertSANs, ", "))
		fmt.Fprintf(w, "Expira em:    %d dias\n", *r.CertDaysLeft)
	}
	if r.Err != "" {
		fmt.Fprintf(w, "Erro:         %s\n", r.Err)
	}
}

// line imprime uma fase de latência, pulando as que não foram medidas.
func line(w io.Writer, label string, v float64) {
	if v == 0 {
		return
	}
	fmt.Fprintf(w, "%-14s %9.2f ms\n", label+":", v)
}

// runWatch monitora todos os alvos até SIGINT ou SIGTERM.
func runWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "arquivo JSON de alvos (obrigatório)")
	logLevel := fs.String("log-level", "info", "debug, info, warn ou error")
	httpAddr := fs.String("http", "", "endereço do painel web (ex.: 127.0.0.1:8090); vazio desliga")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *cfgPath == "" {
		return errors.New("--config é obrigatório")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	logger := newLogger(*logLevel)

	st, err := store.Open(cfg.Database)
	if err != nil {
		return err
	}
	defer st.Close()

	// shortcut: fecha no horário da partida, não no da recuperação real (que não sabemos);
	// para registrar a queda até o fim, a máquina deveria ser restaurada do banco.
	if err := st.CloseOpenIncidents(time.Now()); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	notifier := alert.NewNotifier(cfg.Webhook)
	notifier.Queue = cfg.Queue
	var mirror *minidb.Mirror
	if cfg.MiniDB != "" {
		if mirror, err = minidb.Open(cfg.MiniDB); err != nil {
			return err
		}
		defer func() {
			if err := mirror.Close(); err != nil {
				logger.Error("fechando o minidb", "erro", err)
			}
		}()
	}
	live := dashboard.NewLive()

	var wg sync.WaitGroup
	if *httpAddr != "" {
		// Abre a porta antes de monitorar: porta ocupada deve falhar já na partida.
		ln, err := net.Listen("tcp", *httpAddr)
		if err != nil {
			return fmt.Errorf("painel web: %w", err)
		}
		local := web.IsLoopback(*httpAddr)
		if !local {
			logger.Warn("painel web sem autenticação exposto na rede", "addr", *httpAddr)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := web.Serve(ctx, ln, dashboard.Handler(cfg, st, live, local)); err != nil {
				logger.Error("painel web encerrou", "erro", err)
			}
		}()
		logger.Info("painel web", "url", "http://"+ln.Addr().String())
	}
	for i := range cfg.Targets {
		t := cfg.Targets[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			watchTarget(ctx, t, st, mirror, notifier, live, logger)
		}()
	}
	logger.Info("monitoramento iniciado", "alvos", len(cfg.Targets), "banco", cfg.Database)
	wg.Wait()
	logger.Info("monitoramento encerrado")
	return nil
}

// watchTarget roda as sondagens de um alvo no seu intervalo.
func watchTarget(ctx context.Context, t config.Target, st *store.Store, mirror *minidb.Mirror, n *alert.Notifier, live *dashboard.Live, log *slog.Logger) {
	m := alert.NewMachine(t)
	ticker := time.NewTicker(t.Interval.Duration)
	defer ticker.Stop()

	for {
		r := probe.Run(ctx, t)
		if ctx.Err() != nil {
			return // resultado interrompido pelo encerramento: não é uma falha real
		}
		if err := st.SaveResult(r); err != nil {
			log.Error("gravando sondagem", "alvo", t.Name, "erro", err)
		}
		if err := mirror.Save(r); err != nil {
			log.Error("copiando sondagem para o minidb", "alvo", t.Name, "erro", err)
		}
		log.Debug("sondagem", "alvo", t.Name, "ok", r.OK, "total_ms", r.TotalMs)

		evs := m.Observe(r)
		live.Set(r, m.State())
		for _, ev := range evs {
			handleEvent(ctx, ev, st, n, log)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// handleEvent grava o incidente, registra no log e envia o webhook.
func handleEvent(ctx context.Context, ev alert.Event, st *store.Store, n *alert.Notifier, log *slog.Logger) {
	var err error
	if ev.Event == alert.EventResolved {
		err = st.CloseIncident(ev.Target, ev.Incident, ev.At)
	} else {
		err = st.OpenIncident(ev.Target, ev.Event, ev.At, ev.Reason)
	}
	if err != nil {
		log.Error("registrando incidente", "alvo", ev.Target, "erro", err)
	}
	log.Info("evento", "alvo", ev.Target, "evento", ev.Event, "motivo", ev.Reason)

	if err := n.Send(ctx, ev); err != nil {
		log.Error("enviando webhook", "alvo", ev.Target, "evento", ev.Event, "erro", err)
	}
}

func newLogger(level string) *slog.Logger {
	var lv slog.Level
	if err := lv.UnmarshalText([]byte(level)); err != nil {
		lv = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: lv}))
}

// runReport mostra uptime, latências e incidentes de uma janela de tempo.
func runReport(args []string) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	dbPath := fs.String("db", config.DefaultDatabase, "arquivo SQLite")
	sinceArg := fs.String("since", "24h", "janela do relatório (ex.: 24h, 168h)")
	asJSON := fs.Bool("json", false, "saída em JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	d, err := time.ParseDuration(*sinceArg)
	if err != nil || d <= 0 {
		return fmt.Errorf("--since inválido: %q", *sinceArg)
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	since := time.Now().Add(-d)
	samples, err := st.Samples(since)
	if err != nil {
		return err
	}
	incidents, err := st.Incidents(since)
	if err != nil {
		return err
	}
	rep := report.Build(since, samples, incidents)

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	return rep.WriteTable(os.Stdout)
}
