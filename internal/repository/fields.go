package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/11DingKing/cotton-field-response/internal/domain"
)

func (q *Queries) CreateField(ctx context.Context, field domain.Field) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO fields(id,region_id,farmer_id,name,area_mu,latitude,longitude,active,created_at)
VALUES(?,?,?,?,?,?,?,?,?)`, field.ID, field.RegionID, field.FarmerID, field.Name, field.AreaMu,
		field.Latitude, field.Longitude, field.Active, timestamp(field.CreatedAt))
	return classifyWrite(err, "field")
}

func (q *Queries) FieldByID(ctx context.Context, id string) (domain.Field, error) {
	var field domain.Field
	var created string
	err := q.db.QueryRowContext(ctx, `SELECT id,region_id,farmer_id,name,area_mu,latitude,longitude,active,created_at
FROM fields WHERE id=?`, id).Scan(&field.ID, &field.RegionID, &field.FarmerID, &field.Name,
		&field.AreaMu, &field.Latitude, &field.Longitude, &field.Active, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Field{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Field{}, fmt.Errorf("read field: %w", err)
	}
	field.CreatedAt, err = parseTime(created)
	return field, err
}

func (q *Queries) CreateCropBatch(ctx context.Context, batch domain.CropBatch) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO crop_batches(id,field_id,variety,season,planted_at,ended_at,created_at)
VALUES(?,?,?,?,?,?,?)`, batch.ID, batch.FieldID, batch.Variety, batch.Season,
		timestamp(batch.PlantedAt), nullableTime(batch.EndedAt), timestamp(batch.CreatedAt))
	return classifyWrite(err, "crop batch")
}

func (q *Queries) CropBatchByID(ctx context.Context, id string) (domain.CropBatch, error) {
	var batch domain.CropBatch
	var planted, created string
	var ended sql.NullString
	err := q.db.QueryRowContext(ctx, `SELECT id,field_id,variety,season,planted_at,ended_at,created_at
FROM crop_batches WHERE id=?`, id).Scan(&batch.ID, &batch.FieldID, &batch.Variety, &batch.Season,
		&planted, &ended, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.CropBatch{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.CropBatch{}, fmt.Errorf("read crop batch: %w", err)
	}
	if batch.PlantedAt, err = parseTime(planted); err != nil {
		return domain.CropBatch{}, err
	}
	if batch.CreatedAt, err = parseTime(created); err != nil {
		return domain.CropBatch{}, err
	}
	batch.EndedAt, err = parseNullableTime(ended)
	return batch, err
}
