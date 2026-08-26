package domain

import (
	"errors"
	"testing"
)

func TestIncidentStatusValidity(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status IncidentStatus
		valid  bool
	}{
		{name: "submitted", status: StatusSubmitted, valid: true},
		{name: "validated", status: StatusValidated, valid: true},
		{name: "triaged", status: StatusTriaged, valid: true},
		{name: "assigned", status: StatusAssigned, valid: true},
		{name: "accepted", status: StatusAccepted, valid: true},
		{name: "confirmed", status: StatusConfirmed, valid: true},
		{name: "executing", status: StatusExecuting, valid: true},
		{name: "review pending", status: StatusReviewPending, valid: true},
		{name: "closed", status: StatusClosed, valid: true},
		{name: "withdrawn", status: StatusWithdrawn, valid: true},
		{name: "escalated", status: StatusEscalated, valid: true},
		{name: "reopened", status: StatusReopened, valid: true},
		{name: "empty", status: "", valid: false},
		{name: "unknown", status: "waiting", valid: false},
		{name: "wrong case", status: "Submitted", valid: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := testCase.status.Valid(); got != testCase.valid {
				t.Fatalf("Valid() = %v, want %v", got, testCase.valid)
			}
		})
	}
}

func TestIncidentTerminalStatuses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		status   IncidentStatus
		terminal bool
	}{
		{status: StatusSubmitted, terminal: false},
		{status: StatusValidated, terminal: false},
		{status: StatusTriaged, terminal: false},
		{status: StatusAssigned, terminal: false},
		{status: StatusAccepted, terminal: false},
		{status: StatusConfirmed, terminal: false},
		{status: StatusExecuting, terminal: false},
		{status: StatusReviewPending, terminal: false},
		{status: StatusClosed, terminal: true},
		{status: StatusWithdrawn, terminal: true},
		{status: StatusEscalated, terminal: false},
		{status: StatusReopened, terminal: false},
	}
	for _, testCase := range cases {
		if got := testCase.status.Terminal(); got != testCase.terminal {
			t.Errorf("%s Terminal() = %v, want %v", testCase.status, got, testCase.terminal)
		}
	}
}

func TestAllowedIncidentTransitions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		from IncidentStatus
		to   IncidentStatus
	}{
		{name: "submit validate", from: StatusSubmitted, to: StatusValidated},
		{name: "submit withdraw", from: StatusSubmitted, to: StatusWithdrawn},
		{name: "validate triage", from: StatusValidated, to: StatusTriaged},
		{name: "validate withdraw", from: StatusValidated, to: StatusWithdrawn},
		{name: "triage assign", from: StatusTriaged, to: StatusAssigned},
		{name: "triage escalate", from: StatusTriaged, to: StatusEscalated},
		{name: "triage withdraw", from: StatusTriaged, to: StatusWithdrawn},
		{name: "assign accept", from: StatusAssigned, to: StatusAccepted},
		{name: "assign escalate", from: StatusAssigned, to: StatusEscalated},
		{name: "assign withdraw", from: StatusAssigned, to: StatusWithdrawn},
		{name: "accept confirm", from: StatusAccepted, to: StatusConfirmed},
		{name: "accept escalate", from: StatusAccepted, to: StatusEscalated},
		{name: "confirm execute", from: StatusConfirmed, to: StatusExecuting},
		{name: "confirm escalate", from: StatusConfirmed, to: StatusEscalated},
		{name: "execute review", from: StatusExecuting, to: StatusReviewPending},
		{name: "execute escalate", from: StatusExecuting, to: StatusEscalated},
		{name: "review close", from: StatusReviewPending, to: StatusClosed},
		{name: "review reopen", from: StatusReviewPending, to: StatusReopened},
		{name: "review escalate", from: StatusReviewPending, to: StatusEscalated},
		{name: "closed reopen", from: StatusClosed, to: StatusReopened},
		{name: "escalated reassign", from: StatusEscalated, to: StatusAssigned},
		{name: "escalated accept", from: StatusEscalated, to: StatusAccepted},
		{name: "reopened reassign", from: StatusReopened, to: StatusAssigned},
		{name: "reopened accept", from: StatusReopened, to: StatusAccepted},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if !CanTransition(testCase.from, testCase.to) {
				t.Fatalf("transition %s -> %s should be allowed", testCase.from, testCase.to)
			}
			if err := RequireTransition("incident-1", testCase.from, testCase.to); err != nil {
				t.Fatalf("RequireTransition() error = %v", err)
			}
		})
	}
}

func TestRejectedIncidentTransitions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		from IncidentStatus
		to   IncidentStatus
	}{
		{name: "skip validation", from: StatusSubmitted, to: StatusTriaged},
		{name: "skip assignment", from: StatusTriaged, to: StatusAccepted},
		{name: "execute before diagnosis", from: StatusAccepted, to: StatusExecuting},
		{name: "close before review", from: StatusExecuting, to: StatusClosed},
		{name: "withdraw accepted", from: StatusAccepted, to: StatusWithdrawn},
		{name: "withdraw confirmed", from: StatusConfirmed, to: StatusWithdrawn},
		{name: "withdraw executing", from: StatusExecuting, to: StatusWithdrawn},
		{name: "closed to accepted", from: StatusClosed, to: StatusAccepted},
		{name: "withdrawn reopen", from: StatusWithdrawn, to: StatusReopened},
		{name: "self transition", from: StatusSubmitted, to: StatusSubmitted},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if CanTransition(testCase.from, testCase.to) {
				t.Fatalf("transition %s -> %s should be rejected", testCase.from, testCase.to)
			}
			err := RequireTransition("incident-2", testCase.from, testCase.to)
			if !errors.Is(err, ErrInvalidState) {
				t.Fatalf("RequireTransition() error = %v, want ErrInvalidState", err)
			}
			var stateError *StateError
			if !errors.As(err, &stateError) {
				t.Fatalf("error type = %T, want *StateError", err)
			}
			if stateError.IncidentID != "incident-2" || stateError.From != testCase.from || stateError.To != testCase.to {
				t.Fatalf("StateError = %#v", stateError)
			}
		})
	}
}

func TestTransitionRejectsUnknownStatus(t *testing.T) {
	t.Parallel()
	err := RequireTransition("incident-3", "mystery", StatusValidated)
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown source error = %v, want validation", err)
	}
	err = RequireTransition("incident-3", StatusSubmitted, "mystery")
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("unknown target error = %v, want validation", err)
	}
}
