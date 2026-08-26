package service

import (
	"context"
	"strings"

	"github.com/11DingKing/cotton-field-response/internal/audit"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/identity"
	"github.com/11DingKing/cotton-field-response/internal/repository"
	"github.com/11DingKing/cotton-field-response/internal/requestmeta"
)

func (s *Service) InviteConsultant(ctx context.Context, actor domain.User, incidentID, expertID string) (domain.Consultation, error) {
	incident, err := s.GetIncident(ctx, actor, incidentID)
	if err != nil {
		return domain.Consultation{}, err
	}
	if err := domain.Require(actor, domain.ActionConsult, incident.RegionID); err != nil {
		return domain.Consultation{}, err
	}
	if incident.Status != domain.StatusAccepted && incident.Status != domain.StatusConfirmed {
		return domain.Consultation{}, &domain.ConflictError{Resource: "consultation", Reason: "incident is not under expert review"}
	}
	now := s.clock.Now()
	var item domain.Consultation
	event, _ := audit.New(audit.Input{RegionID: incident.RegionID, ActorID: actor.ID, ObjectType: "incident",
		ObjectID: incident.ID, Action: "consultation.invite", Result: "success", RequestID: requestmeta.RequestID(ctx),
		Details: map[string]any{"expert_id": expertID}, At: now})
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		expert, err := q.UserByID(ctx, expertID)
		if err != nil {
			return err
		}
		if expert.Role != domain.RoleExpert || expert.RegionID != incident.RegionID || !expert.Active {
			return domain.ErrForbidden
		}
		count, err := q.ConsultationCount(ctx, incident.ID)
		if err != nil {
			return err
		}
		if count >= s.consultationCapacity {
			return domain.ErrCapacity
		}
		seat, err := q.NextConsultationSeat(ctx, incident.ID)
		if err != nil {
			return err
		}
		item = domain.Consultation{ID: identity.New("consult"), IncidentID: incident.ID,
			ExpertID: expertID, Seat: seat, CreatedAt: now}
		if err := q.CreateConsultation(ctx, item); err != nil {
			return err
		}
		return q.CreateAudit(ctx, event)
	})
	return item, err
}

func (s *Service) ConfirmConsultation(ctx context.Context, actor domain.User, incidentID, conclusion string) error {
	incident, err := s.GetIncident(ctx, actor, incidentID)
	if err != nil {
		return err
	}
	if err := domain.Require(actor, domain.ActionConsult, incident.RegionID); err != nil {
		return err
	}
	conclusion = strings.TrimSpace(conclusion)
	if len([]rune(conclusion)) < 10 {
		return &domain.FieldError{Field: "conclusion", Message: "must contain at least 10 characters"}
	}
	now := s.clock.Now()
	return s.store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.ConfirmConsultation(ctx, incident.ID, actor.ID, conclusion, now); err != nil {
			return err
		}
		event, _ := audit.New(audit.Input{RegionID: incident.RegionID, ActorID: actor.ID, ObjectType: "incident",
			ObjectID: incident.ID, Action: "consultation.confirm", Result: "success", RequestID: requestmeta.RequestID(ctx),
			Details: map[string]any{"conclusion_length": len([]rune(conclusion))}, At: now})
		return q.CreateAudit(ctx, event)
	})
}
