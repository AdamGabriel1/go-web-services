// diario-estudo: registra sessões de estudo, mostra sequência de dias (streak),
// totais por tag e exporta em Markdown. API em net/http e página embutida.
//
//	diario-estudo -addr 127.0.0.1:8000 -db diario.db
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

const versao = "1.0.0"

type servidor struct {
	store *Store
	agora func() time.Time
}

func (s *servidor) rotas() (http.Handler, error) {
	web, err := subWeb()
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/sessoes", s.listar)
	mux.HandleFunc("POST /api/sessoes", s.registrar)
	mux.HandleFunc("PUT /api/sessoes/{id}", s.atualizar)
	mux.HandleFunc("DELETE /api/sessoes/{id}", s.remover)
	mux.HandleFunc("GET /api/resumo", s.resumo)
	mux.HandleFunc("GET /api/exportar", s.exportar)
	mux.Handle("GET /", http.FileServer(http.FS(web)))
	return mux, nil
}

func json2(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func erro(w http.ResponseWriter, status int, err error) {
	json2(w, status, map[string]string{"erro": err.Error()})
}

// intervalo lê ?de= e ?ate= com padrão de 30 dias até hoje.
func (s *servidor) intervalo(r *http.Request) (string, string) {
	ate := r.URL.Query().Get("ate")
	if ate == "" {
		ate = s.agora().Format("2006-01-02")
	}
	de := r.URL.Query().Get("de")
	if de == "" {
		t, _ := time.Parse("2006-01-02", ate)
		de = t.AddDate(0, 0, -30).Format("2006-01-02")
	}
	return de, ate
}

func (s *servidor) listar(w http.ResponseWriter, r *http.Request) {
	de, ate := s.intervalo(r)
	sessoes, err := s.store.Entre(de, ate)
	if err != nil {
		erro(w, http.StatusInternalServerError, err)
		return
	}
	json2(w, http.StatusOK, sessoes)
}

func (s *servidor) registrar(w http.ResponseWriter, r *http.Request) {
	var se Sessao
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&se); err != nil {
		erro(w, http.StatusBadRequest, err)
		return
	}
	creado, err := s.store.Registrar(se)
	if err != nil {
		erro(w, http.StatusBadRequest, err)
		return
	}
	json2(w, http.StatusCreated, creado)
}

func idDaRota(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

func (s *servidor) atualizar(w http.ResponseWriter, r *http.Request) {
	id, err := idDaRota(r)
	if err != nil {
		erro(w, http.StatusBadRequest, errors.New("id inválido"))
		return
	}
	var se Sessao
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&se); err != nil {
		erro(w, http.StatusBadRequest, err)
		return
	}
	atualizada, err := s.store.Atualizar(id, se)
	switch {
	case errors.Is(err, ErrNaoEncontrada):
		erro(w, http.StatusNotFound, err)
	case err != nil && isValidation(err):
		erro(w, http.StatusBadRequest, err)
	case err != nil:
		erro(w, http.StatusInternalServerError, err)
	default:
		json2(w, http.StatusOK, atualizada)
	}
}

func (s *servidor) remover(w http.ResponseWriter, r *http.Request) {
	id, err := idDaRota(r)
	if err != nil {
		erro(w, http.StatusBadRequest, errors.New("id inválido"))
		return
	}
	switch err := s.store.Remover(id); {
	case errors.Is(err, ErrNaoEncontrada):
		erro(w, http.StatusNotFound, err)
	case err != nil:
		erro(w, http.StatusInternalServerError, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// isValidation diferencia erro de regra de negócio de erro de banco.
func isValidation(err error) bool {
	return errors.Is(err, errValidacao)
}

func (s *servidor) resumo(w http.ResponseWriter, r *http.Request) {
	todas, err := s.store.Entre("0001-01-01", "9999-12-31")
	if err != nil {
		erro(w, http.StatusInternalServerError, err)
		return
	}
	datas := make([]string, 0, len(todas))
	for _, se := range todas {
		datas = append(datas, se.Data)
	}
	de, ate := s.intervalo(r)
	recentes, _ := s.store.Entre(de, ate)
	json2(w, http.StatusOK, map[string]any{
		"streak":  Streak(datas, s.agora()),
		"totais":  Totais(recentes),
		"periodo": map[string]string{"de": de, "ate": ate},
	})
}

func (s *servidor) exportar(w http.ResponseWriter, r *http.Request) {
	de, ate := s.intervalo(r)
	sessoes, err := s.store.Entre(de, ate)
	if err != nil {
		erro(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="diario-%s-a-%s.md"`, de, ate))
	_, _ = w.Write([]byte("# Diário de estudos\n" + Markdown(sessoes)))
}

func main() {
	if err := executar(); err != nil {
		log.Fatal(err)
	}
}

func executar() error {
	addr := flag.String("addr", "127.0.0.1:8000", "endereço de escuta")
	banco := flag.String("db", "diario.db", "arquivo SQLite")
	mostrarVersao := flag.Bool("versao", false, "mostra a versão e sai")
	flag.Parse()
	if *mostrarVersao {
		fmt.Fprintln(os.Stdout, "diario-estudo", versao)
		return nil
	}

	store, err := AbrirStore(*banco)
	if err != nil {
		return err
	}
	defer store.Fechar()
	rotas, err := (&servidor{store: store, agora: time.Now}).rotas()
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: *addr, Handler: rotas, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	erroServ := make(chan error, 1)
	go func() { erroServ <- srv.ListenAndServe() }()
	log.Printf("diário em http://%s (banco %s)", *addr, *banco)

	sinal := make(chan os.Signal, 1)
	signal.Notify(sinal, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-erroServ:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-sinal:
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	}
}
