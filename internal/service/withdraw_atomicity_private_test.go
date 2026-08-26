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

func TestWithdrawFailureDoesNotLeaveStateOrSlotSplit(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "withdraw.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	store := repository.New(db)
	svc := New(store, Options{Clock: &fixedClock{value: time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC)}})
	seed, err := svc.Bootstrap(ctx)
	if err != nil { t.Fatal(err) }
	var farmer, tech, expert domain.User
	if err := store.Read(ctx, func(q *repository.Queries) error {
		var e error
		farmer, e = q.UserByID(ctx, seed.FarmerID); if e != nil { return e }
		tech, e = q.UserByID(ctx, seed.TechID); if e != nil { return e }
		expert, e = q.UserByID(ctx, seed.ExpertID); return e
	}); err != nil { t.Fatal(err) }
	submitted, err := svc.SubmitIncident(ctx, farmer, SubmitIncidentInput{FieldID: seed.FieldID, CropBatchID: seed.CropBatchID,
		Symptom: "棉株叶片出现连续黄斑并伴有明显卷曲", Severity: 3, IdempotencyKey: "withdraw-private",
		Media: []domain.Media{{ObjectKey:"photos/withdraw.jpg",ContentType:"image/jpeg",Checksum:"withdraw-sum",CapturedAt:time.Date(2026,8,26,7,59,0,0,time.UTC)}}})
	if err != nil { t.Fatal(err) }
	validated, err := svc.Transition(ctx, tech, submitted.Incident.ID, domain.StatusValidated, 1); if err != nil { t.Fatal(err) }
	triaged, err := svc.Transition(ctx, tech, validated.ID, domain.StatusTriaged, validated.Version); if err != nil { t.Fatal(err) }
	assigned, err := svc.AssignExpert(ctx, tech, AssignInput{IncidentID:triaged.ID,ExpertID:expert.ID,SlotStart:time.Date(2026,8,26,9,0,0,0,time.UTC),Duration:30*time.Minute,ExpectedVersion:triaged.Version}); if err != nil { t.Fatal(err) }
	if assigned.ID == "" { t.Fatal("assignment missing") }
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER reject_release BEFORE DELETE ON assignment_slots BEGIN SELECT RAISE(ABORT, 'release unavailable'); END`); err != nil { t.Fatal(err) }
	_, err = svc.Withdraw(ctx, farmer, submitted.Incident.ID, triaged.Version+1)
	if err == nil { t.Fatal("Withdraw() succeeded while slot release failed") }
	var incident domain.Incident
	if err := store.Read(ctx, func(q *repository.Queries) error { var e error; incident,e=q.IncidentByID(ctx,submitted.Incident.ID); return e }); err != nil { t.Fatal(err) }
	if incident.Status != domain.StatusAssigned { t.Fatalf("withdraw failure changed status: %s", incident.Status) }
	var slots int
	if err := db.QueryRowContext(ctx,"SELECT COUNT(*) FROM assignment_slots WHERE assignment_id=?",assigned.ID).Scan(&slots); err != nil { t.Fatal(err) }
	if slots == 0 { t.Fatal("withdraw failure released expert slots") }
}
