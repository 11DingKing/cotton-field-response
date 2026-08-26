package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
)

func (q *Queries) CreateJob(ctx context.Context, job domain.OutboxJob) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO outbox_jobs(
id,region_id,kind,aggregate_id,payload,status,attempts,max_attempts,run_after,lease_until,last_error,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, job.ID, job.RegionID, job.Kind, job.AggregateID, job.Payload,
		job.Status, job.Attempts, job.MaxAttempts, timestamp(job.RunAfter), nullableTime(job.LeaseUntil),
		job.LastError, timestamp(job.CreatedAt), timestamp(job.UpdatedAt))
	return classifyWrite(err, "outbox job")
}

func scanJob(row interface{ Scan(...any) error }) (domain.OutboxJob, error) {
	var job domain.OutboxJob
	var runAfter, created, updated string
	var lease sql.NullString
	err := row.Scan(&job.ID, &job.RegionID, &job.Kind, &job.AggregateID, &job.Payload,
		&job.Status, &job.Attempts, &job.MaxAttempts, &runAfter, &lease, &job.LastError, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.OutboxJob{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.OutboxJob{}, fmt.Errorf("scan outbox job: %w", err)
	}
	var parseErr error
	if job.RunAfter, parseErr = parseTime(runAfter); parseErr != nil {
		return domain.OutboxJob{}, parseErr
	}
	if job.CreatedAt, parseErr = parseTime(created); parseErr != nil {
		return domain.OutboxJob{}, parseErr
	}
	if job.UpdatedAt, parseErr = parseTime(updated); parseErr != nil {
		return domain.OutboxJob{}, parseErr
	}
	job.LeaseUntil, parseErr = parseNullableTime(lease)
	return job, parseErr
}

func (q *Queries) LeaseJob(ctx context.Context, now time.Time, lease time.Duration) (domain.OutboxJob, error) {
	leaseUntil := now.Add(lease)
	var id string
	err := q.db.QueryRowContext(ctx, `UPDATE outbox_jobs
SET status='running',attempts=attempts+1,lease_until=?,updated_at=?
WHERE id=(
  SELECT id FROM outbox_jobs
  WHERE status IN ('pending','failed') AND run_after<=?
    AND (lease_until IS NULL OR lease_until<=?)
  ORDER BY run_after,id LIMIT 1
)
RETURNING id`, timestamp(leaseUntil), timestamp(now), timestamp(now), timestamp(now)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.OutboxJob{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.OutboxJob{}, fmt.Errorf("lease outbox job: %w", err)
	}
	return scanJob(q.db.QueryRowContext(ctx, `SELECT id,region_id,kind,aggregate_id,payload,status,attempts,max_attempts,
run_after,lease_until,last_error,created_at,updated_at FROM outbox_jobs WHERE id=?`, id))
}

func (q *Queries) CompleteJob(ctx context.Context, id string, now time.Time) error {
	result, err := q.db.ExecContext(ctx, `UPDATE outbox_jobs
SET status='succeeded',lease_until=NULL,last_error='',updated_at=?
WHERE id=? AND status='running'`, timestamp(now), id)
	if err != nil {
		return classifyWrite(err, "outbox completion")
	}
	return requireAffected(result, "outbox completion")
}

func (q *Queries) FailJob(ctx context.Context, job domain.OutboxJob, reason string, retryAt time.Time) error {
	status := domain.JobFailed
	if job.Attempts >= job.MaxAttempts {
		status = domain.JobDead
	}
	result, err := q.db.ExecContext(ctx, `UPDATE outbox_jobs
SET status=?,lease_until=NULL,last_error=?,run_after=?,updated_at=?
WHERE id=? AND status='running'`, status, reason, timestamp(retryAt), timestamp(time.Now().UTC()), job.ID)
	if err != nil {
		return classifyWrite(err, "outbox failure")
	}
	return requireAffected(result, "outbox failure")
}

func (q *Queries) RecoverExpiredLeases(ctx context.Context, now time.Time) (int64, error) {
	result, err := q.db.ExecContext(ctx, `UPDATE outbox_jobs
SET status='failed',lease_until=NULL,last_error='worker lease expired',run_after=?,updated_at=?
WHERE status='running' AND lease_until<=?`, timestamp(now), timestamp(now), timestamp(now))
	if err != nil {
		return 0, fmt.Errorf("recover expired outbox leases: %w", err)
	}
	return result.RowsAffected()
}

func (q *Queries) JobCounts(ctx context.Context) (map[domain.JobStatus]int, error) {
	rows, err := q.db.QueryContext(ctx, "SELECT status,COUNT(*) FROM outbox_jobs GROUP BY status")
	if err != nil {
		return nil, fmt.Errorf("count jobs: %w", err)
	}
	defer rows.Close()
	counts := make(map[domain.JobStatus]int)
	for rows.Next() {
		var status domain.JobStatus
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scan job count: %w", err)
		}
		counts[status] = count
	}
	return counts, rows.Err()
}

func (q *Queries) GenerateRiskSummary(ctx context.Context, id, regionID, season string, at time.Time) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO risk_summaries(id,region_id,season,open_incidents,severe_incidents,generated_at)
SELECT ?,?,?,
       COUNT(*) FILTER (WHERE status NOT IN ('closed','withdrawn')),
       COUNT(*) FILTER (WHERE status NOT IN ('closed','withdrawn') AND severity>=4),
       ?
FROM incidents WHERE region_id=?
ON CONFLICT(region_id,season) DO UPDATE SET
open_incidents=excluded.open_incidents,
severe_incidents=excluded.severe_incidents,
generated_at=excluded.generated_at`, id, regionID, season, timestamp(at), regionID)
	return classifyWrite(err, "seasonal risk summary")
}

func (q *Queries) RiskSummary(ctx context.Context, regionID, season string) (open, severe int, generated time.Time, err error) {
	var raw string
	err = q.db.QueryRowContext(ctx, `SELECT open_incidents,severe_incidents,generated_at
FROM risk_summaries WHERE region_id=? AND season=?`, regionID, season).Scan(&open, &severe, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, time.Time{}, domain.ErrNotFound
	}
	if err != nil {
		return 0, 0, time.Time{}, fmt.Errorf("read seasonal risk summary: %w", err)
	}
	generated, err = parseTime(raw)
	return
}
