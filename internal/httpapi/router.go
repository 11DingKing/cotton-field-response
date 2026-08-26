package httpapi

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/database"
	"github.com/11DingKing/cotton-field-response/internal/service"
)

type API struct {
	service *service.Service
	db      *sql.DB
	logger  *slog.Logger
	mux     *http.ServeMux
}

func New(svc *service.Service, db *sql.DB, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	api := &API{service: svc, db: db, logger: logger, mux: http.NewServeMux()}
	api.routes()
	var handler http.Handler = api.mux
	handler = recovery(logger, handler)
	handler = logging(logger, handler)
	handler = withRequestID(handler)
	return handler
}

func (a *API) routes() {
	a.mux.HandleFunc("GET /healthz", a.health)
	a.mux.HandleFunc("GET /readyz", a.ready)
	a.mux.HandleFunc("POST /v1/login", a.login)
	a.mux.Handle("POST /v1/logout", a.auth(http.HandlerFunc(a.logout)))
	a.mux.Handle("GET /v1/me", a.auth(http.HandlerFunc(a.me)))
	a.mux.Handle("POST /v1/incidents", a.auth(http.HandlerFunc(a.submitIncident)))
	a.mux.Handle("GET /v1/incidents", a.auth(http.HandlerFunc(a.listIncidents)))
	a.mux.Handle("GET /v1/incidents/{id}", a.auth(http.HandlerFunc(a.getIncident)))
	a.mux.Handle("POST /v1/incidents/{id}/transition", a.auth(http.HandlerFunc(a.transitionIncident)))
	a.mux.Handle("POST /v1/incidents/{id}/withdraw", a.auth(http.HandlerFunc(a.withdrawIncident)))
	a.mux.Handle("POST /v1/incidents/{id}/assign", a.auth(http.HandlerFunc(a.assignExpert)))
	a.mux.Handle("POST /v1/incidents/{id}/accept", a.auth(http.HandlerFunc(a.acceptAssignment)))
	a.mux.Handle("POST /v1/incidents/{id}/consultations", a.auth(http.HandlerFunc(a.inviteConsultant)))
	a.mux.Handle("POST /v1/incidents/{id}/consultations/confirm", a.auth(http.HandlerFunc(a.confirmConsultation)))
	a.mux.Handle("POST /v1/incidents/{id}/diagnosis", a.auth(http.HandlerFunc(a.recordDiagnosis)))
	a.mux.Handle("GET /v1/audit", a.auth(http.HandlerFunc(a.listAudit)))
}

func (a *API) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearer(r)
		actor, err := a.service.Authenticate(r.Context(), token)
		if err != nil {
			writeError(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), actorKey{}, actor)
		ctx = context.WithValue(ctx, tokenKey{}, token)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *API) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := database.Ready(ctx, a.db); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
