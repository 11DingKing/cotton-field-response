package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/audit"
	"github.com/11DingKing/cotton-field-response/internal/auth"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/identity"
	"github.com/11DingKing/cotton-field-response/internal/repository"
	"github.com/11DingKing/cotton-field-response/internal/requestmeta"
)

type SubmitIncidentInput struct {
	FieldID        string
	CropBatchID    string
	Symptom        string
	Severity       int
	Media          []domain.Media
	IdempotencyKey string
	RequestHash    string
}

type SubmitIncidentResult struct {
	Incident domain.Incident `json:"incident"`
	Replay   bool            `json:"replay"`
}

func (s *Service) SubmitIncident(ctx context.Context, actor domain.User, input SubmitIncidentInput) (SubmitIncidentResult, error) {
	if err := domain.Require(actor, domain.ActionSubmit, actor.RegionID); err != nil {
		return SubmitIncidentResult{}, err
	}
	if err := domain.ValidateSymptom(input.Symptom); err != nil {
		return SubmitIncidentResult{}, err
	}
	if err := domain.ValidateSeverity(input.Severity); err != nil {
		return SubmitIncidentResult{}, err
	}
	if strings.TrimSpace(input.IdempotencyKey) == "" {
		return SubmitIncidentResult{}, &domain.FieldError{Field: "idempotency_key", Message: "is required"}
	}
	if len(input.IdempotencyKey) > 100 {
		return SubmitIncidentResult{}, &domain.FieldError{Field: "idempotency_key", Message: "is too long"}
	}
	now := s.clock.Now()
	if err := domain.ValidateMedia(input.Media, now); err != nil {
		return SubmitIncidentResult{}, err
	}
	field, batch, err := s.authorizeSubmission(ctx, actor, input.FieldID, input.CropBatchID)
	if err != nil {
		return SubmitIncidentResult{}, err
	}
	requestHash := input.RequestHash
	if requestHash == "" {
		payload, _ := json.Marshal(input)
		requestHash = auth.RequestHash("POST", "/v1/incidents", string(payload))
	}
	if replay, found, err := s.lookupReplay(ctx, actor.ID, input.IdempotencyKey, requestHash); err != nil {
		return SubmitIncidentResult{}, err
	} else if found {
		return replay, nil
	}
	incident := domain.Incident{ID: identity.New("incident"), RegionID: field.RegionID, FieldID: field.ID,
		CropBatchID: batch.ID, ReporterID: actor.ID, Status: domain.StatusSubmitted,
		Severity: input.Severity, Symptom: strings.TrimSpace(input.Symptom), Version: 1,
		SubmittedAt: now, UpdatedAt: now}
	for index := range input.Media {
		input.Media[index].ID = identity.New("media")
		input.Media[index].IncidentID = incident.ID
		input.Media[index].UploaderID = actor.ID
		input.Media[index].CreatedAt = now
	}
	record := repository.IdempotencyRecord{ID: identity.New("idem"), UserID: actor.ID,
		Method: "POST", Path: "/v1/incidents", Key: input.IdempotencyKey,
		RequestHash: requestHash, ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now}
	responseBody, _ := json.Marshal(SubmitIncidentResult{Incident: incident})
	escalationPayload, _ := json.Marshal(map[string]any{"incident_id": incident.ID, "version": incident.Version})
	escalationJob := domain.OutboxJob{ID: identity.New("job"), RegionID: incident.RegionID,
		Kind: "incident.escalate", AggregateID: incident.ID, Payload: string(escalationPayload),
		Status: domain.JobPending, MaxAttempts: 5, RunAfter: now.Add(2 * time.Hour), CreatedAt: now, UpdatedAt: now}
	event, err := audit.New(audit.Input{RegionID: actor.RegionID, ActorID: actor.ID,
		ObjectType: "incident", ObjectID: incident.ID, Action: "incident.submit", Result: "success",
		RequestID: requestmeta.RequestID(ctx), Details: map[string]any{"field_id": field.ID, "media_count": len(input.Media)}, At: now})
	if err != nil {
		return SubmitIncidentResult{}, err
	}
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.ReserveIdempotency(ctx, record); err != nil {
			return err
		}
		if err := q.CreateIncident(ctx, incident); err != nil {
			return err
		}
		for _, item := range input.Media {
			if err := q.CreateMedia(ctx, item); err != nil {
				return err
			}
			payload, _ := json.Marshal(map[string]any{"media_id": item.ID, "incident_id": incident.ID,
				"object_key": item.ObjectKey, "checksum": item.Checksum})
			job := domain.OutboxJob{ID: identity.New("job"), RegionID: incident.RegionID,
				Kind: "media.process", AggregateID: incident.ID, Payload: string(payload), Status: domain.JobPending,
				MaxAttempts: 5, RunAfter: now, CreatedAt: now, UpdatedAt: now}
			if err := q.CreateJob(ctx, job); err != nil {
				return err
			}
		}
		if err := q.CreateJob(ctx, escalationJob); err != nil {
			return err
		}
		if err := q.CreateAudit(ctx, event); err != nil {
			return err
		}
		return q.CompleteIdempotency(ctx, record.ID, 201, string(responseBody))
	})
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			if replay, found, replayErr := s.lookupReplay(ctx, actor.ID, input.IdempotencyKey, requestHash); replayErr == nil && found {
				return replay, nil
			}
		}
		return SubmitIncidentResult{}, err
	}
	return SubmitIncidentResult{Incident: incident}, nil
}

func (s *Service) authorizeSubmission(ctx context.Context, actor domain.User, fieldID, batchID string) (domain.Field, domain.CropBatch, error) {
	var field domain.Field
	var batch domain.CropBatch
	err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		if field, err = q.FieldByID(ctx, fieldID); err != nil {
			return err
		}
		if !domain.CanViewField(actor, field) || actor.Role != domain.RoleFarmer {
			return domain.ErrForbidden
		}
		if batch, err = q.CropBatchByID(ctx, batchID); err != nil {
			return err
		}
		if batch.FieldID != field.ID || batch.EndedAt != nil {
			return &domain.ConflictError{Resource: "crop batch", Reason: "not active for field"}
		}
		return nil
	})
	return field, batch, err
}

func (s *Service) lookupReplay(ctx context.Context, userID, key, hash string) (SubmitIncidentResult, bool, error) {
	var record repository.IdempotencyRecord
	err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		record, err = q.Idempotency(ctx, userID, "POST", "/v1/incidents", key)
		return err
	})
	if errors.Is(err, domain.ErrNotFound) {
		return SubmitIncidentResult{}, false, nil
	}
	if err != nil {
		return SubmitIncidentResult{}, false, err
	}
	if record.RequestHash != hash {
		return SubmitIncidentResult{}, false, &domain.ConflictError{Resource: "idempotency key", Reason: "request payload differs"}
	}
	if record.ResponseBody == "" {
		return SubmitIncidentResult{}, false, &domain.ConflictError{Resource: "idempotency key", Reason: "request is still in progress"}
	}
	var result SubmitIncidentResult
	if err := json.Unmarshal([]byte(record.ResponseBody), &result); err != nil {
		return SubmitIncidentResult{}, false, fmt.Errorf("decode idempotent response: %w", err)
	}
	result.Replay = true
	return result, true, nil
}

func (s *Service) GetIncident(ctx context.Context, actor domain.User, id string) (domain.Incident, error) {
	var incident domain.Incident
	err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		incident, err = q.IncidentByID(ctx, id)
		return err
	})
	if err != nil {
		return domain.Incident{}, err
	}
	if err := domain.Require(actor, domain.ActionView, incident.RegionID); err != nil {
		return domain.Incident{}, err
	}
	if actor.Role == domain.RoleFarmer && actor.ID != incident.ReporterID {
		return domain.Incident{}, domain.ErrForbidden
	}
	if actor.Role == domain.RoleExpert && incident.AssignedExpert != actor.ID && incident.Status != domain.StatusTriaged {
		return domain.Incident{}, domain.ErrForbidden
	}
	if err := s.recordAccess(ctx, actor, "incident", incident.ID, "incident.view"); err != nil {
		return domain.Incident{}, err
	}
	return incident, nil
}

func (s *Service) ListIncidents(ctx context.Context, actor domain.User, filter repository.IncidentFilter) ([]domain.Incident, int, error) {
	if !domain.Can(actor.Role, domain.ActionView) || !actor.Active {
		return nil, 0, domain.ErrForbidden
	}
	filter.RegionID = actor.RegionID
	if actor.Role == domain.RoleFarmer {
		filter.ReporterID = actor.ID
	}
	if actor.Role == domain.RoleExpert {
		filter.ViewerExpertID = actor.ID
	}
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 25
	}
	if filter.Offset < 0 {
		return nil, 0, &domain.FieldError{Field: "offset", Message: "must not be negative"}
	}
	var items []domain.Incident
	var total int
	err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		items, total, err = q.ListIncidents(ctx, filter)
		return err
	})
	if err != nil {
		return nil, 0, err
	}
	if err := s.recordAccess(ctx, actor, "incident_collection", actor.RegionID, "incident.list"); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *Service) recordAccess(ctx context.Context, actor domain.User, objectType, objectID, action string) error {
	event, err := audit.New(audit.Input{RegionID: actor.RegionID, ActorID: actor.ID,
		ObjectType: objectType, ObjectID: objectID, Action: action, Result: "success",
		RequestID: requestmeta.RequestID(ctx), Details: map[string]any{"access": "read"}, At: s.clock.Now()})
	if err != nil {
		return err
	}
	_ = s.store.WithinTx(ctx, func(q *repository.Queries) error { return q.CreateAudit(ctx, event) })
	return nil
}
