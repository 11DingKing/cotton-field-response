package service

import (
	"time"

	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

type Options struct {
	SessionTTL           time.Duration
	ConsultationCapacity int
	Clock                Clock
}

type Service struct {
	store                *repository.Store
	clock                Clock
	sessionTTL           time.Duration
	consultationCapacity int
}

func New(store *repository.Store, options Options) *Service {
	clock := options.Clock
	if clock == nil {
		clock = realClock{}
	}
	if options.SessionTTL <= 0 {
		options.SessionTTL = 12 * time.Hour
	}
	if options.ConsultationCapacity <= 0 {
		options.ConsultationCapacity = 3
	}
	return &Service{store: store, clock: clock, sessionTTL: options.SessionTTL,
		consultationCapacity: options.ConsultationCapacity}
}

func (s *Service) Store() *repository.Store { return s.store }
