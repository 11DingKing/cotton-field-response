package domain

import (
	"errors"
	"fmt"
)

var (
	ErrValidation   = errors.New("validation failed")
	ErrUnauthorized = errors.New("authentication required")
	ErrForbidden    = errors.New("operation forbidden")
	ErrNotFound     = errors.New("resource not found")
	ErrConflict     = errors.New("business conflict")
	ErrInvalidState = errors.New("invalid state transition")
	ErrCapacity     = errors.New("capacity exhausted")
	ErrExpired      = errors.New("resource expired")
	ErrCanceled     = errors.New("operation canceled")
)

type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func (e *FieldError) Unwrap() error { return ErrValidation }

type ConflictError struct {
	Resource string
	Reason   string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s conflict: %s", e.Resource, e.Reason)
}

func (e *ConflictError) Unwrap() error { return ErrConflict }

type StateError struct {
	IncidentID string
	From       IncidentStatus
	To         IncidentStatus
}

func (e *StateError) Error() string {
	return fmt.Sprintf("incident %s cannot move from %s to %s", e.IncidentID, e.From, e.To)
}

func (e *StateError) Unwrap() error { return ErrInvalidState }

func WrapNotFound(entity, id string) error {
	return fmt.Errorf("%w: %s %s", ErrNotFound, entity, id)
}

func IsClientError(err error) bool {
	return errors.Is(err, ErrValidation) || errors.Is(err, ErrUnauthorized) ||
		errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrConflict) || errors.Is(err, ErrInvalidState) ||
		errors.Is(err, ErrCapacity) || errors.Is(err, ErrExpired)
}
