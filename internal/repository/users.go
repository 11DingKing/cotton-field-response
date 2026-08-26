package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
)

func (q *Queries) CreateRegion(ctx context.Context, region domain.Region) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO regions(id,name,timezone,active,created_at)
VALUES(?,?,?,?,?)`, region.ID, region.Name, region.Timezone, region.Active, timestamp(region.CreatedAt))
	return classifyWrite(err, "region")
}

func (q *Queries) CreateUser(ctx context.Context, user domain.User) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO users(id,region_id,name,email,password_hash,role,active,created_at)
VALUES(?,?,?,?,?,?,?,?)`, user.ID, user.RegionID, user.Name, user.Email, user.PasswordHash,
		user.Role, user.Active, timestamp(user.CreatedAt))
	return classifyWrite(err, "user")
}

func scanUser(row interface{ Scan(...any) error }) (domain.User, error) {
	var user domain.User
	var created string
	err := row.Scan(&user.ID, &user.RegionID, &user.Name, &user.Email, &user.PasswordHash,
		&user.Role, &user.Active, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("scan user: %w", err)
	}
	user.CreatedAt, err = parseTime(created)
	return user, err
}

func (q *Queries) UserByEmail(ctx context.Context, email string) (domain.User, error) {
	return scanUser(q.db.QueryRowContext(ctx, `SELECT id,region_id,name,email,password_hash,role,active,created_at
FROM users WHERE email = ? COLLATE NOCASE`, email))
}

func (q *Queries) UserByID(ctx context.Context, id string) (domain.User, error) {
	return scanUser(q.db.QueryRowContext(ctx, `SELECT id,region_id,name,email,password_hash,role,active,created_at
FROM users WHERE id = ?`, id))
}

func (q *Queries) CreateSession(ctx context.Context, session domain.Session) error {
	_, err := q.db.ExecContext(ctx, `INSERT INTO sessions(id,user_id,token_hash,expires_at,revoked_at,created_at)
VALUES(?,?,?,?,?,?)`, session.ID, session.UserID, session.TokenHash, timestamp(session.ExpiresAt),
		nullableTime(session.RevokedAt), timestamp(session.CreatedAt))
	return classifyWrite(err, "session")
}

func (q *Queries) UserByTokenHash(ctx context.Context, tokenHash string, now time.Time) (domain.User, error) {
	return scanUser(q.db.QueryRowContext(ctx, `SELECT u.id,u.region_id,u.name,u.email,u.password_hash,u.role,u.active,u.created_at
FROM sessions s JOIN users u ON u.id=s.user_id
WHERE s.token_hash=? AND s.revoked_at IS NULL AND s.expires_at>? AND u.active=1`, tokenHash, timestamp(now)))
}

func (q *Queries) RevokeSession(ctx context.Context, tokenHash string, at time.Time) error {
	result, err := q.db.ExecContext(ctx, `UPDATE sessions SET revoked_at=?
WHERE token_hash=? AND revoked_at IS NULL`, timestamp(at), tokenHash)
	if err != nil {
		return classifyWrite(err, "session")
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read session revoke result: %w", err)
	}
	if count == 0 {
		return domain.ErrUnauthorized
	}
	return nil
}

func (q *Queries) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	result, err := q.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at<=? OR revoked_at IS NOT NULL`, timestamp(now))
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return result.RowsAffected()
}
