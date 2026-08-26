package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
	"github.com/11DingKing/cotton-field-response/internal/service"
)

type mediaInput struct {
	ObjectKey   string    `json:"object_key"`
	ContentType string    `json:"content_type"`
	Checksum    string    `json:"checksum"`
	CapturedAt  time.Time `json:"captured_at"`
}

func (a *API) submitIncident(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FieldID     string       `json:"field_id"`
		CropBatchID string       `json:"crop_batch_id"`
		Symptom     string       `json:"symptom"`
		Severity    int          `json:"severity"`
		Media       []mediaInput `json:"media"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	media := make([]domain.Media, 0, len(body.Media))
	for _, item := range body.Media {
		media = append(media, domain.Media{ObjectKey: item.ObjectKey, ContentType: item.ContentType,
			Checksum: item.Checksum, CapturedAt: item.CapturedAt})
	}
	actor, _ := actorFrom(r.Context())
	result, err := a.service.SubmitIncident(r.Context(), actor, service.SubmitIncidentInput{
		FieldID: body.FieldID, CropBatchID: body.CropBatchID, Symptom: body.Symptom,
		Severity: body.Severity, Media: media, IdempotencyKey: r.Header.Get("Idempotency-Key")})
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	if result.Replay {
		status = http.StatusOK
	}
	writeJSON(w, status, result)
}

func (a *API) getIncident(w http.ResponseWriter, r *http.Request) {
	actor, _ := actorFrom(r.Context())
	incident, err := a.service.GetIncident(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, incident)
}

func (a *API) listIncidents(w http.ResponseWriter, r *http.Request) {
	actor, _ := actorFrom(r.Context())
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	filter := repository.IncidentFilter{Status: domain.IncidentStatus(r.URL.Query().Get("status")),
		FieldID: r.URL.Query().Get("field_id"), Limit: limit, Offset: offset}
	items, total, err := a.service.ListIncidents(r.Context(), actor, filter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": filter.Limit, "offset": filter.Offset})
}
