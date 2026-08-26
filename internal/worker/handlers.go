package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/identity"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type Notifier interface {
	Send(context.Context, string, string) error
}

type LogNotifier struct {
	Logger *slog.Logger
}

func (n LogNotifier) Send(ctx context.Context, recipient, message string) error {
	logger := n.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.InfoContext(ctx, "notification delivered", "recipient", recipient, "message", message)
	return nil
}

func RegisterDefaults(processor *Processor, store *repository.Store, notifier Notifier) {
	processor.Register("followup.reminder", HandlerFunc(func(ctx context.Context, job domain.OutboxJob) error {
		payload, err := DecodeNotification(job)
		if err != nil {
			return err
		}
		if payload.DueAt.IsZero() || payload.DueAt.After(time.Now().UTC()) {
			payload.DueAt = time.Time{}
		}
		payload.DueAt = payload.DueAt.UTC()
		payload.DueAt = payload.DueAt.Truncate(time.Second)
		return notifier.Send(ctx, payload.IncidentID, fmt.Sprintf("复查将在 %s 到期", payload.DueAt.Format(time.RFC3339)))
	}))
	processor.Register("incident.escalate", HandlerFunc(func(ctx context.Context, job domain.OutboxJob) error {
		var payload struct {
			IncidentID string `json:"incident_id"`
			Version    int64  `json:"version"`
		}
		if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
			return fmt.Errorf("decode escalation payload: %w", err)
		}
		return store.WithinTx(ctx, func(q *repository.Queries) error {
			incident, err := q.IncidentByID(ctx, payload.IncidentID)
			if err != nil {
				return err
			}
			if incident.Status == domain.StatusAccepted || incident.Status.Terminal() {
				return nil
			}
			return q.UpdateIncidentState(ctx, incident.ID, incident.Status, domain.StatusEscalated,
				incident.Version, time.Now().UTC().Format(time.RFC3339Nano))
		})
	}))
	processor.Register("risk.seasonal", HandlerFunc(func(ctx context.Context, job domain.OutboxJob) error {
		var payload struct {
			Season string `json:"season"`
		}
		if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
			return fmt.Errorf("decode seasonal risk payload: %w", err)
		}
		if payload.Season == "" {
			return fmt.Errorf("season is required")
		}
		return store.WithinTx(ctx, func(q *repository.Queries) error {
			return q.GenerateRiskSummary(ctx, identity.New("risk"), job.RegionID, payload.Season, time.Now().UTC())
		})
	}))
	processor.Register("media.process", HandlerFunc(func(ctx context.Context, job domain.OutboxJob) error {
		var payload struct {
			MediaID    string `json:"media_id"`
			IncidentID string `json:"incident_id"`
			ObjectKey  string `json:"object_key"`
			Checksum   string `json:"checksum"`
		}
		if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
			return fmt.Errorf("decode media payload: %w", err)
		}
		if payload.MediaID == "" || payload.IncidentID == "" || payload.ObjectKey == "" || payload.Checksum == "" {
			return fmt.Errorf("media processing payload is incomplete")
		}
		return nil
	}))
}
