package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/audit"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/identity"
	"github.com/11DingKing/cotton-field-response/internal/repository"
	"github.com/11DingKing/cotton-field-response/internal/requestmeta"
)

type DiagnosisInput struct {
	IncidentID      string
	Diagnosis       string
	Instruction     string
	SafetyNote      string
	ReviewAfter     time.Duration
	ExpectedVersion int64
}

func (s *Service) RecordDiagnosis(ctx context.Context, actor domain.User, input DiagnosisInput) (domain.TreatmentPlan, domain.Followup, error) {
	incident, err := s.GetIncident(ctx, actor, input.IncidentID)
	if err != nil {
		return domain.TreatmentPlan{}, domain.Followup{}, err
	}
	if err := domain.Require(actor, domain.ActionDiagnose, incident.RegionID); err != nil {
		return domain.TreatmentPlan{}, domain.Followup{}, err
	}
	if incident.AssignedExpert != actor.ID || incident.Status != domain.StatusAccepted || incident.Version != input.ExpectedVersion {
		return domain.TreatmentPlan{}, domain.Followup{}, &domain.ConflictError{Resource: "diagnosis", Reason: "assignment, state or version changed"}
	}
	if len([]rune(strings.TrimSpace(input.Diagnosis))) < 10 {
		return domain.TreatmentPlan{}, domain.Followup{}, &domain.FieldError{Field: "diagnosis", Message: "must contain at least 10 characters"}
	}
	if len([]rune(strings.TrimSpace(input.Instruction))) < 10 {
		return domain.TreatmentPlan{}, domain.Followup{}, &domain.FieldError{Field: "instruction", Message: "must contain at least 10 characters"}
	}
	if input.ReviewAfter < 24*time.Hour || input.ReviewAfter > 30*24*time.Hour {
		return domain.TreatmentPlan{}, domain.Followup{}, &domain.FieldError{Field: "review_after", Message: "must be between 24 hours and 30 days"}
	}
	now := s.clock.Now()
	plan := domain.TreatmentPlan{ID: identity.New("plan"), IncidentID: incident.ID, AuthorID: actor.ID,
		Instruction: strings.TrimSpace(input.Instruction), SafetyNote: strings.TrimSpace(input.SafetyNote),
		Version: 1, CreatedAt: now, UpdatedAt: now}
	followup := domain.Followup{ID: identity.New("followup"), IncidentID: incident.ID,
		DueAt: now.Add(input.ReviewAfter), CreatedAt: now}
	payload, _ := json.Marshal(map[string]any{"incident_id": incident.ID, "due_at": followup.DueAt})
	job := domain.OutboxJob{ID: identity.New("job"), RegionID: incident.RegionID, Kind: "followup.reminder",
		AggregateID: incident.ID, Payload: string(payload), Status: domain.JobPending, MaxAttempts: 5,
		RunAfter: followup.DueAt.Add(-24 * time.Hour), CreatedAt: now, UpdatedAt: now}
	event, _ := audit.New(audit.Input{RegionID: incident.RegionID, ActorID: actor.ID, ObjectType: "incident",
		ObjectID: incident.ID, Action: "diagnosis.record", Result: "success", RequestID: requestmeta.RequestID(ctx),
		Details: map[string]any{"plan_id": plan.ID, "followup_due_at": followup.DueAt}, At: now})
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.SetDiagnosis(ctx, incident.ID, strings.TrimSpace(input.Diagnosis), incident.Version, now.Format(timeLayout)); err != nil {
			return err
		}
		if err := q.CreateTreatmentPlan(ctx, plan); err != nil {
			return err
		}
		if err := q.CreateFollowup(ctx, followup); err != nil {
			return err
		}
		if err := q.CreateJob(ctx, job); err != nil {
			return err
		}
		return q.CreateAudit(ctx, event)
	})
	return plan, followup, err
}
