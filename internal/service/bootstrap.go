package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/auth"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/identity"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type BootstrapResult struct {
	RegionID    string
	FarmerID    string
	TechID      string
	ExpertID    string
	ManagerID   string
	FieldID     string
	CropBatchID string
}

func (s *Service) Bootstrap(ctx context.Context) (BootstrapResult, error) {
	result := BootstrapResult{
		RegionID: "region-demo", FarmerID: "user-farmer", TechID: "user-tech",
		ExpertID: "user-expert", ManagerID: "user-manager", FieldID: "field-demo",
		CropBatchID: "batch-demo",
	}
	var existing domain.User
	err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		existing, err = q.UserByEmail(ctx, "farmer@example.test")
		return err
	})
	if err == nil && existing.ID != "" {
		return result, nil
	}
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return BootstrapResult{}, err
	}
	now := s.clock.Now()
	password, err := auth.HashPassword("Cotton2026Demo")
	if err != nil {
		return BootstrapResult{}, err
	}
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.CreateRegion(ctx, domain.Region{ID: result.RegionID, Name: "示范棉区", Timezone: "Asia/Shanghai", Active: true, CreatedAt: now}); err != nil {
			return err
		}
		users := []domain.User{
			{ID: result.FarmerID, RegionID: result.RegionID, Name: "示范棉农", Email: "farmer@example.test", PasswordHash: password, Role: domain.RoleFarmer, Active: true, CreatedAt: now},
			{ID: result.TechID, RegionID: result.RegionID, Name: "基层农技员", Email: "tech@example.test", PasswordHash: password, Role: domain.RoleTechnician, Active: true, CreatedAt: now},
			{ID: result.ExpertID, RegionID: result.RegionID, Name: "植保专家", Email: "expert@example.test", PasswordHash: password, Role: domain.RoleExpert, Active: true, CreatedAt: now},
			{ID: result.ManagerID, RegionID: result.RegionID, Name: "区域负责人", Email: "manager@example.test", PasswordHash: password, Role: domain.RoleManager, Active: true, CreatedAt: now},
		}
		for _, user := range users {
			if err := q.CreateUser(ctx, user); err != nil {
				return fmt.Errorf("create bootstrap user %s: %w", user.Role, err)
			}
		}
		if err := q.CreateField(ctx, domain.Field{ID: result.FieldID, RegionID: result.RegionID,
			FarmerID: result.FarmerID, Name: "东河一号田", AreaMu: 28.5, Latitude: 41.12,
			Longitude: 85.33, Active: true, CreatedAt: now}); err != nil {
			return err
		}
		return q.CreateCropBatch(ctx, domain.CropBatch{ID: result.CropBatchID, FieldID: result.FieldID,
			Variety: "新陆中88", Season: fmt.Sprintf("%d", now.Year()), PlantedAt: now.Add(-90 * 24 * time.Hour), CreatedAt: now})
	})
	if err != nil {
		return BootstrapResult{}, err
	}
	_ = identity.New("bootstrap")
	return result, nil
}
