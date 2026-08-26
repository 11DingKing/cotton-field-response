package domain

type Action string

const (
	ActionSubmit   Action = "incident.submit"
	ActionView     Action = "incident.view"
	ActionValidate Action = "incident.validate"
	ActionTriage   Action = "incident.triage"
	ActionAssign   Action = "incident.assign"
	ActionAccept   Action = "incident.accept"
	ActionConsult  Action = "incident.consult"
	ActionDiagnose Action = "incident.diagnose"
	ActionExecute  Action = "incident.execute"
	ActionReview   Action = "incident.review"
	ActionClose    Action = "incident.close"
	ActionWithdraw Action = "incident.withdraw"
	ActionReopen   Action = "incident.reopen"
	ActionAudit    Action = "audit.view"
)

var roleActions = map[Role]map[Action]bool{
	RoleFarmer: {
		ActionSubmit: true, ActionView: true, ActionExecute: true,
		ActionWithdraw: true,
	},
	RoleTechnician: {
		ActionView: true, ActionValidate: true, ActionTriage: true,
		ActionAssign: true, ActionExecute: true, ActionReview: true,
	},
	RoleExpert: {
		ActionView: true, ActionAccept: true, ActionConsult: true,
		ActionDiagnose: true, ActionReview: true,
	},
	RoleManager: {
		ActionView: true, ActionValidate: true, ActionTriage: true,
		ActionAssign: true, ActionConsult: true, ActionReview: true,
		ActionClose: true, ActionReopen: true, ActionAudit: true,
	},
}

func Can(role Role, action Action) bool {
	return roleActions[role][action]
}

func Require(actor User, action Action, regionID string) error {
	if !actor.Active {
		return ErrForbidden
	}
	if !actor.Role.Valid() || !Can(actor.Role, action) {
		return ErrForbidden
	}
	if actor.RegionID != regionID {
		return ErrForbidden
	}
	return nil
}

func CanViewField(actor User, field Field) bool {
	if !actor.Active || actor.RegionID != field.RegionID {
		return false
	}
	if actor.Role == RoleFarmer {
		return field.FarmerID == actor.ID
	}
	return Can(actor.Role, ActionView)
}

func CanWithdraw(actor User, incident Incident) bool {
	if actor.Role != RoleFarmer || actor.ID != incident.ReporterID {
		return false
	}
	if actor.RegionID != incident.RegionID {
		return false
	}
	return incident.Status == StatusSubmitted || incident.Status == StatusValidated ||
		incident.Status == StatusTriaged || incident.Status == StatusAssigned
}
