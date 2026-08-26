package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/11DingKing/cotton-field-response/internal/auth"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/identity"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type LoginInput struct {
	Email    string
	Password string
}

type LoginResult struct {
	Token     string      `json:"token"`
	ExpiresAt string      `json:"expires_at"`
	User      domain.User `json:"user"`
}

func (s *Service) Login(ctx context.Context, input LoginInput) (LoginResult, error) {
	input.Email = strings.TrimSpace(strings.ToLower(input.Email))
	if err := domain.ValidateEmail(input.Email); err != nil {
		return LoginResult{}, err
	}
	if input.Password == "" {
		return LoginResult{}, &domain.FieldError{Field: "password", Message: "is required"}
	}
	var user domain.User
	err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		user, err = q.UserByEmail(ctx, input.Email)
		return err
	})
	if err != nil || !user.Active || !auth.VerifyPassword(user.PasswordHash, input.Password) {
		return LoginResult{}, domain.ErrUnauthorized
	}
	plain, hash, err := auth.NewToken()
	if err != nil {
		return LoginResult{}, err
	}
	now := s.clock.Now()
	session := domain.Session{ID: identity.New("session"), UserID: user.ID, TokenHash: hash,
		ExpiresAt: now.Add(s.sessionTTL), CreatedAt: now}
	if err := s.store.WithinTx(ctx, func(q *repository.Queries) error {
		return q.CreateSession(ctx, session)
	}); err != nil {
		return LoginResult{}, fmt.Errorf("persist login session: %w", err)
	}
	return LoginResult{Token: plain, ExpiresAt: session.ExpiresAt.Format(timeLayout), User: user}, nil
}

const timeLayout = "2006-01-02T15:04:05.999999999Z07:00"

func (s *Service) Authenticate(ctx context.Context, token string) (domain.User, error) {
	if strings.TrimSpace(token) == "" {
		return domain.User{}, domain.ErrUnauthorized
	}
	var user domain.User
	err := s.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		user, err = q.UserByTokenHash(ctx, auth.TokenHash(token), s.clock.Now())
		return err
	})
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, domain.ErrUnauthorized
	}
	return user, err
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return domain.ErrUnauthorized
	}
	return s.store.WithinTx(ctx, func(q *repository.Queries) error {
		return q.RevokeSession(ctx, auth.TokenHash(token), s.clock.Now())
	})
}

func (s *Service) CleanAuthArtifacts(ctx context.Context) (sessions int64, keys int64, err error) {
	err = s.store.WithinTx(ctx, func(q *repository.Queries) error {
		var inner error
		if sessions, inner = q.DeleteExpiredSessions(ctx, s.clock.Now()); inner != nil {
			return inner
		}
		keys, inner = q.DeleteExpiredIdempotency(ctx, s.clock.Now())
		return inner
	})
	return
}
