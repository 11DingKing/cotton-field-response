package domain

import "testing"

func TestRoleValidity(t *testing.T) {
	t.Parallel()
	cases := []struct {
		role  Role
		valid bool
	}{
		{role: RoleFarmer, valid: true},
		{role: RoleTechnician, valid: true},
		{role: RoleExpert, valid: true},
		{role: RoleManager, valid: true},
		{role: "", valid: false},
		{role: "admin", valid: false},
		{role: "Farmer", valid: false},
	}
	for _, testCase := range cases {
		if got := testCase.role.Valid(); got != testCase.valid {
			t.Errorf("role %q Valid() = %v, want %v", testCase.role, got, testCase.valid)
		}
	}
}

func TestRoleActionMatrix(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		role    Role
		action  Action
		allowed bool
	}{
		{name: "farmer submits", role: RoleFarmer, action: ActionSubmit, allowed: true},
		{name: "farmer views", role: RoleFarmer, action: ActionView, allowed: true},
		{name: "farmer executes", role: RoleFarmer, action: ActionExecute, allowed: true},
		{name: "farmer withdraws", role: RoleFarmer, action: ActionWithdraw, allowed: true},
		{name: "farmer cannot validate", role: RoleFarmer, action: ActionValidate, allowed: false},
		{name: "farmer cannot diagnose", role: RoleFarmer, action: ActionDiagnose, allowed: false},
		{name: "technician validates", role: RoleTechnician, action: ActionValidate, allowed: true},
		{name: "technician triages", role: RoleTechnician, action: ActionTriage, allowed: true},
		{name: "technician assigns", role: RoleTechnician, action: ActionAssign, allowed: true},
		{name: "technician reviews", role: RoleTechnician, action: ActionReview, allowed: true},
		{name: "technician cannot accept", role: RoleTechnician, action: ActionAccept, allowed: false},
		{name: "technician cannot audit", role: RoleTechnician, action: ActionAudit, allowed: false},
		{name: "expert accepts", role: RoleExpert, action: ActionAccept, allowed: true},
		{name: "expert consults", role: RoleExpert, action: ActionConsult, allowed: true},
		{name: "expert diagnoses", role: RoleExpert, action: ActionDiagnose, allowed: true},
		{name: "expert reviews", role: RoleExpert, action: ActionReview, allowed: true},
		{name: "expert cannot assign", role: RoleExpert, action: ActionAssign, allowed: false},
		{name: "expert cannot close", role: RoleExpert, action: ActionClose, allowed: false},
		{name: "manager validates", role: RoleManager, action: ActionValidate, allowed: true},
		{name: "manager triages", role: RoleManager, action: ActionTriage, allowed: true},
		{name: "manager assigns", role: RoleManager, action: ActionAssign, allowed: true},
		{name: "manager closes", role: RoleManager, action: ActionClose, allowed: true},
		{name: "manager reopens", role: RoleManager, action: ActionReopen, allowed: true},
		{name: "manager audits", role: RoleManager, action: ActionAudit, allowed: true},
		{name: "manager cannot submit", role: RoleManager, action: ActionSubmit, allowed: false},
		{name: "unknown role rejected", role: "admin", action: ActionAudit, allowed: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := Can(testCase.role, testCase.action); got != testCase.allowed {
				t.Fatalf("Can(%s,%s) = %v, want %v", testCase.role, testCase.action, got, testCase.allowed)
			}
		})
	}
}

func TestRequireEnforcesActiveRoleAndRegion(t *testing.T) {
	t.Parallel()
	active := User{ID: "tech", RegionID: "north", Role: RoleTechnician, Active: true}
	if err := Require(active, ActionValidate, "north"); err != nil {
		t.Fatalf("valid authorization failed: %v", err)
	}
	wrongRegion := active
	wrongRegion.RegionID = "south"
	if err := Require(wrongRegion, ActionValidate, "north"); err != ErrForbidden {
		t.Fatalf("wrong region error = %v", err)
	}
	inactive := active
	inactive.Active = false
	if err := Require(inactive, ActionValidate, "north"); err != ErrForbidden {
		t.Fatalf("inactive user error = %v", err)
	}
	wrongRole := active
	wrongRole.Role = RoleFarmer
	if err := Require(wrongRole, ActionValidate, "north"); err != ErrForbidden {
		t.Fatalf("wrong role error = %v", err)
	}
}

func TestCanViewFieldUsesOwnershipForFarmers(t *testing.T) {
	t.Parallel()
	field := Field{ID: "field", RegionID: "north", FarmerID: "farmer", Active: true}
	cases := []struct {
		name  string
		actor User
		want  bool
	}{
		{name: "owner farmer", actor: User{ID: "farmer", RegionID: "north", Role: RoleFarmer, Active: true}, want: true},
		{name: "other farmer", actor: User{ID: "other", RegionID: "north", Role: RoleFarmer, Active: true}, want: false},
		{name: "regional technician", actor: User{ID: "tech", RegionID: "north", Role: RoleTechnician, Active: true}, want: true},
		{name: "regional expert", actor: User{ID: "expert", RegionID: "north", Role: RoleExpert, Active: true}, want: true},
		{name: "regional manager", actor: User{ID: "manager", RegionID: "north", Role: RoleManager, Active: true}, want: true},
		{name: "foreign technician", actor: User{ID: "tech", RegionID: "south", Role: RoleTechnician, Active: true}, want: false},
		{name: "inactive manager", actor: User{ID: "manager", RegionID: "north", Role: RoleManager, Active: false}, want: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := CanViewField(testCase.actor, field); got != testCase.want {
				t.Fatalf("CanViewField() = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestCanWithdrawRestrictsActorAndStages(t *testing.T) {
	t.Parallel()
	actor := User{ID: "farmer", RegionID: "north", Role: RoleFarmer, Active: true}
	base := Incident{ID: "incident", RegionID: "north", ReporterID: "farmer"}
	allowed := []IncidentStatus{StatusSubmitted, StatusValidated, StatusTriaged, StatusAssigned}
	for _, status := range allowed {
		incident := base
		incident.Status = status
		if !CanWithdraw(actor, incident) {
			t.Errorf("farmer should withdraw status %s", status)
		}
	}
	rejected := []IncidentStatus{StatusAccepted, StatusConfirmed, StatusExecuting, StatusReviewPending,
		StatusClosed, StatusWithdrawn, StatusEscalated, StatusReopened}
	for _, status := range rejected {
		incident := base
		incident.Status = status
		if CanWithdraw(actor, incident) {
			t.Errorf("farmer should not withdraw status %s", status)
		}
	}
	other := actor
	other.ID = "other"
	base.Status = StatusSubmitted
	if CanWithdraw(other, base) {
		t.Error("non-reporter farmer withdrew incident")
	}
	foreign := actor
	foreign.RegionID = "south"
	if CanWithdraw(foreign, base) {
		t.Error("foreign region farmer withdrew incident")
	}
	expert := actor
	expert.Role = RoleExpert
	if CanWithdraw(expert, base) {
		t.Error("expert withdrew farmer incident")
	}
}
