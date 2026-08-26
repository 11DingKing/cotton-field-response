package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
)

type IdempotencyRecord struct {
	ID           string
	UserID       string
	Method       string
	Path         string
	Key          string
	RequestHash  string
	ResponseCode int
	ResponseBody string
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

func (q *Queries) ReserveIdempotency(ctx context.Context, record IdempotencyRecord) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO idempotency_keys(
id,user_id,method,path,key,request_hash,response_code,response_body,expires_at,created_at)
VALUES(?,?,?,?,?,?,?,?,?,?)`, record.ID, record.UserID, record.Method, record.Path, record.Key,
		record.RequestHash, nil, nil, timestamp(record.ExpiresAt), timestamp(record.CreatedAt))
	return classifyWrite(err, "idempotency key")
}

func (q *Queries) Idempotency(ctx context.Context, userID, method, path, key string) (IdempotencyRecord, error) {
	var item IdempotencyRecord
	var code sql.NullInt64
	var body sql.NullString
	var expires, created string
	err := q.db.QueryRowContext(ctx, `SELECT id,user_id,method,path,key,request_hash,response_code,response_body,expires_at,created_at
FROM idempotency_keys WHERE user_id=? AND method=? AND path=? AND key=?`, userID, method, path, key).
		Scan(&item.ID, &item.UserID, &item.Method, &item.Path, &item.Key, &item.RequestHash,
			&code, &body, &expires, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return IdempotencyRecord{}, domain.ErrNotFound
	}
	if err != nil {
		return IdempotencyRecord{}, fmt.Errorf("read idempotency record: %w", err)
	}
	item.ResponseCode = int(code.Int64)
	item.ResponseBody = body.String
	if item.ExpiresAt, err = parseTime(expires); err != nil {
		return IdempotencyRecord{}, err
	}
	item.CreatedAt, err = parseTime(created)
	return item, err
}

func (q *Queries) CompleteIdempotency(ctx context.Context, id string, code int, body string) error {
	result, err := q.db.ExecContext(ctx, `UPDATE idempotency_keys SET response_code=?,response_body=?
WHERE id=? AND response_code IS NULL`, code, body, id)
	if err != nil {
		return classifyWrite(err, "idempotency completion")
	}
	return requireAffected(result, "idempotency completion")
}

func (q *Queries) DeleteExpiredIdempotency(ctx context.Context, now time.Time) (int64, error) {
	result, err := q.db.ExecContext(ctx, "DELETE FROM idempotency_keys WHERE expires_at<=?", timestamp(now))
	if err != nil {
		return 0, fmt.Errorf("delete expired idempotency keys: %w", err)
	}
	return result.RowsAffected()
}
