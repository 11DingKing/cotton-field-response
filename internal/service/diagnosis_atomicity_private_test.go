package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/database"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type diagnosisAtomicityClock struct{ now time.Time }

func (c diagnosisAtomicityClock) Now() time.Time { return c.now }

func TestDiagnosisFailureRollsBackEveryRelatedRecord(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "diagnosis.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := repository.New(db)
	clock := diagnosisAtomicityClock{now: time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC)}
	svc := New(store, Options{Clock: clock, ConsultationCapacity: 2})
	seed, err := svc.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var farmer, technician, expert domain.User
	if err := store.Read(ctx, func(q *repository.Queries) error {
		var readErr error
		if farmer, readErr = q.UserByID(ctx, seed.FarmerID); readErr != nil {
			return readErr
		}
		if technician, readErr = q.UserByID(ctx, seed.TechID); readErr != nil {
			return readErr
		}
		expert, readErr = q.UserByID(ctx, seed.ExpertID)
		return readErr
	}); err != nil {
		t.Fatal(err)
	}
	submitted, err := svc.SubmitIncident(ctx, farmer, SubmitIncidentInput{FieldID: seed.FieldID,
		CropBatchID: seed.CropBatchID, Symptom: "棉株叶面出现大面积坏死斑并持续扩展", Severity: 4,
		IdempotencyKey: "diagnosis-atomicity", Media: []domain.Media{{ObjectKey: "photos/diagnosis.jpg",
			ContentType: "image/jpeg", Checksum: "diagnosis-checksum", CapturedAt: clock.now.Add(-time.Minute)}}})
	if err != nil {
		t.Fatal(err)
	}
	validated, err := svc.Transition(ctx, technician, submitted.Incident.ID, domain.StatusValidated, 1)
	if err != nil {
		t.Fatal(err)
	}
	triaged, err := svc.Transition(ctx, technician, validated.ID, domain.StatusTriaged, validated.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AssignExpert(ctx, technician, AssignInput{IncidentID: triaged.ID, ExpertID: expert.ID,
		SlotStart: clock.now.Add(2 * time.Hour), Duration: 30 * time.Minute, ExpectedVersion: triaged.Version}); err != nil {
		t.Fatal(err)
	}
	accepted, err := svc.AcceptAssignment(ctx, expert, triaged.ID, triaged.Version+1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_diagnosis_reminder BEFORE INSERT ON outbox_jobs
		WHEN NEW.kind='followup.reminder' BEGIN SELECT RAISE(ABORT, 'outbox unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	_, _, err = svc.RecordDiagnosis(ctx, expert, DiagnosisInput{IncidentID: accepted.ID,
		Diagnosis: "疑似黄萎病进入快速扩散阶段", Instruction: "隔离病株并按分区方案完成药剂处理",
		SafetyNote: "佩戴防护装备", ReviewAfter: 48 * time.Hour, ExpectedVersion: accepted.Version})
	if err == nil {
		t.Fatal("RecordDiagnosis() succeeded while reminder persistence failed")
	}
	var incident domain.Incident
	var planCount, followupCount, diagnosisAuditCount int
	if err := store.Read(ctx, func(q *repository.Queries) error {
		var readErr error
		incident, readErr = q.IncidentByID(ctx, accepted.ID)
		return readErr
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM treatment_plans WHERE incident_id=?", accepted.ID).Scan(&planCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM followups WHERE incident_id=?", accepted.ID).Scan(&followupCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_events WHERE object_id=? AND action='diagnosis.record'", accepted.ID).Scan(&diagnosisAuditCount); err != nil {
		t.Fatal(err)
	}
	if incident.Status != domain.StatusAccepted || incident.Diagnosis != "" || incident.Version != accepted.Version {
		t.Fatalf("failed diagnosis changed incident: %#v", incident)
	}
	if planCount != 0 || followupCount != 0 || diagnosisAuditCount != 0 {
		t.Fatalf("failed diagnosis left plan/followup/audit = %d/%d/%d", planCount, followupCount, diagnosisAuditCount)
	}
}
