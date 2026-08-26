package audit

import (
	"encoding/json"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/identity"
)

type Input struct {
	RegionID   string
	ActorID    string
	ObjectType string
	ObjectID   string
	Action     string
	Result     string
	RequestID  string
	Details    any
	At         time.Time
}

func New(input Input) (domain.AuditEvent, error) {
	payload, err := json.Marshal(input.Details)
	if err != nil {
		return domain.AuditEvent{}, err
	}
	return domain.AuditEvent{
		ID: identity.New("audit"), RegionID: input.RegionID, ActorID: input.ActorID,
		ObjectType: input.ObjectType, ObjectID: input.ObjectID, Action: input.Action,
		Result: input.Result, RequestID: input.RequestID, Details: string(payload), CreatedAt: input.At,
	}, nil
}
