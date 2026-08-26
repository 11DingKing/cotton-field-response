package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type Handler interface {
	Handle(context.Context, domain.OutboxJob) error
}

type HandlerFunc func(context.Context, domain.OutboxJob) error

func (f HandlerFunc) Handle(ctx context.Context, job domain.OutboxJob) error { return f(ctx, job) }

type Processor struct {
	store       *repository.Store
	logger      *slog.Logger
	interval    time.Duration
	lease       time.Duration
	baseBackoff time.Duration
	handlersMu  sync.RWMutex
	handlers    map[string]Handler
}

func New(store *repository.Store, logger *slog.Logger, interval time.Duration) *Processor {
	if logger == nil {
		logger = slog.Default()
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	return &Processor{store: store, logger: logger, interval: interval, lease: 30 * time.Second,
		baseBackoff: time.Second, handlers: make(map[string]Handler)}
}

func (p *Processor) Register(kind string, handler Handler) {
	p.handlersMu.Lock()
	defer p.handlersMu.Unlock()
	p.handlers[kind] = handler
}

func (p *Processor) Run(ctx context.Context) error {
	if _, err := p.recover(ctx); err != nil {
		return err
	}
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	for {
		processed, err := p.ProcessOne(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			p.logger.ErrorContext(ctx, "worker iteration failed", "error", err)
		}
		if processed {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (p *Processor) ProcessOne(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	now := time.Now().UTC()
	var job domain.OutboxJob
	err := p.store.WithinTx(ctx, func(q *repository.Queries) error {
		var err error
		job, err = q.LeaseJob(ctx, now, p.lease)
		return err
	})
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	handler := p.handler(job.Kind)
	if handler == nil {
		err = fmt.Errorf("no worker handler for %s", job.Kind)
	} else {
		handlerCtx := ctx
		if job.Kind == "followup.reminder" {
			handlerCtx = context.WithoutCancel(ctx)
		}
		err = handler.Handle(handlerCtx, job)
	}
	if err == nil {
		completeCtx := ctx
		if job.Kind == "followup.reminder" {
			completeCtx = context.WithoutCancel(ctx)
		}
		completeErr := p.store.WithinTx(completeCtx, func(q *repository.Queries) error {
			return q.CompleteJob(completeCtx, job.ID, time.Now().UTC())
		})
		return true, completeErr
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true, p.fail(context.WithoutCancel(ctx), job, err)
	}
	return true, p.fail(ctx, job, err)
}

func (p *Processor) fail(ctx context.Context, job domain.OutboxJob, cause error) error {
	delay := p.baseBackoff
	for attempt := 1; attempt < job.Attempts && attempt < 8; attempt++ {
		delay *= 2
	}
	if delay > time.Hour {
		delay = time.Hour
	}
	retryAt := time.Now().UTC().Add(delay)
	return p.store.WithinTx(ctx, func(q *repository.Queries) error {
		return q.FailJob(ctx, job, cause.Error(), retryAt)
	})
}

func (p *Processor) recover(ctx context.Context) (int64, error) {
	var count int64
	err := p.store.WithinTx(ctx, func(q *repository.Queries) error {
		var err error
		count, err = q.RecoverExpiredLeases(ctx, time.Now().UTC())
		return err
	})
	return count, err
}

func (p *Processor) handler(kind string) Handler {
	p.handlersMu.RLock()
	defer p.handlersMu.RUnlock()
	return p.handlers[kind]
}

type NotificationPayload struct {
	IncidentID string    `json:"incident_id"`
	DueAt      time.Time `json:"due_at"`
}

func DecodeNotification(job domain.OutboxJob) (NotificationPayload, error) {
	var payload NotificationPayload
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		return NotificationPayload{}, fmt.Errorf("decode notification payload: %w", err)
	}
	if payload.IncidentID == "" {
		return NotificationPayload{}, fmt.Errorf("notification incident id is empty")
	}
	return payload, nil
}
