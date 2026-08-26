package httpapi

import (
	"net/http"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/service"
)

func (a *API) transitionIncident(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status          domain.IncidentStatus `json:"status"`
		ExpectedVersion int64                 `json:"expected_version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	incident, err := a.service.Transition(r.Context(), actor, r.PathValue("id"), body.Status, body.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, incident)
}

func (a *API) withdrawIncident(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedVersion int64 `json:"expected_version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	incident, err := a.service.Withdraw(r.Context(), actor, r.PathValue("id"), body.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, incident)
}

func (a *API) assignExpert(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpertID        string    `json:"expert_id"`
		SlotStart       time.Time `json:"slot_start"`
		DurationMinutes int       `json:"duration_minutes"`
		ExpectedVersion int64     `json:"expected_version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	item, err := a.service.AssignExpert(r.Context(), actor, service.AssignInput{
		IncidentID: r.PathValue("id"), ExpertID: body.ExpertID, SlotStart: body.SlotStart,
		Duration: time.Duration(body.DurationMinutes) * time.Minute, ExpectedVersion: body.ExpectedVersion})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (a *API) acceptAssignment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedVersion int64 `json:"expected_version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	incident, err := a.service.AcceptAssignment(r.Context(), actor, r.PathValue("id"), body.ExpectedVersion)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, incident)
}

func (a *API) inviteConsultant(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpertID string `json:"expert_id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	item, err := a.service.InviteConsultant(r.Context(), actor, r.PathValue("id"), body.ExpertID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (a *API) confirmConsultation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Conclusion string `json:"conclusion"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	if err := a.service.ConfirmConsultation(r.Context(), actor, r.PathValue("id"), body.Conclusion); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) recordDiagnosis(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Diagnosis        string `json:"diagnosis"`
		Instruction      string `json:"instruction"`
		SafetyNote       string `json:"safety_note"`
		ReviewAfterHours int    `json:"review_after_hours"`
		ExpectedVersion  int64  `json:"expected_version"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	actor, _ := actorFrom(r.Context())
	plan, followup, err := a.service.RecordDiagnosis(r.Context(), actor, service.DiagnosisInput{
		IncidentID: r.PathValue("id"), Diagnosis: body.Diagnosis, Instruction: body.Instruction,
		SafetyNote: body.SafetyNote, ReviewAfter: time.Duration(body.ReviewAfterHours) * time.Hour,
		ExpectedVersion: body.ExpectedVersion})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"treatment_plan": plan, "followup": followup})
}

func (a *API) listAudit(w http.ResponseWriter, r *http.Request) {
	actor, _ := actorFrom(r.Context())
	events, err := a.service.ListAudit(r.Context(), actor, r.URL.Query().Get("object_id"), 100)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": events})
}
