// Package dashboard expõe o painel web do monitor e sua API JSON.
package dashboard

import (
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/alert"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/report"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/store"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/web"
)

const (
	maxWindow = 31 * 24 * time.Hour
	buckets   = 120
)

// Live guarda o último resultado e o estado de cada alvo. O estado vem da máquina
// em memória, não dos incidentes gravados: um incidente aberto pode ter sobrado
// de uma execução anterior.
type Live struct {
	mu sync.RWMutex
	m  map[string]liveEntry
}

type liveEntry struct {
	state alert.State
	last  probe.Result
}

// NewLive cria o registro vazio.
func NewLive() *Live { return &Live{m: map[string]liveEntry{}} }

// Set registra a última sondagem de um alvo.
func (l *Live) Set(r probe.Result, s alert.State) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.m[r.Target] = liveEntry{state: s, last: r}
}

func (l *Live) get(name string) (liveEntry, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	e, ok := l.m[name]
	return e, ok
}

type targetView struct {
	Name     string          `json:"name"`
	Type     string          `json:"type"`
	Target   string          `json:"target"`
	Interval config.Duration `json:"interval"`
	State    alert.State     `json:"state,omitempty"` // vazio até a primeira sondagem
	Last     *probe.Result   `json:"last,omitempty"`
}

// Handler monta o painel. local diz se o servidor só atende a própria máquina;
// a sondagem avulsa fica desligada fora disso, para não virar um scanner da rede.
func Handler(cfg *config.Config, st *store.Store, live *Live, local bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", web.Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		web.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /api/targets", func(w http.ResponseWriter, r *http.Request) {
		out := make([]targetView, 0, len(cfg.Targets))
		for _, t := range cfg.Targets {
			v := targetView{Name: t.Name, Type: t.Type, Target: t.Target, Interval: t.Interval}
			if u, err := url.Parse(t.Target); err == nil && u.User != nil {
				v.Target = u.Redacted()
			}
			if e, ok := live.get(t.Name); ok {
				v.State, v.Last = e.state, &e.last
			}
			out = append(out, v)
		}
		web.JSON(w, http.StatusOK, map[string]any{"targets": out, "can_check": local})
	})

	mux.HandleFunc("GET /api/report", func(w http.ResponseWriter, r *http.Request) {
		since, ok := window(w, r)
		if !ok {
			return
		}
		samples, err := st.Samples(since)
		if err != nil {
			web.Error(w, http.StatusInternalServerError, err.Error())
			return
		}
		incidents, err := st.Incidents(since)
		if err != nil {
			web.Error(w, http.StatusInternalServerError, err.Error())
			return
		}
		if incidents == nil {
			incidents = []store.Incident{}
		}
		web.JSON(w, http.StatusOK, report.Build(since, samples, incidents))
	})

	mux.HandleFunc("GET /api/series", func(w http.ResponseWriter, r *http.Request) {
		since, ok := window(w, r)
		if !ok {
			return
		}
		now := time.Now()
		step := now.Sub(since) / buckets
		points, err := st.Series(r.URL.Query().Get("target"), since, step)
		if err != nil {
			web.Error(w, http.StatusInternalServerError, err.Error())
			return
		}
		web.JSON(w, http.StatusOK, map[string]any{
			"since": since, "until": now, "step_ms": step.Milliseconds(), "points": points,
		})
	})

	mux.HandleFunc("POST /api/check", func(w http.ResponseWriter, r *http.Request) {
		if !local {
			web.Error(w, http.StatusForbidden, "sondagem avulsa disponível só com --http em endereço local")
			return
		}
		var req struct {
			Target  string          `json:"target"`
			Timeout config.Duration `json:"timeout"`
			Expect  int             `json:"expect"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
			web.Error(w, http.StatusBadRequest, "JSON inválido: "+err.Error())
			return
		}
		if req.Timeout.Duration == 0 {
			req.Timeout.Duration = config.DefaultTimeout
		}
		if req.Expect == 0 {
			req.Expect = config.DefaultExpectStatus
		}
		if req.Timeout.Duration > config.MaxTimeout {
			web.Error(w, http.StatusUnprocessableEntity, "timeout máximo é "+config.MaxTimeout.String())
			return
		}
		t, err := config.AdHoc(req.Target, req.Timeout.Duration, req.Expect)
		if err != nil {
			web.Error(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		web.JSON(w, http.StatusOK, probe.Run(r.Context(), t))
	})

	if local {
		return web.LocalOnly(mux)
	}
	return mux
}

// window lê ?since= (duração, padrão 24h) e devolve o instante inicial.
func window(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	raw := r.URL.Query().Get("since")
	if raw == "" {
		raw = "24h"
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < time.Minute || d > maxWindow {
		web.Error(w, http.StatusUnprocessableEntity, "since deve estar entre 1m e 744h")
		return time.Time{}, false
	}
	return time.Now().Add(-d), true
}
