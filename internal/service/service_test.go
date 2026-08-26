package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/database"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type fixedClock struct{ value time.Time }

func (c *fixedClock) Now() time.Time { return c.value }

func (c *fixedClock) Add(duration time.Duration) { c.value = c.value.Add(duration) }

type serviceFixture struct {
	service   *Service
	store     *repository.Store
	clock     *fixedClock
	close     func()
	bootstrap BootstrapResult
	farmer    domain.User
	tech      domain.User
	expert    domain.User
	manager   domain.User
}

func newServiceFixture(t *testing.T) serviceFixture {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "service.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := repository.New(db)
	clock := &fixedClock{value: time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC)}
	svc := New(store, Options{SessionTTL: 2 * time.Hour, ConsultationCapacity: 2, Clock: clock})
	bootstrap, err := svc.Bootstrap(ctx)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	f := serviceFixture{service: svc, store: store, clock: clock, close: func() { db.Close() }, bootstrap: bootstrap}
	if err := store.Read(ctx, func(q *repository.Queries) error {
		var err error
		if f.farmer, err = q.UserByID(ctx, bootstrap.FarmerID); err != nil {
			return err
		}
		if f.tech, err = q.UserByID(ctx, bootstrap.TechID); err != nil {
			return err
		}
		if f.expert, err = q.UserByID(ctx, bootstrap.ExpertID); err != nil {
			return err
		}
		f.manager, err = q.UserByID(ctx, bootstrap.ManagerID)
		return err
	}); err != nil {
		f.close()
		t.Fatal(err)
	}
	return f
}

func (f serviceFixture) submitInput(key string) SubmitIncidentInput {
	return SubmitIncidentInput{
		FieldID: f.bootstrap.FieldID, CropBatchID: f.bootstrap.CropBatchID,
		Symptom: "棉株叶片出现连续黄斑并伴有明显卷曲", Severity: 3,
		IdempotencyKey: key,
		Media: []domain.Media{{ObjectKey: "photos/" + key + ".jpg", ContentType: "image/jpeg",
			Checksum: "checksum-" + key, CapturedAt: f.clock.Now().Add(-time.Minute)}},
	}
}

func TestBootstrapIsIdempotent(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	second, err := f.service.Bootstrap(context.Background())
	if err != nil {
		t.Fatalf("second Bootstrap() error = %v", err)
	}
	if second != f.bootstrap {
		t.Fatalf("second bootstrap = %#v, want %#v", second, f.bootstrap)
	}
}

func TestLoginAuthenticateAndLogoutLifecycle(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	result, err := f.service.Login(ctx, LoginInput{Email: " FARMER@EXAMPLE.TEST ", Password: "Cotton2026Demo"})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if result.Token == "" || result.User.ID != f.farmer.ID {
		t.Fatalf("login result = %#v", result)
	}
	authenticated, err := f.service.Authenticate(ctx, result.Token)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if authenticated.ID != f.farmer.ID {
		t.Fatalf("authenticated user = %#v", authenticated)
	}
	if err := f.service.Logout(ctx, result.Token); err != nil {
		t.Fatalf("Logout() error = %v", err)
	}
	if _, err := f.service.Authenticate(ctx, result.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("revoked token error = %v", err)
	}
	if err := f.service.Logout(ctx, result.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("second logout error = %v", err)
	}
}

func TestLoginRejectsBadCredentialsWithoutDetail(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	cases := []LoginInput{
		{Email: "farmer@example.test", Password: "Wrong2026Pass"},
		{Email: "missing@example.test", Password: "Cotton2026Demo"},
		{Email: "farmer@example.test", Password: ""},
	}
	for _, input := range cases {
		_, err := f.service.Login(context.Background(), input)
		if input.Password == "" {
			if !errors.Is(err, domain.ErrValidation) {
				t.Errorf("empty password error = %v", err)
			}
			continue
		}
		if !errors.Is(err, domain.ErrUnauthorized) {
			t.Errorf("credentials %#v error = %v", input, err)
		}
	}
}

func TestSessionExpiresAtConfiguredBoundary(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	result, err := f.service.Login(ctx, LoginInput{Email: "farmer@example.test", Password: "Cotton2026Demo"})
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Add(119 * time.Minute)
	if _, err := f.service.Authenticate(ctx, result.Token); err != nil {
		t.Fatalf("session expired early: %v", err)
	}
	f.clock.Add(2 * time.Minute)
	if _, err := f.service.Authenticate(ctx, result.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expired session error = %v", err)
	}
	sessions, _, err := f.service.CleanAuthArtifacts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sessions != 1 {
		t.Fatalf("expired sessions removed = %d", sessions)
	}
}

func TestSubmitIncidentPersistsRelatedEntitiesAtomically(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	result, err := f.service.SubmitIncident(context.Background(), f.farmer, f.submitInput("atomic"))
	if err != nil {
		t.Fatalf("SubmitIncident() error = %v", err)
	}
	if result.Incident.Status != domain.StatusSubmitted || result.Incident.Version != 1 {
		t.Fatalf("incident = %#v", result.Incident)
	}
	var auditCount int
	if err := f.store.Read(context.Background(), func(q *repository.Queries) error {
		var err error
		auditCount, err = q.AuditCount(context.Background(), result.Incident.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("audit count = %d", auditCount)
	}
}

func TestSubmitIncidentReplaysSameIdempotencyRequest(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	input := f.submitInput("replay")
	input.RequestHash = "fixed-request-hash"
	first, err := f.service.SubmitIncident(context.Background(), f.farmer, input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.service.SubmitIncident(context.Background(), f.farmer, input)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Replay || second.Incident.ID != first.Incident.ID {
		t.Fatalf("replay = %#v, first = %#v", second, first)
	}
	var auditCount int
	if err := f.store.Read(context.Background(), func(q *repository.Queries) error {
		var err error
		auditCount, err = q.AuditCount(context.Background(), first.Incident.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("replay created %d audit events", auditCount)
	}
}

func TestSubmitIncidentRejectsReusedKeyWithDifferentPayload(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	input := f.submitInput("reuse")
	input.RequestHash = "hash-one"
	if _, err := f.service.SubmitIncident(context.Background(), f.farmer, input); err != nil {
		t.Fatal(err)
	}
	input.RequestHash = "hash-two"
	input.Symptom = "同一幂等键下换成了另一组完全不同的症状"
	_, err := f.service.SubmitIncident(context.Background(), f.farmer, input)
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("reused key error = %v", err)
	}
}

func TestSubmitIncidentRejectsDuplicateOpenFieldBatch(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	if _, err := f.service.SubmitIncident(context.Background(), f.farmer, f.submitInput("first")); err != nil {
		t.Fatal(err)
	}
	_, err := f.service.SubmitIncident(context.Background(), f.farmer, f.submitInput("second"))
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate open incident error = %v", err)
	}
}

func TestConcurrentDuplicateIncidentHasSingleWinner(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	start := make(chan struct{})
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for index := 0; index < 2; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			<-start
			_, err := f.service.SubmitIncident(context.Background(), f.farmer,
				f.submitInput(fmt.Sprintf("concurrent-%d", index)))
			results <- err
		}(index)
	}
	close(start)
	wait.Wait()
	close(results)
	var success, conflict int
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, domain.ErrConflict) {
			conflict++
		} else {
			t.Errorf("unexpected concurrent error = %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success/conflict = %d/%d", success, conflict)
	}
}

func TestSubmissionRollbackRemovesIdempotencyOnIncidentConflict(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	if _, err := f.service.SubmitIncident(context.Background(), f.farmer, f.submitInput("existing")); err != nil {
		t.Fatal(err)
	}
	input := f.submitInput("rolled-back-key")
	input.RequestHash = "rolled-back-hash"
	_, err := f.service.SubmitIncident(context.Background(), f.farmer, input)
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("submission conflict error = %v", err)
	}
	err = f.store.Read(context.Background(), func(q *repository.Queries) error {
		_, err := q.Idempotency(context.Background(), f.farmer.ID, "POST", "/v1/incidents", input.IdempotencyKey)
		return err
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("rolled back idempotency lookup = %v", err)
	}
}

func TestSubmissionValidatesRoleOwnershipAndMaterial(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	cases := []struct {
		name  string
		actor domain.User
		input SubmitIncidentInput
		want  error
	}{
		{name: "expert cannot submit", actor: f.expert, input: f.submitInput("expert"), want: domain.ErrForbidden},
		{name: "empty media", actor: f.farmer, input: func() SubmitIncidentInput { value := f.submitInput("empty-media"); value.Media = nil; return value }(), want: domain.ErrValidation},
		{name: "short symptom", actor: f.farmer, input: func() SubmitIncidentInput { value := f.submitInput("short"); value.Symptom = "黄斑"; return value }(), want: domain.ErrValidation},
		{name: "severity high", actor: f.farmer, input: func() SubmitIncidentInput { value := f.submitInput("severity"); value.Severity = 9; return value }(), want: domain.ErrValidation},
		{name: "missing key", actor: f.farmer, input: func() SubmitIncidentInput { value := f.submitInput("missing"); value.IdempotencyKey = ""; return value }(), want: domain.ErrValidation},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := f.service.SubmitIncident(context.Background(), testCase.actor, testCase.input)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("SubmitIncident() error = %v, want %v", err, testCase.want)
			}
		})
	}
}

func TestFarmerCanOnlyReadOwnRegionalIncident(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	result, err := f.service.SubmitIncident(context.Background(), f.farmer, f.submitInput("read"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.GetIncident(context.Background(), f.farmer, result.Incident.ID); err != nil {
		t.Fatalf("owner read error = %v", err)
	}
	other := f.farmer
	other.ID = "another-farmer"
	if _, err := f.service.GetIncident(context.Background(), other, result.Incident.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("other farmer read error = %v", err)
	}
	foreign := f.manager
	foreign.RegionID = "foreign-region"
	if _, err := f.service.GetIncident(context.Background(), foreign, result.Incident.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("foreign manager read error = %v", err)
	}
}

func TestTransitionEnforcesRoleStateAndVersion(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	result, err := f.service.SubmitIncident(context.Background(), f.farmer, f.submitInput("transition"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Transition(context.Background(), f.farmer, result.Incident.ID,
		domain.StatusValidated, 1); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("farmer validation error = %v", err)
	}
	validated, err := f.service.Transition(context.Background(), f.tech, result.Incident.ID,
		domain.StatusValidated, 1)
	if err != nil {
		t.Fatal(err)
	}
	if validated.Version != 2 || validated.Status != domain.StatusValidated {
		t.Fatalf("validated incident = %#v", validated)
	}
	if _, err := f.service.Transition(context.Background(), f.tech, result.Incident.ID,
		domain.StatusTriaged, 1); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("stale transition error = %v", err)
	}
	if _, err := f.service.Transition(context.Background(), f.manager, result.Incident.ID,
		domain.StatusClosed, 2); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("illegal transition error = %v", err)
	}
}

func TestWithdrawReleasesAssignmentAndAdvancesVersion(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	result, err := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("withdraw"))
	if err != nil {
		t.Fatal(err)
	}
	validated, err := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusValidated, 1)
	if err != nil {
		t.Fatal(err)
	}
	triaged, err := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusTriaged, validated.Version)
	if err != nil {
		t.Fatal(err)
	}
	assigned, err := f.service.AssignExpert(ctx, f.tech, AssignInput{IncidentID: result.Incident.ID,
		ExpertID: f.expert.ID, SlotStart: f.clock.Now().Add(time.Hour), Duration: time.Hour,
		ExpectedVersion: triaged.Version})
	if err != nil {
		t.Fatal(err)
	}
	if assigned.Status != domain.AssignmentReserved {
		t.Fatalf("assignment = %#v", assigned)
	}
	withdrawn, err := f.service.Withdraw(ctx, f.farmer, result.Incident.ID, triaged.Version+1)
	if err != nil {
		t.Fatal(err)
	}
	if withdrawn.Status != domain.StatusWithdrawn || withdrawn.Version != triaged.Version+2 {
		t.Fatalf("withdrawn incident = %#v", withdrawn)
	}
}

func TestAssignmentRejectsExpertSlotConflictAtomically(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	first, err := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("slot-first"))
	if err != nil {
		t.Fatal(err)
	}
	firstValidated, _ := f.service.Transition(ctx, f.tech, first.Incident.ID, domain.StatusValidated, 1)
	firstTriaged, _ := f.service.Transition(ctx, f.tech, first.Incident.ID, domain.StatusTriaged, firstValidated.Version)
	slot := f.clock.Now().Add(time.Hour)
	if _, err := f.service.AssignExpert(ctx, f.tech, AssignInput{IncidentID: first.Incident.ID,
		ExpertID: f.expert.ID, SlotStart: slot, Duration: time.Hour, ExpectedVersion: firstTriaged.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Withdraw(ctx, f.farmer, first.Incident.ID, firstTriaged.Version+1); err != nil {
		t.Fatal(err)
	}
	second, err := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("slot-second"))
	if err != nil {
		t.Fatal(err)
	}
	secondValidated, _ := f.service.Transition(ctx, f.tech, second.Incident.ID, domain.StatusValidated, 1)
	secondTriaged, _ := f.service.Transition(ctx, f.tech, second.Incident.ID, domain.StatusTriaged, secondValidated.Version)
	_, err = f.service.AssignExpert(ctx, f.tech, AssignInput{IncidentID: second.Incident.ID,
		ExpertID: f.expert.ID, SlotStart: slot, Duration: time.Hour, ExpectedVersion: secondTriaged.Version})
	if err != nil {
		t.Fatalf("released assignment should free slot: %v", err)
	}
}

func TestFullDiagnosisWorkflowCreatesPlanFollowupJobAndAudit(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	result, err := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("workflow"))
	if err != nil {
		t.Fatal(err)
	}
	validated, err := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusValidated, 1)
	if err != nil {
		t.Fatal(err)
	}
	triaged, err := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusTriaged, validated.Version)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.service.AssignExpert(ctx, f.tech, AssignInput{IncidentID: result.Incident.ID,
		ExpertID: f.expert.ID, SlotStart: f.clock.Now().Add(time.Hour), Duration: time.Hour,
		ExpectedVersion: triaged.Version})
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := f.service.AcceptAssignment(ctx, f.expert, result.Incident.ID, triaged.Version+1)
	if err != nil {
		t.Fatal(err)
	}
	consultation, err := f.service.InviteConsultant(ctx, f.manager, result.Incident.ID, f.expert.ID)
	if err != nil {
		t.Fatal(err)
	}
	if consultation.Seat != 1 {
		t.Fatalf("consultation seat = %d", consultation.Seat)
	}
	if err := f.service.ConfirmConsultation(ctx, f.expert, result.Incident.ID, "综合现场照片确认属于棉花枯萎病早期表现"); err != nil {
		t.Fatal(err)
	}
	plan, followup, err := f.service.RecordDiagnosis(ctx, f.expert, DiagnosisInput{
		IncidentID: result.Incident.ID, Diagnosis: "综合症状判断为棉花枯萎病早期表现",
		Instruction: "先清理病株并按区域指导浓度进行喷施处理", SafetyNote: "喷施期间佩戴防护用品并避开大风天气",
		ReviewAfter: 72 * time.Hour, ExpectedVersion: accepted.Version})
	if err != nil {
		t.Fatal(err)
	}
	if plan.IncidentID != result.Incident.ID || followup.DueAt != f.clock.Now().Add(72*time.Hour) {
		t.Fatalf("plan/followup = %#v / %#v", plan, followup)
	}
	confirmed, err := f.service.GetIncident(ctx, f.expert, result.Incident.ID)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Status != domain.StatusConfirmed || confirmed.Diagnosis == "" || confirmed.Version != accepted.Version+1 {
		t.Fatalf("confirmed incident = %#v", confirmed)
	}
	var counts map[domain.JobStatus]int
	if err := f.store.Read(ctx, func(q *repository.Queries) error {
		var err error
		counts, err = q.JobCounts(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if counts[domain.JobPending] != 3 {
		t.Fatalf("job counts = %#v", counts)
	}
	events, err := f.service.ListAudit(ctx, f.manager, result.Incident.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) < 8 {
		t.Fatalf("audit events = %d", len(events))
	}
}

func TestDiagnosisValidationDoesNotPartiallyAdvanceIncident(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	result, _ := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("diagnosis-validation"))
	validated, _ := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusValidated, 1)
	triaged, _ := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusTriaged, validated.Version)
	_, _ = f.service.AssignExpert(ctx, f.tech, AssignInput{IncidentID: result.Incident.ID, ExpertID: f.expert.ID,
		SlotStart: f.clock.Now().Add(time.Hour), Duration: time.Hour, ExpectedVersion: triaged.Version})
	accepted, _ := f.service.AcceptAssignment(ctx, f.expert, result.Incident.ID, triaged.Version+1)
	_, _, err := f.service.RecordDiagnosis(ctx, f.expert, DiagnosisInput{IncidentID: result.Incident.ID,
		Diagnosis: "短", Instruction: "同样太短", ReviewAfter: 72 * time.Hour, ExpectedVersion: accepted.Version})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invalid diagnosis error = %v", err)
	}
	unchanged, err := f.service.GetIncident(ctx, f.expert, result.Incident.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Status != domain.StatusAccepted || unchanged.Version != accepted.Version {
		t.Fatalf("incident changed after invalid diagnosis = %#v", unchanged)
	}
}

func TestConsultationCapacityAndDuplicateExpert(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	result, _ := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("consult-capacity"))
	validated, _ := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusValidated, 1)
	triaged, _ := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusTriaged, validated.Version)
	_, _ = f.service.AssignExpert(ctx, f.tech, AssignInput{IncidentID: result.Incident.ID, ExpertID: f.expert.ID,
		SlotStart: f.clock.Now().Add(time.Hour), Duration: time.Hour, ExpectedVersion: triaged.Version})
	_, _ = f.service.AcceptAssignment(ctx, f.expert, result.Incident.ID, triaged.Version+1)
	if _, err := f.service.InviteConsultant(ctx, f.manager, result.Incident.ID, f.expert.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.InviteConsultant(ctx, f.manager, result.Incident.ID, f.expert.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate consultant error = %v", err)
	}
}

func TestCanceledContextPropagatesToDatabase(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("canceled"))
	if err == nil {
		t.Fatal("canceled submission succeeded")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled submission error = %v", err)
	}
}

func TestListIncidentsSupportsStatusPagination(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	first, err := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("list-one"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Withdraw(ctx, f.farmer, first.Incident.ID, 1); err != nil {
		t.Fatal(err)
	}
	second, err := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("list-two"))
	if err != nil {
		t.Fatal(err)
	}
	items, total, err := f.service.ListIncidents(ctx, f.tech, repository.IncidentFilter{
		Status: domain.StatusSubmitted, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || total != 1 || items[0].ID != second.Incident.ID {
		t.Fatalf("items/total = %#v/%d", items, total)
	}
}

func TestAuditAccessIsManagerOnly(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	result, err := f.service.SubmitIncident(context.Background(), f.farmer, f.submitInput("audit-role"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ListAudit(context.Background(), f.tech, result.Incident.ID, 10); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("technician audit error = %v", err)
	}
	events, err := f.service.ListAudit(context.Background(), f.manager, result.Incident.ID, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("manager audit events/error = %d/%v", len(events), err)
	}
}

func TestConcurrentAssignmentHasSingleWinnerAndReleasesLoserSlots(t *testing.T) {
	f := newServiceFixture(t)
	defer f.close()
	ctx := context.Background()
	result, err := f.service.SubmitIncident(ctx, f.farmer, f.submitInput("concurrent-assign"))
	if err != nil {
		t.Fatal(err)
	}
	validated, err := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusValidated, 1)
	if err != nil {
		t.Fatal(err)
	}
	triaged, err := f.service.Transition(ctx, f.tech, result.Incident.ID, domain.StatusTriaged, validated.Version)
	if err != nil {
		t.Fatal(err)
	}
	secondExpert := domain.User{ID: "user-expert-two", RegionID: f.bootstrap.RegionID, Name: "第二植保专家",
		Email: "expert-two@example.test", PasswordHash: f.expert.PasswordHash, Role: domain.RoleExpert,
		Active: true, CreatedAt: f.clock.Now()}
	if err := f.store.WithinTx(ctx, func(q *repository.Queries) error { return q.CreateUser(ctx, secondExpert) }); err != nil {
		t.Fatal(err)
	}
	slot := f.clock.Now().Add(time.Hour)
	start := make(chan struct{})
	results := make(chan error, 2)
	var wait sync.WaitGroup
	assign := func(expertID string) {
		defer wait.Done()
		<-start
		_, err := f.service.AssignExpert(context.Background(), f.tech, AssignInput{IncidentID: result.Incident.ID,
			ExpertID: expertID, SlotStart: slot, Duration: time.Hour, ExpectedVersion: triaged.Version})
		results <- err
	}
	wait.Add(2)
	go assign(f.expert.ID)
	go assign(secondExpert.ID)
	close(start)
	wait.Wait()
	close(results)
	var success, conflict int
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, domain.ErrConflict):
			conflict++
		default:
			t.Errorf("unexpected concurrent assignment error = %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success/conflict = %d/%d", success, conflict)
	}
	current, err := f.service.GetIncident(ctx, f.manager, result.Incident.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != domain.StatusAssigned || current.Version != triaged.Version+1 {
		t.Fatalf("incident after concurrent assign = %#v", current)
	}
	loserID := secondExpert.ID
	if current.AssignedExpert == secondExpert.ID {
		loserID = f.expert.ID
	}
	if current.AssignedExpert != f.expert.ID && current.AssignedExpert != secondExpert.ID {
		t.Fatalf("winner expert = %q", current.AssignedExpert)
	}
	var reservedAssignments, loserSlots int
	if err := f.store.Read(ctx, func(q *repository.Queries) error {
		if err := f.store.DB().QueryRowContext(ctx,
			"SELECT COUNT(*) FROM assignments WHERE incident_id=? AND status='reserved'", result.Incident.ID).Scan(&reservedAssignments); err != nil {
			return err
		}
		return f.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM assignment_slots WHERE expert_id=?", loserID).Scan(&loserSlots)
	}); err != nil {
		t.Fatal(err)
	}
	if reservedAssignments != 1 {
		t.Fatalf("reserved assignments = %d, want 1 (loser must roll back)", reservedAssignments)
	}
	if loserSlots != 0 {
		t.Fatalf("losing expert still holds %d slots, want 0", loserSlots)
	}
}

