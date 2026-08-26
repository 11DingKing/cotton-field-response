package repository

import (
	"context"
	"fmt"

	"github.com/11DingKing/cotton-field-response/internal/domain"
)

func (q *Queries) CreateAudit(ctx context.Context, event domain.AuditEvent) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO audit_events(
id,region_id,actor_id,object_type,object_id,action,result,request_id,details,created_at)
VALUES(?,?,?,?,?,?,?,?,?,?)`, event.ID, event.RegionID, event.ActorID, event.ObjectType,
		event.ObjectID, event.Action, event.Result, event.RequestID, event.Details, timestamp(event.CreatedAt))
	return classifyWrite(err, "audit event")
}

func (q *Queries) AuditCount(ctx context.Context, objectID string) (int, error) {
	var count int
	if err := q.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_events WHERE object_id=?", objectID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count audit events: %w", err)
	}
	return count, nil
}

func (q *Queries) ListAudit(ctx context.Context, regionID, objectID string, limit int) ([]domain.AuditEvent, error) {
	rows, err := q.db.QueryContext(ctx, `SELECT id,region_id,actor_id,object_type,object_id,action,result,request_id,details,created_at
FROM audit_events WHERE region_id=? AND (?='' OR object_id=?) ORDER BY created_at DESC LIMIT ?`,
		regionID, objectID, objectID, limit)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	defer rows.Close()
	items := make([]domain.AuditEvent, 0, limit)
	for rows.Next() {
		var item domain.AuditEvent
		var created string
		if err := rows.Scan(&item.ID, &item.RegionID, &item.ActorID, &item.ObjectType, &item.ObjectID,
			&item.Action, &item.Result, &item.RequestID, &item.Details, &created); err != nil {
			return nil, fmt.Errorf("scan audit event: %w", err)
		}
		if item.CreatedAt, err = parseTime(created); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
