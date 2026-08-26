package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
)

func (q *Queries) CreateIncident(ctx context.Context, incident domain.Incident) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO incidents(
id,region_id,field_id,crop_batch_id,reporter_id,status,severity,symptom,diagnosis,
assigned_expert,version,submitted_at,updated_at,closed_at,triage_due_at,review_due_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, incident.ID, incident.RegionID, incident.FieldID,
		incident.CropBatchID, incident.ReporterID, incident.Status, incident.Severity, incident.Symptom,
		incident.Diagnosis, nullString(incident.AssignedExpert), incident.Version,
		timestamp(incident.SubmittedAt), timestamp(incident.UpdatedAt), nullableTime(incident.ClosedAt),
		timestamp(incident.SubmittedAt.Add(2*time.Hour)), nil)
	return classifyWrite(err, "incident")
}

func nullString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (q *Queries) CreateMedia(ctx context.Context, media domain.Media) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO media(id,incident_id,uploader_id,object_key,content_type,checksum,captured_at,created_at)
VALUES(?,?,?,?,?,?,?,?)`, media.ID, media.IncidentID, media.UploaderID, media.ObjectKey,
		media.ContentType, media.Checksum, timestamp(media.CapturedAt), timestamp(media.CreatedAt))
	return classifyWrite(err, "incident media")
}

func scanIncident(row interface{ Scan(...any) error }) (domain.Incident, error) {
	var incident domain.Incident
	var submitted, updated string
	var expert, closed sql.NullString
	err := row.Scan(&incident.ID, &incident.RegionID, &incident.FieldID, &incident.CropBatchID,
		&incident.ReporterID, &incident.Status, &incident.Severity, &incident.Symptom,
		&incident.Diagnosis, &expert, &incident.Version, &submitted, &updated, &closed)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Incident{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Incident{}, fmt.Errorf("scan incident: %w", err)
	}
	incident.AssignedExpert = expert.String
	var parseErr error
	if incident.SubmittedAt, parseErr = parseTime(submitted); parseErr != nil {
		return domain.Incident{}, parseErr
	}
	if incident.UpdatedAt, parseErr = parseTime(updated); parseErr != nil {
		return domain.Incident{}, parseErr
	}
	incident.ClosedAt, parseErr = parseNullableTime(closed)
	return incident, parseErr
}

const incidentColumns = `id,region_id,field_id,crop_batch_id,reporter_id,status,severity,symptom,
diagnosis,assigned_expert,version,submitted_at,updated_at,closed_at`

func (q *Queries) IncidentByID(ctx context.Context, id string) (domain.Incident, error) {
	return scanIncident(q.db.QueryRowContext(ctx, "SELECT "+incidentColumns+" FROM incidents WHERE id=?", id))
}

func (q *Queries) UpdateIncidentState(ctx context.Context, id string, expected domain.IncidentStatus,
	target domain.IncidentStatus, version int64, at string) error {
	result, err := q.db.ExecContext(ctx, `UPDATE incidents SET status=?,version=version+1,updated_at=?
WHERE id=? AND status=? AND version=?`, target, at, id, expected, version)
	if err != nil {
		return classifyWrite(err, "incident state")
	}
	return requireAffected(result, "incident state")
}

func (q *Queries) AssignIncident(ctx context.Context, id, expertID string, version int64, at string) error {
	result, err := q.db.ExecContext(ctx, `UPDATE incidents SET assigned_expert=?,status='assigned',version=version+1,updated_at=?
WHERE id=? AND status IN ('triaged','escalated','reopened') AND version=?`, expertID, at, id, version)
	if err != nil {
		return classifyWrite(err, "incident assignment")
	}
	return requireAffected(result, "incident assignment")
}

func (q *Queries) SetDiagnosis(ctx context.Context, id, diagnosis string, version int64, at string) error {
	result, err := q.db.ExecContext(ctx, `UPDATE incidents SET diagnosis=?,status='confirmed',version=version+1,updated_at=?
WHERE id=? AND status='accepted' AND version=?`, diagnosis, at, id, version)
	if err != nil {
		return classifyWrite(err, "incident diagnosis")
	}
	return requireAffected(result, "incident diagnosis")
}

type IncidentFilter struct {
	RegionID       string
	Status         domain.IncidentStatus
	FieldID        string
	ReporterID     string
	ViewerExpertID string
	Limit          int
	Offset         int
}

func (q *Queries) ListIncidents(ctx context.Context, filter IncidentFilter) ([]domain.Incident, int, error) {
	where := []string{"1=1"}
	args := []any{}
	if filter.RegionID != "" { where = append(where, "region_id=?"); args = append(args, filter.RegionID) }
	if filter.Status != "" {
		where = append(where, "status=?")
		args = append(args, filter.Status)
	}
	if filter.FieldID != "" {
		where = append(where, "field_id=?")
		args = append(args, filter.FieldID)
	}
	if filter.ReporterID != "" {
		where = append(where, "reporter_id=?")
		args = append(args, filter.ReporterID)
	}
	if filter.ViewerExpertID != "" {
		where = append(where, "(status='triaged' OR assigned_expert=?)")
		args = append(args, filter.ViewerExpertID)
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := q.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM incidents WHERE "+clause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count incidents: %w", err)
	}
	queryArgs := append(append([]any{}, args...), filter.Limit, filter.Offset)
	rows, err := q.db.QueryContext(ctx, "SELECT "+incidentColumns+" FROM incidents WHERE "+clause+
		" ORDER BY updated_at DESC,id ASC LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list incidents: %w", err)
	}
	defer rows.Close()
	items := make([]domain.Incident, 0, filter.Limit)
	for rows.Next() {
		item, err := scanIncident(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate incidents: %w", err)
	}
	return items, total, nil
}
