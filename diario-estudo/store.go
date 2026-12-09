package main

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Sessao é um bloco de estudo registrado.
type Sessao struct {
	ID      int64    `json:"id"`
	Data    string   `json:"data"` // AAAA-MM-DD
	Minutos int      `json:"minutos"`
	Tema    string   `json:"tema"`
	Tags    []string `json:"tags"`
	Nota    string   `json:"nota"`
}

// Store encapsula o SQLite.
type Store struct{ db *sql.DB }

func AbrirStore(caminho string) (*Store, error) {
	db, err := sql.Open("sqlite", caminho)
	if err != nil {
		return nil, err
	}
	// Uma conexão: evita bancos ":memory:" separados por conexão e escritas concorrentes.
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sessoes (
		id INTEGER PRIMARY KEY,
		data TEXT NOT NULL,
		minutos INTEGER NOT NULL CHECK (minutos > 0),
		tema TEXT NOT NULL,
		tags TEXT NOT NULL DEFAULT '',
		nota TEXT NOT NULL DEFAULT '')`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Fechar() error { return s.db.Close() }

// Validar confere os campos antes de gravar.
func Validar(se *Sessao) error {
	if _, err := time.Parse("2006-01-02", se.Data); err != nil {
		return erroCampo{"data deve estar no formato AAAA-MM-DD"}
	}
	if se.Minutos <= 0 || se.Minutos > 24*60 {
		return erroCampo{"minutos deve estar entre 1 e 1440"}
	}
	se.Tema = strings.TrimSpace(se.Tema)
	if se.Tema == "" {
		return erroCampo{"tema é obrigatório"}
	}
	var tags []string
	for _, t := range se.Tags {
		t = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(t, "#")))
		if t != "" && !strings.ContainsAny(t, ", ") {
			tags = append(tags, t)
		}
	}
	se.Tags = tags
	return nil
}

func (s *Store) Registrar(se Sessao) (Sessao, error) {
	if err := Validar(&se); err != nil {
		return se, err
	}
	res, err := s.db.Exec(`INSERT INTO sessoes (data, minutos, tema, tags, nota) VALUES (?, ?, ?, ?, ?)`,
		se.Data, se.Minutos, se.Tema, strings.Join(se.Tags, ","), se.Nota)
	if err != nil {
		return se, err
	}
	se.ID, _ = res.LastInsertId()
	return se, nil
}

// Entre lista sessões de um intervalo de datas (inclusive), da mais recente para a mais antiga.
func (s *Store) Entre(de, ate string) ([]Sessao, error) {
	rows, err := s.db.Query(`SELECT id, data, minutos, tema, tags, nota FROM sessoes
		WHERE data BETWEEN ? AND ? ORDER BY data DESC, id DESC`, de, ate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Sessao{}
	for rows.Next() {
		var se Sessao
		var tags string
		if err := rows.Scan(&se.ID, &se.Data, &se.Minutos, &se.Tema, &tags, &se.Nota); err != nil {
			return nil, err
		}
		if tags != "" {
			se.Tags = strings.Split(tags, ",")
		}
		out = append(out, se)
	}
	return out, rows.Err()
}

// Streak conta dias seguidos com estudo até `hoje`. Se hoje ainda não estudou, conta a partir de ontem.
func Streak(datas []string, hoje time.Time) int {
	marcados := map[string]bool{}
	for _, d := range datas {
		marcados[d] = true
	}
	dia := hoje
	if !marcados[dia.Format("2006-01-02")] {
		dia = dia.AddDate(0, 0, -1)
	}
	n := 0
	for marcados[dia.Format("2006-01-02")] {
		n++
		dia = dia.AddDate(0, 0, -1)
	}
	return n
}

// Totais soma minutos por tag, ordenado do mais para o menos estudado.
type Total struct {
	Tag     string `json:"tag"`
	Minutos int    `json:"minutos"`
}

func Totais(sessoes []Sessao) []Total {
	soma := map[string]int{}
	for _, se := range sessoes {
		for _, t := range se.Tags {
			soma[t] += se.Minutos
		}
	}
	var out []Total
	for t, m := range soma {
		out = append(out, Total{t, m})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Minutos != out[j].Minutos {
			return out[i].Minutos > out[j].Minutos
		}
		return out[i].Tag < out[j].Tag
	})
	return out
}

// Markdown exporta as sessões como lista agrupada por dia.
func Markdown(sessoes []Sessao) string {
	var b strings.Builder
	dia := ""
	for i := len(sessoes) - 1; i >= 0; i-- { // cronológico
		se := sessoes[i]
		if se.Data != dia {
			dia = se.Data
			fmt.Fprintf(&b, "\n## %s\n\n", dia)
		}
		fmt.Fprintf(&b, "- **%s** (%d min)", se.Tema, se.Minutos)
		if len(se.Tags) > 0 {
			fmt.Fprintf(&b, " — #%s", strings.Join(se.Tags, " #"))
		}
		if se.Nota != "" {
			fmt.Fprintf(&b, "\n  - %s", se.Nota)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Atualizar troca os campos de uma sessão existente.
func (s *Store) Atualizar(id int64, se Sessao) (Sessao, error) {
	if err := Validar(&se); err != nil {
		return se, err
	}
	res, err := s.db.Exec(`UPDATE sessoes SET data = ?, minutos = ?, tema = ?, tags = ?, nota = ? WHERE id = ?`,
		se.Data, se.Minutos, se.Tema, strings.Join(se.Tags, ","), se.Nota, id)
	if err != nil {
		return se, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return se, ErrNaoEncontrada
	}
	se.ID = id
	return se, nil
}

// Remover apaga uma sessão pelo id.
func (s *Store) Remover(id int64) error {
	res, err := s.db.Exec(`DELETE FROM sessoes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNaoEncontrada
	}
	return nil
}

// errValidacao marca erros de regra de entrada (HTTP 400).
var errValidacao = errors.New("dados inválidos")

// erroCampo é uma mensagem clara para o usuário que também responde a errValidacao.
type erroCampo struct{ msg string }

func (e erroCampo) Error() string        { return e.msg }
func (e erroCampo) Is(target error) bool { return target == errValidacao }

// ErrNaoEncontrada indica que a sessão não existe.
var ErrNaoEncontrada = errors.New("sessão não encontrada")
