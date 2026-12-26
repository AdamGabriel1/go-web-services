// Package api expõe a API REST /api/v1, /healthz e /metrics.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/domain"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/metrics"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/web"
)

var (
	typePattern = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)
	validStatus = map[domain.JobStatus]bool{
		domain.StatusPending: true, domain.StatusRunning: true, domain.StatusFailed: true,
		domain.StatusSucceeded: true, domain.StatusDead: true, domain.StatusCancelled: true,
	}
)

type JobStore interface {
	Enqueue(ctx context.Context, j domain.Job) (domain.Job, bool, error)
	Get(ctx context.Context, id string) (domain.Job, error)
	Attempts(ctx context.Context, id string) ([]domain.Attempt, error)
	List(ctx context.Context, f domain.Filter) ([]domain.Job, error)
	Cancel(ctx context.Context, id string) (domain.Job, error)
	Requeue(ctx context.Context, id string) (domain.Job, error)
	CountByStatus(ctx context.Context) (map[string]int64, error)
	Ping(ctx context.Context) error
}

type Options struct {
	Store             JobStore
	Notify            func()
	IsKnown           func(jobType string) bool
	Metrics           *metrics.Metrics
	Logger            *slog.Logger
	DefaultMaxRetries int
}

type Server struct {
	o        Options
	draining atomic.Bool
}

func NewServer(o Options) *Server { return &Server{o: o} }

// SetDraining liga o modo shutdown: rejeita novos jobs e reprova o health check.
func (s *Server) SetDraining(v bool) { s.draining.Store(v) }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/jobs", s.createJob)
	mux.HandleFunc("GET /api/v1/jobs", s.listJobs)
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.getJob)
	mux.HandleFunc("POST /api/v1/jobs/{id}/retry", s.retryJob)
	mux.HandleFunc("DELETE /api/v1/jobs/{id}", s.cancelJob)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /metrics", s.metricsText)
	mux.Handle("GET /", web.Handler())
	return requestID(accessLog(s.o.Logger, recoverPanic(s.o.Logger, mux)))
}

type createJobRequest struct {
	Type           string          `json:"type"`
	Payload        json.RawMessage `json:"payload"`
	MaxRetries     *int            `json:"maxRetries"`
	RunAt          *time.Time      `json:"runAt"`
	IdempotencyKey string          `json:"idempotencyKey"`
}

type jobResponse struct {
	ID             string           `json:"id"`
	Type           string           `json:"type"`
	Payload        json.RawMessage  `json:"payload"`
	Status         domain.JobStatus `json:"status"`
	MaxRetries     int              `json:"maxRetries"`
	Attempts       int              `json:"attempts"`
	RunAt          time.Time        `json:"runAt"`
	IdempotencyKey string           `json:"idempotencyKey,omitempty"`
	LastError      string           `json:"lastError,omitempty"`
	CreatedAt      time.Time        `json:"createdAt"`
	UpdatedAt      time.Time        `json:"updatedAt"`
}

type attemptResponse struct {
	Number     int        `json:"number"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Outcome    string     `json:"outcome"`
	Error      string     `json:"error,omitempty"`
}

type jobDetail struct {
	jobResponse
	History []attemptResponse `json:"history"`
}

func (s *Server) createJob(w http.ResponseWriter, r *http.Request) {
	if s.draining.Load() {
		writeError(w, http.StatusServiceUnavailable, "servidor em shutdown; não aceita novos jobs")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req createJobRequest
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido: "+err.Error())
		return
	}
	if !typePattern.MatchString(req.Type) {
		writeError(w, http.StatusUnprocessableEntity, "type deve casar com [a-z0-9_.-]{1,64}")
		return
	}
	if s.o.IsKnown != nil && !s.o.IsKnown(req.Type) {
		writeError(w, http.StatusUnprocessableEntity, "tipo sem handler registrado: "+req.Type)
		return
	}
	payload := req.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	if !json.Valid(payload) {
		writeError(w, http.StatusUnprocessableEntity, "payload deve ser JSON válido")
		return
	}
	maxRetries := s.o.DefaultMaxRetries
	if req.MaxRetries != nil {
		maxRetries = *req.MaxRetries
	}
	if maxRetries < 0 || maxRetries > 20 {
		writeError(w, http.StatusUnprocessableEntity, "maxRetries deve estar entre 0 e 20")
		return
	}
	if len(req.IdempotencyKey) > 128 {
		writeError(w, http.StatusUnprocessableEntity, "idempotencyKey excede 128 caracteres")
		return
	}

	now := time.Now().UTC()
	runAt := now
	if req.RunAt != nil {
		runAt = req.RunAt.UTC()
	}
	job := domain.Job{
		ID: domain.NewID(), Type: req.Type, Payload: payload, Status: domain.StatusPending,
		MaxRetries: maxRetries, RunAt: runAt, IdempotencyKey: req.IdempotencyKey,
		CreatedAt: now, UpdatedAt: now,
	}
	saved, created, err := s.o.Store.Enqueue(r.Context(), job)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	if !created {
		writeJSON(w, http.StatusOK, toResponse(saved))
		return
	}
	s.o.Metrics.Enqueued.Add(1)
	s.o.Notify()
	w.Header().Set("Location", "/api/v1/jobs/"+saved.ID)
	writeJSON(w, http.StatusCreated, toResponse(saved))
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := s.o.Store.Get(r.Context(), id)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	atts, err := s.o.Store.Attempts(r.Context(), id)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	hist := make([]attemptResponse, 0, len(atts))
	for _, a := range atts {
		hist = append(hist, attemptResponse{
			Number: a.Number, StartedAt: a.StartedAt, FinishedAt: a.FinishedAt,
			Outcome: a.Outcome, Error: a.Error,
		})
	}
	writeJSON(w, http.StatusOK, jobDetail{jobResponse: toResponse(job), History: hist})
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := domain.Filter{Status: domain.JobStatus(q.Get("status")), Type: q.Get("type")}
	if f.Status != "" && !validStatus[f.Status] {
		writeError(w, http.StatusUnprocessableEntity, "status inválido")
		return
	}
	limit, err := intParam(q, "limit", 20)
	if err != nil || limit < 1 || limit > 100 {
		writeError(w, http.StatusUnprocessableEntity, "limit deve estar entre 1 e 100")
		return
	}
	offset, err := intParam(q, "offset", 0)
	if err != nil || offset < 0 {
		writeError(w, http.StatusUnprocessableEntity, "offset inválido")
		return
	}
	f.Limit, f.Offset = limit, offset

	jobs, err := s.o.Store.List(r.Context(), f)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	items := make([]jobResponse, 0, len(jobs))
	for _, j := range jobs {
		items = append(items, toResponse(j))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "limit": limit, "offset": offset})
}

func (s *Server) retryJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.o.Store.Requeue(r.Context(), r.PathValue("id"))
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	s.o.Notify()
	writeJSON(w, http.StatusOK, toResponse(job))
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.o.Store.Cancel(r.Context(), r.PathValue("id"))
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toResponse(job))
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	if s.draining.Load() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
		return
	}
	if err := s.o.Store.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unhealthy"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) metricsText(w http.ResponseWriter, r *http.Request) {
	counts, err := s.o.Store.CountByStatus(r.Context())
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	s.o.Metrics.WritePrometheus(w, counts)
}

func (s *Server) storeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "job não encontrado")
	case errors.Is(err, domain.ErrInvalidState):
		writeError(w, http.StatusConflict, err.Error())
	default:
		s.o.Logger.Error("erro de store", "request_id", RequestIDFrom(r.Context()), "err", err)
		writeError(w, http.StatusInternalServerError, "erro interno")
	}
}

func toResponse(j domain.Job) jobResponse {
	return jobResponse{
		ID: j.ID, Type: j.Type, Payload: j.Payload, Status: j.Status,
		MaxRetries: j.MaxRetries, Attempts: j.Attempts, RunAt: j.RunAt,
		IdempotencyKey: j.IdempotencyKey, LastError: j.LastError,
		CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt,
	}
}

func intParam(q url.Values, key string, def int) (int, error) {
	raw := q.Get(key)
	if raw == "" {
		return def, nil
	}
	return strconv.Atoi(raw)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
