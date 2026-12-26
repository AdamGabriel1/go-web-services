package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/domain"
)

// JobHandler executa um job. Erro comum = retry com backoff; Permanent(err) = DLQ imediata.
type JobHandler interface {
	Handle(ctx context.Context, job domain.Job) error
}

type HandlerFunc func(ctx context.Context, job domain.Job) error

func (f HandlerFunc) Handle(ctx context.Context, job domain.Job) error { return f(ctx, job) }

type Registry struct {
	mu       sync.RWMutex
	handlers map[string]JobHandler
}

func NewRegistry() *Registry {
	return &Registry{handlers: make(map[string]JobHandler)}
}

func (r *Registry) Register(jobType string, h JobHandler) error {
	if jobType == "" || h == nil {
		return errors.New("tipo e handler são obrigatórios")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.handlers[jobType]; dup {
		return fmt.Errorf("handler duplicado para %q", jobType)
	}
	r.handlers[jobType] = h
	return nil
}

func (r *Registry) Get(jobType string) (JobHandler, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h, ok := r.handlers[jobType]
	return h, ok
}

func (r *Registry) Has(jobType string) bool {
	_, ok := r.Get(jobType)
	return ok
}

type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// Permanent marca um erro que não deve ser repetido.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

func IsPermanent(err error) bool {
	var pe permanentError
	return errors.As(err, &pe)
}
