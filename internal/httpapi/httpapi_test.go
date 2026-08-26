package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/database"
	"github.com/11DingKing/cotton-field-response/internal/repository"
	"github.com/11DingKing/cotton-field-response/internal/service"
)

type apiFixture struct {
	server    *httptest.Server
	service   *service.Service
	bootstrap service.BootstrapResult
	close     func()
}

func newAPIFixture(t *testing.T) apiFixture {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), service.Options{SessionTTL: time.Hour, ConsultationCapacity: 3})
	bootstrap, err := svc.Bootstrap(ctx)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(New(svc, db, logger))
	return apiFixture{server: server, service: svc, bootstrap: bootstrap,
		close: func() { server.Close(); db.Close() }}
}

func (f apiFixture) request(t *testing.T, method, path, token, body string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	request, err := http.NewRequest(method, f.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := f.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return response, data
}

func (f apiFixture) login(t *testing.T, email string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email, "password": "Cotton2026Demo"})
	response, data := f.request(t, http.MethodPost, "/v1/login", "", string(body), nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("login status/body = %d/%s", response.StatusCode, data)
	}
	var result struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Token == "" {
		t.Fatal("login returned empty token")
	}
	return result.Token
}

func TestHealthAndReadiness(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	for _, path := range []string{"/healthz", "/readyz"} {
		response, body := f.request(t, http.MethodGet, path, "", "", nil)
		if response.StatusCode != http.StatusOK {
			t.Errorf("%s status/body = %d/%s", path, response.StatusCode, body)
		}
		if response.Header.Get("X-Request-ID") == "" {
			t.Errorf("%s did not return request id", path)
		}
	}
}

func TestRequestIDIsPreserved(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	response, _ := f.request(t, http.MethodGet, "/healthz", "", "", map[string]string{"X-Request-ID": "external-123"})
	if got := response.Header.Get("X-Request-ID"); got != "external-123" {
		t.Fatalf("request id = %q", got)
	}
}

func TestUnknownRouteReturnsNotFound(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	response, _ := f.request(t, http.MethodGet, "/missing", "", "", nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", response.StatusCode)
	}
}

func TestLoginReturnsStableUnauthorizedError(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	body := `{"email":"farmer@example.test","password":"Wrong2026Pass"}`
	response, data := f.request(t, http.MethodPost, "/v1/login", "", body, nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status/body = %d/%s", response.StatusCode, data)
	}
	var result ErrorResponse
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Error.Code != "unauthorized" || result.Error.RequestID == "" {
		t.Fatalf("error = %#v", result.Error)
	}
}

func TestLoginRejectsUnknownJSONFields(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	body := `{"email":"farmer@example.test","password":"Cotton2026Demo","admin":true}`
	response, data := f.request(t, http.MethodPost, "/v1/login", "", body, nil)
	if response.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status/body = %d/%s", response.StatusCode, data)
	}
	var result ErrorResponse
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Error.Code != "validation_failed" {
		t.Fatalf("error code = %q", result.Error.Code)
	}
}

func TestProtectedRouteRequiresBearerToken(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	response, data := f.request(t, http.MethodGet, "/v1/me", "", "", nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status/body = %d/%s", response.StatusCode, data)
	}
	response, data = f.request(t, http.MethodGet, "/v1/me", "invalid-token", "", nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid token status/body = %d/%s", response.StatusCode, data)
	}
}

func TestMeAndLogoutLifecycle(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	token := f.login(t, "farmer@example.test")
	response, data := f.request(t, http.MethodGet, "/v1/me", token, "", nil)
	if response.StatusCode != http.StatusOK || !bytes.Contains(data, []byte(`"role":"farmer"`)) {
		t.Fatalf("me status/body = %d/%s", response.StatusCode, data)
	}
	response, data = f.request(t, http.MethodPost, "/v1/logout", token, "", nil)
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("logout status/body = %d/%s", response.StatusCode, data)
	}
	response, _ = f.request(t, http.MethodGet, "/v1/me", token, "", nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d", response.StatusCode)
	}
}

func TestIncidentSubmissionAndReplayThroughHTTP(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	token := f.login(t, "farmer@example.test")
	body, _ := json.Marshal(map[string]any{
		"field_id": f.bootstrap.FieldID, "crop_batch_id": f.bootstrap.CropBatchID,
		"symptom": "棉株叶片出现连续黄斑并伴有明显卷曲", "severity": 3,
		"media": []map[string]any{{"object_key": "photos/http.jpg", "content_type": "image/jpeg",
			"checksum": "http-checksum", "captured_at": time.Now().UTC().Add(-time.Minute)}},
	})
	headers := map[string]string{"Idempotency-Key": "http-submit-key"}
	response, first := f.request(t, http.MethodPost, "/v1/incidents", token, string(body), headers)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("submit status/body = %d/%s", response.StatusCode, first)
	}
	response, second := f.request(t, http.MethodPost, "/v1/incidents", token, string(body), headers)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("replay status/body = %d/%s", response.StatusCode, second)
	}
	if !bytes.Contains(second, []byte(`"replay":true`)) {
		t.Fatalf("replay body = %s", second)
	}
}

func TestIncidentSubmissionMapsValidationErrors(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	token := f.login(t, "farmer@example.test")
	body := `{"field_id":"field-demo","crop_batch_id":"batch-demo","symptom":"short","severity":9,"media":[]}`
	response, data := f.request(t, http.MethodPost, "/v1/incidents", token, body,
		map[string]string{"Idempotency-Key": "invalid"})
	if response.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status/body = %d/%s", response.StatusCode, data)
	}
	var result ErrorResponse
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Error.Code != "validation_failed" || !strings.Contains(result.Error.Message, "symptom") {
		t.Fatalf("validation error = %#v", result.Error)
	}
}

func TestTechnicianCannotUseFarmerSubmissionEndpoint(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	token := f.login(t, "tech@example.test")
	body := `{"field_id":"field-demo","crop_batch_id":"batch-demo","symptom":"棉株叶片出现连续黄斑并伴有明显卷曲","severity":3,"media":[{"object_key":"photos/tech.jpg","content_type":"image/jpeg","checksum":"tech","captured_at":"2026-08-26T07:00:00Z"}]}`
	response, data := f.request(t, http.MethodPost, "/v1/incidents", token, body,
		map[string]string{"Idempotency-Key": "tech-submit"})
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status/body = %d/%s", response.StatusCode, data)
	}
}

func TestIncidentListUsesPaginationDefaults(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	token := f.login(t, "tech@example.test")
	response, data := f.request(t, http.MethodGet, "/v1/incidents", token, "", nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status/body = %d/%s", response.StatusCode, data)
	}
	var result struct {
		Items  []json.RawMessage `json:"items"`
		Total  int               `json:"total"`
		Limit  int               `json:"limit"`
		Offset int               `json:"offset"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Limit != 25 || result.Offset != 0 || result.Total != 0 || len(result.Items) != 0 {
		t.Fatalf("list response = %#v", result)
	}
}

func TestWorkflowTransitionRejectsUnauthorizedFarmer(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	farmer := f.login(t, "farmer@example.test")
	body, _ := json.Marshal(map[string]any{
		"field_id": f.bootstrap.FieldID, "crop_batch_id": f.bootstrap.CropBatchID,
		"symptom": "棉株叶片出现连续黄斑并伴有明显卷曲", "severity": 3,
		"media": []map[string]any{{"object_key": "photos/transition.jpg", "content_type": "image/jpeg",
			"checksum": "transition", "captured_at": time.Now().UTC().Add(-time.Minute)}},
	})
	response, data := f.request(t, http.MethodPost, "/v1/incidents", farmer, string(body),
		map[string]string{"Idempotency-Key": "transition-http"})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("submit status/body = %d/%s", response.StatusCode, data)
	}
	var created struct {
		Incident struct {
			ID string `json:"id"`
		} `json:"incident"`
	}
	if err := json.Unmarshal(data, &created); err != nil {
		t.Fatal(err)
	}
	response, data = f.request(t, http.MethodPost, "/v1/incidents/"+created.Incident.ID+"/transition",
		farmer, `{"status":"validated","expected_version":1}`, nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("transition status/body = %d/%s", response.StatusCode, data)
	}
}

func TestWorkflowTransitionThroughTechnicianHTTP(t *testing.T) {
	f := newAPIFixture(t)
	defer f.close()
	farmer := f.login(t, "farmer@example.test")
	technician := f.login(t, "tech@example.test")
	body, _ := json.Marshal(map[string]any{
		"field_id": f.bootstrap.FieldID, "crop_batch_id": f.bootstrap.CropBatchID,
		"symptom": "棉株叶片出现连续黄斑并伴有明显卷曲", "severity": 3,
		"media": []map[string]any{{"object_key": "photos/valid-transition.jpg", "content_type": "image/jpeg",
			"checksum": "valid-transition", "captured_at": time.Now().UTC().Add(-time.Minute)}},
	})
	response, data := f.request(t, http.MethodPost, "/v1/incidents", farmer, string(body),
		map[string]string{"Idempotency-Key": "valid-transition-http"})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("submit status/body = %d/%s", response.StatusCode, data)
	}
	var created struct {
		Incident struct {
			ID string `json:"id"`
		} `json:"incident"`
	}
	if err := json.Unmarshal(data, &created); err != nil {
		t.Fatal(err)
	}
	response, data = f.request(t, http.MethodPost, "/v1/incidents/"+created.Incident.ID+"/transition",
		technician, `{"status":"validated","expected_version":1}`, nil)
	if response.StatusCode != http.StatusOK || !bytes.Contains(data, []byte(`"status":"validated"`)) {
		t.Fatalf("transition status/body = %d/%s", response.StatusCode, data)
	}
}
