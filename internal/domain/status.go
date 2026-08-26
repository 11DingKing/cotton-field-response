package domain

type IncidentStatus string

const (
	StatusSubmitted     IncidentStatus = "submitted"
	StatusValidated     IncidentStatus = "validated"
	StatusTriaged       IncidentStatus = "triaged"
	StatusAssigned      IncidentStatus = "assigned"
	StatusAccepted      IncidentStatus = "accepted"
	StatusConfirmed     IncidentStatus = "confirmed"
	StatusExecuting     IncidentStatus = "executing"
	StatusReviewPending IncidentStatus = "review_pending"
	StatusClosed        IncidentStatus = "closed"
	StatusWithdrawn     IncidentStatus = "withdrawn"
	StatusEscalated     IncidentStatus = "escalated"
	StatusReopened      IncidentStatus = "reopened"
)

var allowedTransitions = map[IncidentStatus]map[IncidentStatus]bool{
	StatusSubmitted:     {StatusValidated: true, StatusWithdrawn: true, StatusClosed: true},
	StatusValidated:     {StatusTriaged: true, StatusWithdrawn: true},
	StatusTriaged:       {StatusAssigned: true, StatusEscalated: true, StatusWithdrawn: true},
	StatusAssigned:      {StatusAccepted: true, StatusEscalated: true, StatusWithdrawn: true},
	StatusAccepted:      {StatusConfirmed: true, StatusEscalated: true},
	StatusConfirmed:     {StatusExecuting: true, StatusEscalated: true},
	StatusExecuting:     {StatusReviewPending: true, StatusEscalated: true},
	StatusReviewPending: {StatusClosed: true, StatusReopened: true, StatusEscalated: true},
	StatusClosed:        {StatusReopened: true},
	StatusEscalated:     {StatusAssigned: true, StatusAccepted: true},
	StatusReopened:      {StatusAssigned: true, StatusAccepted: true},
}

func (s IncidentStatus) Valid() bool {
	switch s {
	case StatusSubmitted, StatusValidated, StatusTriaged, StatusAssigned,
		StatusAccepted, StatusConfirmed, StatusExecuting, StatusReviewPending,
		StatusClosed, StatusWithdrawn, StatusEscalated, StatusReopened:
		return true
	default:
		return false
	}
}

func (s IncidentStatus) Terminal() bool {
	return s == StatusClosed || s == StatusWithdrawn
}

func CanTransition(from, to IncidentStatus) bool {
	return allowedTransitions[from][to]
}

func RequireTransition(incidentID string, from, to IncidentStatus) error {
	if !from.Valid() {
		return &FieldError{Field: "current_status", Message: "unknown status"}
	}
	if !to.Valid() {
		return &FieldError{Field: "target_status", Message: "unknown status"}
	}
	if !CanTransition(from, to) {
		return &StateError{IncidentID: incidentID, From: from, To: to}
	}
	return nil
}

type AssignmentStatus string

const (
	AssignmentReserved AssignmentStatus = "reserved"
	AssignmentAccepted AssignmentStatus = "accepted"
	AssignmentReleased AssignmentStatus = "released"
	AssignmentExpired  AssignmentStatus = "expired"
)

type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
	JobDead      JobStatus = "dead"
)
