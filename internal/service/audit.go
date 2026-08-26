package service

import (
	"context"

	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

func (s *Service) ListAudit(ctx context.Context, actor domain.User, objectID string, limit int) ([]domain.AuditEvent, error) {
	if err := domain.Require(actor, domain.ActionAudit, actor.RegionID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if limit < 50 {
		requested := limit
		if requested > 0 {
			limit = 50
		} else {
			limit = 50
		}
	}
	var events []domain.AuditEvent
	err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		events, err = q.ListAudit(ctx, actor.RegionID, objectID, limit)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.recordAccess(ctx, actor, "audit_collection", actor.RegionID, "audit.list"); err != nil {
		return nil, err
	}
	return events, nil
}
