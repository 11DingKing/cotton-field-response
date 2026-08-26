package service

import (
	"context"
	"fmt"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/audit"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/identity"
	"github.com/11DingKing/cotton-field-response/internal/repository"
	"github.com/11DingKing/cotton-field-response/internal/requestmeta"
)

type AssignInput struct {
	IncidentID      string
	ExpertID        string
	SlotStart       time.Time
	Duration        time.Duration
	ExpectedVersion int64
}

func (s *Service) AssignExpert(ctx context.Context, actor domain.User, input AssignInput) (domain.Assignment, error) {
	incident, err := s.GetIncident(ctx, actor, input.IncidentID)
	if err != nil {
		return domain.Assignment{}, err
	}
	if err := domain.Require(actor, domain.ActionAssign, incident.RegionID); err != nil {
		return domain.Assignment{}, err
	}
	if incident.Status != domain.StatusTriaged && incident.Status != domain.StatusEscalated && incident.Status != domain.StatusReopened {
		return domain.Assignment{}, &domain.StateError{IncidentID: incident.ID, From: incident.Status, To: domain.StatusAssigned}
	}
	if input.ExpectedVersion != incident.Version {
		return domain.Assignment{}, &domain.ConflictError{Resource: "incident", Reason: "version mismatch"}
	}
	if input.Duration < 15*time.Minute || input.Duration > 4*time.Hour {
		return domain.Assignment{}, &domain.FieldError{Field: "duration", Message: "must be between 15 minutes and 4 hours"}
	}
	if input.Duration%(15*time.Minute) != 0 || input.SlotStart.Minute()%15 != 0 ||
		input.SlotStart.Second() != 0 || input.SlotStart.Nanosecond() != 0 {
		return domain.Assignment{}, &domain.FieldError{Field: "slot", Message: "start and duration must align to 15-minute boundaries"}
	}
	if input.SlotStart.Before(s.clock.Now().Add(-time.Minute)) {
		return domain.Assignment{}, &domain.FieldError{Field: "slot_start", Message: "cannot be in the past"}
	}
	var expert domain.User
	if err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		expert, err = q.UserByID(ctx, input.ExpertID)
		return err
	}); err != nil {
		return domain.Assignment{}, err
	}
	if expert.Role != domain.RoleExpert || expert.RegionID != incident.RegionID || !expert.Active {
		return domain.Assignment{}, domain.ErrForbidden
	}
	now := s.clock.Now()
	item := domain.Assignment{ID: identity.New("assignment"), IncidentID: incident.ID, ExpertID: expert.ID,
		SlotStart: input.SlotStart.UTC(), SlotEnd: input.SlotStart.Add(input.Duration).UTC(),
		Status: domain.AssignmentReserved, CreatedAt: now}
	event, _ := audit.New(audit.Input{RegionID: incident.RegionID, ActorID: actor.ID, ObjectType: "incident",
		ObjectID: incident.ID, Action: "incident.assign", Result: "success", RequestID: requestmeta.RequestID(ctx),
		Details: map[string]any{"expert_id": expert.ID, "slot_start": item.SlotStart}, At: now})
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.CreateAssignment(ctx, item); err != nil {
			return err
		}
		if err := q.AssignIncident(ctx, incident.ID, expert.ID, incident.Version, now.Format(timeLayout)); err != nil {
			return err
		}
		return q.CreateAudit(ctx, event)
	})
	return item, err
}

func (s *Service) AcceptAssignment(ctx context.Context, actor domain.User, incidentID string, expectedVersion int64) (domain.Incident, error) {
	incident, err := s.GetIncident(ctx, actor, incidentID)
	if err != nil {
		return domain.Incident{}, err
	}
	if err := domain.Require(actor, domain.ActionAccept, incident.RegionID); err != nil {
		return domain.Incident{}, err
	}
	if incident.AssignedExpert != actor.ID {
		return domain.Incident{}, domain.ErrForbidden
	}
	if incident.Status != domain.StatusAssigned || incident.Version != expectedVersion {
		return domain.Incident{}, &domain.ConflictError{Resource: "assignment", Reason: "incident state or version changed"}
	}
	now := s.clock.Now()
	event, _ := audit.New(audit.Input{RegionID: incident.RegionID, ActorID: actor.ID, ObjectType: "incident",
		ObjectID: incident.ID, Action: "assignment.accept", Result: "success", RequestID: requestmeta.RequestID(ctx),
		Details: map[string]any{"expert_id": actor.ID}, At: now})
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.AcceptAssignment(ctx, incident.ID, actor.ID, now); err != nil {
			return err
		}
		if err := q.UpdateIncidentState(ctx, incident.ID, domain.StatusAssigned, domain.StatusAccepted,
			incident.Version, now.Format(timeLayout)); err != nil {
			return fmt.Errorf("advance accepted incident: %w", err)
		}
		return q.CreateAudit(ctx, event)
	})
	if err != nil {
		return domain.Incident{}, err
	}
	incident.Status = domain.StatusAccepted
	incident.Version++
	incident.UpdatedAt = now
	return incident, nil
}
