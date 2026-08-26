package service

import (
	"context"

	"github.com/11DingKing/cotton-field-response/internal/audit"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
	"github.com/11DingKing/cotton-field-response/internal/requestmeta"
)

func actionForTarget(target domain.IncidentStatus) domain.Action {
	switch target {
	case domain.StatusValidated:
		return domain.ActionValidate
	case domain.StatusTriaged:
		return domain.ActionTriage
	case domain.StatusExecuting:
		return domain.ActionExecute
	case domain.StatusReviewPending:
		return domain.ActionReview
	case domain.StatusClosed:
		return domain.ActionClose
	case domain.StatusReopened:
		return domain.ActionReopen
	default:
		return domain.ActionView
	}
}

func (s *Service) Transition(ctx context.Context, actor domain.User, incidentID string,
	target domain.IncidentStatus, expectedVersion int64) (domain.Incident, error) {
	incident, err := s.GetIncident(ctx, actor, incidentID)
	if err != nil {
		return domain.Incident{}, err
	}
	if err := domain.Require(actor, actionForTarget(target), incident.RegionID); err != nil {
		return domain.Incident{}, err
	}
	if expectedVersion != incident.Version {
		return domain.Incident{}, &domain.ConflictError{Resource: "incident", Reason: "version mismatch"}
	}
	if err := domain.RequireTransition(incident.ID, incident.Status, target); err != nil {
		return domain.Incident{}, err
	}
	if err := validateAssociatedState(target, incident); err != nil {
		return domain.Incident{}, err
	}
	now := s.clock.Now()
	event, err := audit.New(audit.Input{RegionID: incident.RegionID, ActorID: actor.ID,
		ObjectType: "incident", ObjectID: incident.ID, Action: "incident.transition", Result: "success",
		RequestID: requestmeta.RequestID(ctx), Details: map[string]any{"from": incident.Status, "to": target}, At: now})
	if err != nil {
		return domain.Incident{}, err
	}
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.UpdateIncidentState(ctx, incident.ID, incident.Status, target, incident.Version, now.Format(timeLayout)); err != nil {
			return err
		}
		return q.CreateAudit(ctx, event)
	})
	if err != nil {
		return domain.Incident{}, err
	}
	incident.Status = target
	incident.Version++
	incident.UpdatedAt = now
	return incident, nil
}

func validateAssociatedState(target domain.IncidentStatus, incident domain.Incident) error {
	if target == domain.StatusClosed && incident.Diagnosis == "" {
		return &domain.ConflictError{Resource: "incident", Reason: "diagnosis is required before closing"}
	}
	if target == domain.StatusExecuting && incident.AssignedExpert == "" {
		return &domain.ConflictError{Resource: "incident", Reason: "expert assignment is required"}
	}
	return nil
}

func (s *Service) Withdraw(ctx context.Context, actor domain.User, incidentID string, expectedVersion int64) (domain.Incident, error) {
	incident, err := s.GetIncident(ctx, actor, incidentID)
	if err != nil {
		return domain.Incident{}, err
	}
	if !domain.CanWithdraw(actor, incident) {
		return domain.Incident{}, domain.ErrForbidden
	}
	if expectedVersion != incident.Version {
		return domain.Incident{}, &domain.ConflictError{Resource: "incident", Reason: "version mismatch"}
	}
	if err := domain.RequireTransition(incident.ID, incident.Status, domain.StatusWithdrawn); err != nil {
		return domain.Incident{}, err
	}
	now := s.clock.Now()
	event, _ := audit.New(audit.Input{RegionID: incident.RegionID, ActorID: actor.ID, ObjectType: "incident",
		ObjectID: incident.ID, Action: "incident.withdraw", Result: "success", RequestID: requestmeta.RequestID(ctx),
		Details: map[string]any{"previous_status": incident.Status}, At: now})
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.UpdateIncidentState(ctx, incident.ID, incident.Status, domain.StatusWithdrawn, incident.Version, now.Format(timeLayout)); err != nil {
			return err
		}
		return q.CreateAudit(ctx, event)
	})
	if err != nil {
		return domain.Incident{}, err
	}
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		return q.ReleaseAssignment(ctx, incident.ID)
	})
	if err != nil {
		return domain.Incident{}, err
	}
	incident.Status = domain.StatusWithdrawn
	incident.Version++
	incident.UpdatedAt = now
	return incident, nil
}
