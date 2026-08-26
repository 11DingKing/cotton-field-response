package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
)

func (q *Queries) CreateAssignment(ctx context.Context, item domain.Assignment) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO assignments(id,incident_id,expert_id,slot_start,slot_end,status,created_at,accepted_at)
VALUES(?,?,?,?,?,?,?,?)`, item.ID, item.IncidentID, item.ExpertID, timestamp(item.SlotStart),
		timestamp(item.SlotEnd), item.Status, timestamp(item.CreatedAt), nullableTime(item.AcceptedAt))
	if err := classifyWrite(err, "expert assignment"); err != nil {
		return err
	}
	for slot := item.SlotStart; slot.Before(item.SlotEnd); slot = slot.Add(15 * time.Minute) {
		if _, err := q.db.ExecContext(ctx, `INSERT INTO assignment_slots(assignment_id,expert_id,slot_at)
VALUES(?,?,?)`, item.ID, item.ExpertID, timestamp(slot)); err != nil {
			return classifyWrite(err, "expert assignment slot")
		}
	}
	return nil
}

func (q *Queries) AcceptAssignment(ctx context.Context, incidentID, expertID string, at time.Time) error {
	result, err := q.db.ExecContext(ctx, `UPDATE assignments SET status='accepted',accepted_at=?
WHERE incident_id=? AND expert_id=? AND status='reserved'`, timestamp(at), incidentID, expertID)
	if err != nil {
		return classifyWrite(err, "assignment acceptance")
	}
	return requireAffected(result, "assignment acceptance")
}

func (q *Queries) ReleaseAssignment(ctx context.Context, incidentID string) error {
	if _, err := q.db.ExecContext(ctx, `DELETE FROM assignment_slots
WHERE assignment_id IN (SELECT id FROM assignments WHERE incident_id=? AND status IN ('reserved','accepted'))`, incidentID); err != nil {
		return classifyWrite(err, "assignment slot release")
	}
	_, err := q.db.ExecContext(ctx, `UPDATE assignments SET status='released'
WHERE incident_id=? AND status IN ('reserved','accepted')`, incidentID)
	return classifyWrite(err, "assignment release")
}

func (q *Queries) WithdrawIncidentAndReleaseAssignment(ctx context.Context, incidentID string, version int64, at string) error {
	result, err := q.db.ExecContext(ctx, `UPDATE incidents SET status='withdrawn',version=version+1,updated_at=?
WHERE id=? AND status IN ('submitted','validated','triaged','assigned') AND version=?`, at, incidentID, version)
	if err != nil {
		return classifyWrite(err, "incident withdrawal")
	}
	if err := requireAffected(result, "incident withdrawal"); err != nil {
		return err
	}
	return q.ReleaseAssignment(ctx, incidentID)
}

func (q *Queries) CreateConsultation(ctx context.Context, item domain.Consultation) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO consultations(id,incident_id,expert_id,seat,conclusion,confirmed_at,created_at)
VALUES(?,?,?,?,?,?,?)`, item.ID, item.IncidentID, item.ExpertID, item.Seat, item.Conclusion,
		nullableTime(item.ConfirmedAt), timestamp(item.CreatedAt))
	return classifyWrite(err, "consultation")
}

func (q *Queries) ConsultationCount(ctx context.Context, incidentID string) (int, error) {
	var count int
	err := q.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM consultations WHERE incident_id=?", incidentID).Scan(&count)
	return count, err
}

func (q *Queries) NextConsultationSeat(ctx context.Context, incidentID string) (int, error) {
	var seat int
	err := q.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seat),0)+1 FROM consultations WHERE incident_id=?`, incidentID).Scan(&seat)
	return seat, err
}

func (q *Queries) ConfirmConsultation(ctx context.Context, incidentID, expertID, conclusion string, at time.Time) error {
	result, err := q.db.ExecContext(ctx, `UPDATE consultations SET conclusion=?,confirmed_at=?
WHERE incident_id=? AND expert_id=? AND confirmed_at IS NULL`, conclusion, timestamp(at), incidentID, expertID)
	if err != nil {
		return classifyWrite(err, "consultation confirmation")
	}
	return requireAffected(result, "consultation confirmation")
}

func (q *Queries) CreateTreatmentPlan(ctx context.Context, plan domain.TreatmentPlan) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO treatment_plans(id,incident_id,author_id,instruction,safety_note,version,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?)`, plan.ID, plan.IncidentID, plan.AuthorID, plan.Instruction, plan.SafetyNote,
		plan.Version, timestamp(plan.CreatedAt), timestamp(plan.UpdatedAt))
	return classifyWrite(err, "treatment plan")
}

func (q *Queries) TreatmentPlan(ctx context.Context, incidentID string) (domain.TreatmentPlan, error) {
	var plan domain.TreatmentPlan
	var created, updated string
	err := q.db.QueryRowContext(ctx, `SELECT id,incident_id,author_id,instruction,safety_note,version,created_at,updated_at
FROM treatment_plans WHERE incident_id=?`, incidentID).Scan(&plan.ID, &plan.IncidentID, &plan.AuthorID,
		&plan.Instruction, &plan.SafetyNote, &plan.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TreatmentPlan{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.TreatmentPlan{}, fmt.Errorf("read treatment plan: %w", err)
	}
	if plan.CreatedAt, err = parseTime(created); err != nil {
		return domain.TreatmentPlan{}, err
	}
	plan.UpdatedAt, err = parseTime(updated)
	return plan, err
}

func (q *Queries) CreateFollowup(ctx context.Context, item domain.Followup) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO followups(id,incident_id,reviewer_id,due_at,outcome,completed_at,created_at)
VALUES(?,?,?,?,?,?,?)`, item.ID, item.IncidentID, nullString(item.ReviewerID), timestamp(item.DueAt),
		item.Outcome, nullableTime(item.CompletedAt), timestamp(item.CreatedAt))
	return classifyWrite(err, "followup")
}

func (q *Queries) CompleteFollowup(ctx context.Context, id, reviewerID, outcome string, at time.Time) error {
	result, err := q.db.ExecContext(ctx, `UPDATE followups SET reviewer_id=?,outcome=?,completed_at=?
WHERE id=? AND completed_at IS NULL`, reviewerID, outcome, timestamp(at), id)
	if err != nil {
		return classifyWrite(err, "followup completion")
	}
	return requireAffected(result, "followup completion")
}
