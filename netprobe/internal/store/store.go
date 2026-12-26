// Package store persiste sondagens e incidentes em SQLite (modernc.org/sqlite, sem CGO).
package store

import (
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
)

//go:embed schema.sql
var schema string

// Store encapsula o banco de histórico.
type Store struct {
	db *sql.DB
}

// Sample é o mínimo de uma sondagem que o relatório precisa.
type Sample struct {
	Target  string
	OK      bool
	TotalMs float64
}

// Incident é um incidente registrado. ResolvedAt é nil enquanto está aberto.
type Incident struct {
	Target     string     `json:"target"`
	Kind       string     `json:"kind"`
	Reason     string     `json:"reason,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// Open abre (ou cria) o banco e aplica o esquema.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("abrindo sqlite: %w", err)
	}
	// SQLite aceita um escritor por vez: uma conexão serializa as gravações.
	db.SetMaxOpenConns(1)
	for _, stmt := range []string{"PRAGMA journal_mode=WAL", "PRAGMA busy_timeout=5000", schema} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("preparando banco: %w", err)
		}
	}
	return &Store{db: db}, nil
}

// Close fecha o banco.
func (s *Store) Close() error { return s.db.Close() }

// SaveResult grava uma sondagem.
// shortcut: sem retenção de histórico (sem purge por idade), revisar quando o arquivo passar de ~1 GB.
func (s *Store) SaveResult(r probe.Result) error {
	ok := 0
	if r.OK {
		ok = 1
	}
	_, err := s.db.Exec(`INSERT INTO probe_results
		(target_name, probe_type, checked_at, success, status_code, dns_ms, connect_ms,
		 tls_ms, ttfb_ms, total_ms, cert_days_left, error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Target, r.Type, r.CheckedAt.UnixMilli(), ok,
		sql.NullInt64{Int64: int64(r.StatusCode), Valid: r.StatusCode != 0},
		r.DNSMs, r.ConnectMs, r.TLSMs, r.TTFBMs, r.TotalMs,
		r.CertDaysLeft,
		sql.NullString{String: r.Err, Valid: r.Err != ""},
	)
	if err != nil {
		return fmt.Errorf("gravando sondagem: %w", err)
	}
	return nil
}

// OpenIncident registra um incidente aberto.
func (s *Store) OpenIncident(target, kind string, at time.Time, reason string) error {
	_, err := s.db.Exec(`INSERT INTO incidents (target_name, kind, started_at, reason) VALUES (?, ?, ?, ?)`,
		target, kind, at.UnixMilli(), reason)
	if err != nil {
		return fmt.Errorf("abrindo incidente: %w", err)
	}
	return nil
}

// CloseOpenIncidents fecha todos os incidentes abertos. Chamado na partida: a máquina de
// estados começa em UP, então um incidente deixado aberto por uma execução anterior
// nunca receberia o RESOLVED.
func (s *Store) CloseOpenIncidents(at time.Time) error {
	_, err := s.db.Exec(`UPDATE incidents SET resolved_at = ? WHERE resolved_at IS NULL`, at.UnixMilli())
	if err != nil {
		return fmt.Errorf("fechando incidentes pendentes: %w", err)
	}
	return nil
}

// CloseIncident fecha o incidente aberto de um alvo e tipo.
func (s *Store) CloseIncident(target, kind string, at time.Time) error {
	_, err := s.db.Exec(`UPDATE incidents SET resolved_at = ?
		WHERE target_name = ? AND kind = ? AND resolved_at IS NULL`,
		at.UnixMilli(), target, kind)
	if err != nil {
		return fmt.Errorf("fechando incidente: %w", err)
	}
	return nil
}

// Samples devolve as sondagens desde um instante, para o relatório.
func (s *Store) Samples(since time.Time) ([]Sample, error) {
	rows, err := s.db.Query(`SELECT target_name, success, total_ms FROM probe_results WHERE checked_at >= ?`,
		since.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("consultando sondagens: %w", err)
	}
	defer rows.Close()

	var out []Sample
	for rows.Next() {
		var sm Sample
		var ok int
		if err := rows.Scan(&sm.Target, &ok, &sm.TotalMs); err != nil {
			return nil, fmt.Errorf("lendo sondagem: %w", err)
		}
		sm.OK = ok == 1
		out = append(out, sm)
	}
	return out, rows.Err()
}

// Bucket agrega as sondagens de um intervalo. AvgMs é nil quando nenhuma teve sucesso.
type Bucket struct {
	At     time.Time `json:"at"`
	Checks int       `json:"checks"`
	Up     int       `json:"up"`
	AvgMs  *float64  `json:"avg_ms"`
}

// Series agrupa as sondagens de um alvo em intervalos de tamanho step, a partir de since.
func (s *Store) Series(target string, since time.Time, step time.Duration) ([]Bucket, error) {
	from, size := since.UnixMilli(), step.Milliseconds()
	if size < 1 {
		size = 1
	}
	rows, err := s.db.Query(`SELECT (checked_at - ?) / ? AS b, COUNT(*), SUM(success),
		AVG(CASE WHEN success = 1 THEN total_ms END)
		FROM probe_results WHERE target_name = ? AND checked_at >= ? GROUP BY b ORDER BY b`,
		from, size, target, from)
	if err != nil {
		return nil, fmt.Errorf("consultando série: %w", err)
	}
	defer rows.Close()

	out := []Bucket{}
	for rows.Next() {
		var i int64
		var b Bucket
		if err := rows.Scan(&i, &b.Checks, &b.Up, &b.AvgMs); err != nil {
			return nil, fmt.Errorf("lendo série: %w", err)
		}
		b.At = time.UnixMilli(from + i*size)
		out = append(out, b)
	}
	return out, rows.Err()
}

// Incidents devolve os incidentes iniciados desde um instante, do mais recente ao mais antigo.
func (s *Store) Incidents(since time.Time) ([]Incident, error) {
	rows, err := s.db.Query(`SELECT target_name, kind, reason, started_at, resolved_at
		FROM incidents WHERE started_at >= ? ORDER BY started_at DESC`, since.UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("consultando incidentes: %w", err)
	}
	defer rows.Close()

	var out []Incident
	for rows.Next() {
		var in Incident
		var reason sql.NullString
		var started int64
		var resolved sql.NullInt64
		if err := rows.Scan(&in.Target, &in.Kind, &reason, &started, &resolved); err != nil {
			return nil, fmt.Errorf("lendo incidente: %w", err)
		}
		in.Reason = reason.String
		in.StartedAt = time.UnixMilli(started)
		if resolved.Valid {
			t := time.UnixMilli(resolved.Int64)
			in.ResolvedAt = &t
		}
		out = append(out, in)
	}
	return out, rows.Err()
}
