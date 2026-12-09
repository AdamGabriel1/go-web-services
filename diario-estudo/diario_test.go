package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func dia(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func TestStreakContaDiasSeguidos(t *testing.T) {
	datas := []string{"2026-06-01", "2026-06-02", "2026-06-03", "2026-06-05"}
	if got := Streak(datas, dia("2026-06-03")); got != 3 {
		t.Fatalf("esperava 3, veio %d", got)
	}
	// hoje (06-04) ainda não estudou: a contagem parte de ontem (06-03), não zera
	if got := Streak(datas, dia("2026-06-04")); got != 3 {
		t.Fatalf("06-04 sem estudo: esperava 3 (dias até 06-03), veio %d", got)
	}
	if got := Streak([]string{"2026-06-04", "2026-06-03"}, dia("2026-06-04")); got != 2 {
		t.Fatalf("esperava 2, veio %d", got)
	}
}

func TestTotaisPorTag(t *testing.T) {
	ses := []Sessao{
		{Minutos: 30, Tags: []string{"sql", "go"}},
		{Minutos: 45, Tags: []string{"go"}},
	}
	tot := Totais(ses)
	if tot[0].Tag != "go" || tot[0].Minutos != 75 || tot[1].Tag != "sql" {
		t.Fatalf("totais erradas: %+v", tot)
	}
}

func TestValidacao(t *testing.T) {
	casos := []Sessao{
		{Data: "2026-13-01", Minutos: 10, Tema: "x"},
		{Data: "2026-06-01", Minutos: 0, Tema: "x"},
		{Data: "2026-06-01", Minutos: 10, Tema: "  "},
	}
	for _, c := range casos {
		if err := Validar(&c); err == nil {
			t.Errorf("deveria recusar %+v", c)
		}
	}
	se := Sessao{Data: "2026-06-01", Minutos: 10, Tema: "x", Tags: []string{"#Go", "a b", ""}}
	Validar(&se)
	if len(se.Tags) != 1 || se.Tags[0] != "go" {
		t.Fatalf("tags normalizadas erradas: %v", se.Tags)
	}
}

func TestApiFluxo(t *testing.T) {
	store, err := AbrirStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Fechar()
	srv := &servidor{store: store, agora: func() time.Time { return dia("2026-06-10") }}
	h := rotasDe(t, srv)

	corpo := `{"data":"2026-06-10","minutos":40,"tema":"índices","tags":["sql"]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/sessoes", strings.NewReader(corpo)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("registrar: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/resumo", nil))
	var r struct {
		Streak int `json:"streak"`
	}
	json.Unmarshal(rec.Body.Bytes(), &r)
	if r.Streak != 1 {
		t.Fatalf("streak esperado 1, veio %d", r.Streak)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/exportar", nil))
	if !strings.Contains(rec.Body.String(), "**índices** (40 min) — #sql") {
		t.Fatalf("markdown inesperado: %s", rec.Body)
	}
}

func rotasDe(t *testing.T, srv *servidor) http.Handler {
	t.Helper()
	h, err := srv.rotas()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestEditarERemover(t *testing.T) {
	store, _ := AbrirStore(":memory:")
	defer store.Fechar()
	h := rotasDe(t, &servidor{store: store, agora: func() time.Time { return dia("2026-06-10") }})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/sessoes", strings.NewReader(`{"data":"2026-06-10","minutos":10,"tema":"a"}`)))
	var criada Sessao
	json.Unmarshal(rec.Body.Bytes(), &criada)

	rec = httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/api/sessoes/"+strconv.FormatInt(criada.ID, 10), strings.NewReader(`{"data":"2026-06-10","minutos":25,"tema":"b","tags":["go"]}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"minutos":25`) {
		t.Fatalf("editar: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/sessoes/"+strconv.FormatInt(criada.ID, 10), nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remover: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("DELETE", "/api/sessoes/"+strconv.FormatInt(criada.ID, 10), nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("remover de novo deveria ser 404, veio %d", rec.Code)
	}
}

func TestEntradaInvalidaRetorna400(t *testing.T) {
	store, _ := AbrirStore(":memory:")
	defer store.Fechar()
	h := rotasDe(t, &servidor{store: store, agora: time.Now})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/sessoes", strings.NewReader(`{"data":"2026-06-10","minutos":0,"tema":"x"}`)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "minutos") {
		t.Fatalf("esperava 400 com mensagem de minutos: %d %s", rec.Code, rec.Body)
	}
}

func TestInterfaceEmbutida(t *testing.T) {
	store, _ := AbrirStore(":memory:")
	defer store.Fechar()
	h := rotasDe(t, &servidor{store: store, agora: time.Now})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Diário de estudos") {
		t.Fatalf("interface não servida: %d", rec.Code)
	}
}
