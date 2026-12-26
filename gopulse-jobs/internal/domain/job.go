// Package domain contém as entidades do gopulse-jobs, sem dependência de infraestrutura.
package domain

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

type JobStatus string

const (
	StatusPending   JobStatus = "pending"
	StatusRunning   JobStatus = "running"
	StatusFailed    JobStatus = "failed" // falhou; aguarda nova tentativa
	StatusSucceeded JobStatus = "succeeded"
	StatusDead      JobStatus = "dead" // retries esgotados (DLQ)
	StatusCancelled JobStatus = "cancelled"
)

var (
	ErrNotFound     = errors.New("não encontrado")
	ErrInvalidState = errors.New("estado inválido para a operação")
)

type Job struct {
	ID             string
	Type           string
	Payload        json.RawMessage
	Status         JobStatus
	MaxRetries     int // retries após a primeira tentativa
	Attempts       int // tentativas já iniciadas
	RunAt          time.Time
	LockedUntil    time.Time
	IdempotencyKey string
	LastError      string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type Attempt struct {
	ID         int64
	JobID      string
	Number     int
	StartedAt  time.Time
	FinishedAt *time.Time
	Outcome    string // running | succeeded | failed | interrupted
	Error      string
}

type Filter struct {
	Status JobStatus
	Type   string
	Limit  int
	Offset int
}

// NewID gera um identificador aleatório de 128 bits em hexadecimal.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
