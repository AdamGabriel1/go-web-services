// Package store implementa a persistência em SQLite (modernc.org/sqlite, WAL).
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/domain"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

const jobColumns = `id, type, payload, status, max_retries, attempts, run_at, locked_until,
	COALESCE(idempotency_key, ''), last_error, created_at, updated_at`

type Store struct{ db *sql.DB }

// Open abre (ou cria) o banco em modo WAL e aplica o esquema.
func Open(path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"+
		"&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Uma conexão serializa escritas e evita SQLITE_BUSY entre goroutines.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("aplicar esquema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error                   { return s.db.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type scanner interface{ Scan(dest ...any) error }

func (s *Store) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Enqueue grava um job. Com idempotencyKey repetida, devolve o existente e created=false.
func (s *Store) Enqueue(ctx context.Context, j domain.Job) (domain.Job, bool, error) {
	var out domain.Job
	created := false
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		if j.IdempotencyKey != "" {
			existing, err := getJob(ctx, tx, "idempotency_key = ?", j.IdempotencyKey)
			if err == nil {
				out = existing
				return nil
			}
			if !errors.Is(err, domain.ErrNotFound) {
				return err
			}
		}
		var key any
		if j.IdempotencyKey != "" {
			key = j.IdempotencyKey
		}
		payload := string(j.Payload)
		if payload == "" {
			payload = "{}"
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO jobs (id, type, payload, status, max_retries, attempts, run_at,
			                  locked_until, idempotency_key, last_error, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 0, ?, 0, ?, '', ?, ?)`,
			j.ID, j.Type, payload, string(domain.StatusPending), j.MaxRetries,
			millis(j.RunAt), key, millis(j.CreatedAt), millis(j.UpdatedAt))
		if err != nil {
			return err
		}
		out, err = getJob(ctx, tx, "id = ?", j.ID)
		created = err == nil
		return err
	})
	return out, created, err
}

// Claim reivindica atomicamente o próximo job elegível e registra a tentativa.
// Elegível: pending/failed com run_at vencido, ou running com lease expirado (worker morto).
func (s *Store) Claim(ctx context.Context, now time.Time, lease time.Duration) (domain.Job, int64, bool, error) {
	var (
		job       domain.Job
		attemptID int64
		found     bool
	)
	nowMs := millis(now)
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
			UPDATE jobs
			   SET status = 'running', attempts = attempts + 1, locked_until = ?, updated_at = ?
			 WHERE id = (
			       SELECT id FROM jobs
			        WHERE (status IN ('pending', 'failed') AND run_at <= ?)
			           OR (status = 'running' AND locked_until <= ?)
			        ORDER BY run_at
			        LIMIT 1)
			RETURNING `+jobColumns,
			millis(now.Add(lease)), nowMs, nowMs, nowMs)

		j, err := scanJob(row)
		if errors.Is(err, domain.ErrNotFound) {
			return nil // nada elegível
		}
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO job_attempts (job_id, attempt, started_at, outcome) VALUES (?, ?, ?, 'running')`,
			j.ID, j.Attempts, nowMs)
		if err != nil {
			return err
		}
		attemptID, err = res.LastInsertId()
		job, found = j, true
		return err
	})
	return job, attemptID, found, err
}

// Heartbeat estende o lease de um job em execução.
func (s *Store) Heartbeat(ctx context.Context, jobID string, until time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE jobs SET locked_until = ? WHERE id = ? AND status = 'running'`, millis(until), jobID)
	return err
}

func (s *Store) MarkSucceeded(ctx context.Context, jobID string, attemptID int64, at time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE jobs SET status = 'succeeded', locked_until = 0, last_error = '', updated_at = ?
			 WHERE id = ? AND status = 'running'`, millis(at), jobID)
		if err := expectRunning(res, err, jobID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE job_attempts SET finished_at = ?, outcome = 'succeeded' WHERE id = ?`,
			millis(at), attemptID)
		return err
	})
}

// RecordFailure marca a tentativa como falha. dead=true envia o job para a DLQ;
// caso contrário, agenda nextRun.
func (s *Store) RecordFailure(ctx context.Context, jobID string, attemptID int64, errMsg string,
	at time.Time, dead bool, nextRun time.Time) error {
	status := domain.StatusFailed
	if dead {
		status = domain.StatusDead
	}
	return s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE jobs SET status = ?, locked_until = 0, last_error = ?, run_at = ?, updated_at = ?
			 WHERE id = ? AND status = 'running'`,
			string(status), errMsg, millis(nextRun), millis(at), jobID)
		if err := expectRunning(res, err, jobID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE job_attempts SET finished_at = ?, outcome = 'failed', error = ? WHERE id = ?`,
			millis(at), errMsg, attemptID)
		return err
	})
}

// Release devolve um job interrompido pelo shutdown a pending sem consumir tentativa.
func (s *Store) Release(ctx context.Context, jobID string, attemptID int64, at time.Time) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE jobs
			   SET status = 'pending', locked_until = 0, attempts = MAX(attempts - 1, 0),
			       run_at = ?, updated_at = ?
			 WHERE id = ? AND status = 'running'`, millis(at), millis(at), jobID)
		if err := expectRunning(res, err, jobID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE job_attempts SET finished_at = ?, outcome = 'interrupted' WHERE id = ?`,
			millis(at), attemptID)
		return err
	})
}

func (s *Store) Get(ctx context.Context, id string) (domain.Job, error) {
	return getJob(ctx, s.db, "id = ?", id)
}

func (s *Store) Attempts(ctx context.Context, jobID string) ([]domain.Attempt, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, job_id, attempt, started_at, finished_at, outcome, error
		  FROM job_attempts WHERE job_id = ? ORDER BY attempt ASC`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Attempt
	for rows.Next() {
		var (
			a        domain.Attempt
			started  int64
			finished sql.NullInt64
		)
		if err := rows.Scan(&a.ID, &a.JobID, &a.Number, &started, &finished, &a.Outcome, &a.Error); err != nil {
			return nil, err
		}
		a.StartedAt = fromMillis(started)
		if finished.Valid {
			t := fromMillis(finished.Int64)
			a.FinishedAt = &t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) List(ctx context.Context, f domain.Filter) ([]domain.Job, error) {
	var (
		where []string
		args  []any
	)
	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, string(f.Status))
	}
	if f.Type != "" {
		where = append(where, "type = ?")
		args = append(args, f.Type)
	}
	q := "SELECT " + jobColumns + " FROM jobs"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?"
	args = append(args, f.Limit, f.Offset)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) CountByStatus(ctx context.Context) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM jobs GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var (
			status string
			n      int64
		)
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

// Cancel cancela um job pending ou failed.
func (s *Store) Cancel(ctx context.Context, id string) (domain.Job, error) {
	var out domain.Job
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		j, err := getJob(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		if j.Status != domain.StatusPending && j.Status != domain.StatusFailed {
			return fmt.Errorf("cancelar job em %s: %w", j.Status, domain.ErrInvalidState)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE jobs SET status = 'cancelled', updated_at = ? WHERE id = ?`,
			millis(time.Now()), id); err != nil {
			return err
		}
		out, err = getJob(ctx, tx, "id = ?", id)
		return err
	})
	return out, err
}

// Requeue devolve um job da DLQ para pending, com um novo ciclo de retries.
func (s *Store) Requeue(ctx context.Context, id string) (domain.Job, error) {
	var out domain.Job
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		j, err := getJob(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		if j.Status != domain.StatusDead {
			return fmt.Errorf("apenas jobs dead podem ser reenfileirados (status %s): %w",
				j.Status, domain.ErrInvalidState)
		}
		now := millis(time.Now())
		if _, err := tx.ExecContext(ctx, `
			UPDATE jobs SET status = 'pending', attempts = 0, last_error = '', run_at = ?, updated_at = ?
			 WHERE id = ?`, now, now, id); err != nil {
			return err
		}
		out, err = getJob(ctx, tx, "id = ?", id)
		return err
	})
	return out, err
}

func getJob(ctx context.Context, q querier, where string, args ...any) (domain.Job, error) {
	return scanJob(q.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM jobs WHERE "+where, args...))
}

func scanJob(r scanner) (domain.Job, error) {
	var (
		j                    domain.Job
		payload, status      string
		runAt, lockedUntil   int64
		createdAt, updatedAt int64
	)
	err := r.Scan(&j.ID, &j.Type, &payload, &status, &j.MaxRetries, &j.Attempts,
		&runAt, &lockedUntil, &j.IdempotencyKey, &j.LastError, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Job{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Job{}, err
	}
	j.Payload = json.RawMessage(payload)
	j.Status = domain.JobStatus(status)
	j.RunAt = fromMillis(runAt)
	j.LockedUntil = fromMillis(lockedUntil)
	j.CreatedAt = fromMillis(createdAt)
	j.UpdatedAt = fromMillis(updatedAt)
	return j, nil
}

func expectRunning(res sql.Result, err error, jobID string) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("job %s não está em execução (lease perdido?): %w", jobID, domain.ErrInvalidState)
	}
	return nil
}

func millis(t time.Time) int64 { return t.UnixMilli() }

func fromMillis(ms int64) time.Time { return time.UnixMilli(ms).UTC() }
