package repository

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
)

type fixture struct {
	store  *Store
	close  func()
	now    time.Time
	region domain.Region
	farmer domain.User
	expert domain.User
	field  domain.Field
	batch  domain.CropBatch
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "repository.db"))
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{store: New(db), close: func() { db.Close() },
		now: time.Date(2026, 8, 26, 8, 0, 0, 0, time.UTC)}
	f.region = domain.Region{ID: "region", Name: "棉区", Timezone: "Asia/Shanghai", Active: true, CreatedAt: f.now}
	f.farmer = domain.User{ID: "farmer", RegionID: f.region.ID, Name: "棉农", Email: "farmer@example.test",
		PasswordHash: "hash", Role: domain.RoleFarmer, Active: true, CreatedAt: f.now}
	f.expert = domain.User{ID: "expert", RegionID: f.region.ID, Name: "专家", Email: "expert@example.test",
		PasswordHash: "hash", Role: domain.RoleExpert, Active: true, CreatedAt: f.now}
	f.field = domain.Field{ID: "field", RegionID: f.region.ID, FarmerID: f.farmer.ID, Name: "一号田",
		AreaMu: 20, Latitude: 41, Longitude: 85, Active: true, CreatedAt: f.now}
	f.batch = domain.CropBatch{ID: "batch", FieldID: f.field.ID, Variety: "新陆中88", Season: "2026",
		PlantedAt: f.now.Add(-90 * 24 * time.Hour), CreatedAt: f.now}
	err = f.store.WithinTx(ctx, func(q *Queries) error {
		if err := q.CreateRegion(ctx, f.region); err != nil {
			return err
		}
		if err := q.CreateUser(ctx, f.farmer); err != nil {
			return err
		}
		if err := q.CreateUser(ctx, f.expert); err != nil {
			return err
		}
		if err := q.CreateField(ctx, f.field); err != nil {
			return err
		}
		return q.CreateCropBatch(ctx, f.batch)
	})
	if err != nil {
		f.close()
		t.Fatal(err)
	}
	return f
}

func (f fixture) incident(id string) domain.Incident {
	return domain.Incident{ID: id, RegionID: f.region.ID, FieldID: f.field.ID, CropBatchID: f.batch.ID,
		ReporterID: f.farmer.ID, Status: domain.StatusSubmitted, Severity: 3,
		Symptom: "棉株叶片出现连续黄斑并伴有卷曲", Version: 1, SubmittedAt: f.now, UpdatedAt: f.now}
}

func TestWithinTxCommitsAllWrites(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	incident := f.incident("incident-commit")
	err := f.store.WithinTx(context.Background(), func(q *Queries) error {
		if err := q.CreateIncident(context.Background(), incident); err != nil {
			return err
		}
		return q.CreateMedia(context.Background(), domain.Media{ID: "media", IncidentID: incident.ID,
			UploaderID: f.farmer.ID, ObjectKey: "field/photo.jpg", ContentType: "image/jpeg",
			Checksum: "sum", CapturedAt: f.now, CreatedAt: f.now})
	})
	if err != nil {
		t.Fatal(err)
	}
	var found domain.Incident
	err = f.store.Read(context.Background(), func(q *Queries) error {
		var err error
		found, err = q.IncidentByID(context.Background(), incident.ID)
		return err
	})
	if err != nil || found.ID != incident.ID {
		t.Fatalf("committed incident = %#v, err=%v", found, err)
	}
}

func TestWithinTxRollsBackEarlierWrites(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	incident := f.incident("incident-rollback")
	want := errors.New("audit unavailable")
	err := f.store.WithinTx(context.Background(), func(q *Queries) error {
		if err := q.CreateIncident(context.Background(), incident); err != nil {
			return err
		}
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("transaction error = %v", err)
	}
	err = f.store.Read(context.Background(), func(q *Queries) error {
		_, err := q.IncidentByID(context.Background(), incident.ID)
		return err
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("rolled back incident lookup = %v", err)
	}
}

func TestOpenIncidentUniqueConstraint(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	first := f.incident("incident-first")
	second := f.incident("incident-second")
	if err := f.store.WithinTx(context.Background(), func(q *Queries) error { return q.CreateIncident(context.Background(), first) }); err != nil {
		t.Fatal(err)
	}
	err := f.store.WithinTx(context.Background(), func(q *Queries) error { return q.CreateIncident(context.Background(), second) })
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second open incident error = %v", err)
	}
}

func TestOptimisticVersionRejectsStaleUpdate(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	incident := f.incident("incident-version")
	if err := f.store.WithinTx(context.Background(), func(q *Queries) error { return q.CreateIncident(context.Background(), incident) }); err != nil {
		t.Fatal(err)
	}
	if err := f.store.WithinTx(context.Background(), func(q *Queries) error {
		return q.UpdateIncidentState(context.Background(), incident.ID, domain.StatusSubmitted,
			domain.StatusValidated, 1, f.now.Add(time.Minute).Format(time.RFC3339Nano))
	}); err != nil {
		t.Fatal(err)
	}
	err := f.store.WithinTx(context.Background(), func(q *Queries) error {
		return q.UpdateIncidentState(context.Background(), incident.ID, domain.StatusSubmitted,
			domain.StatusWithdrawn, 1, f.now.Add(2*time.Minute).Format(time.RFC3339Nano))
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("stale update error = %v", err)
	}
}

func TestConcurrentVersionUpdateHasSingleWinner(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	incident := f.incident("incident-race")
	if err := f.store.WithinTx(context.Background(), func(q *Queries) error { return q.CreateIncident(context.Background(), incident) }); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for _, target := range []domain.IncidentStatus{domain.StatusValidated, domain.StatusWithdrawn} {
		wait.Add(1)
		go func(target domain.IncidentStatus) {
			defer wait.Done()
			<-start
			results <- f.store.WithinTx(context.Background(), func(q *Queries) error {
				return q.UpdateIncidentState(context.Background(), incident.ID, domain.StatusSubmitted,
					target, 1, f.now.Add(time.Minute).Format(time.RFC3339Nano))
			})
		}(target)
	}
	close(start)
	wait.Wait()
	close(results)
	var succeeded, conflicted int
	for err := range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, domain.ErrConflict):
			conflicted++
		default:
			t.Errorf("unexpected update error = %v", err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("success/conflict = %d/%d", succeeded, conflicted)
	}
}

func TestExpertSlotUniqueConstraint(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	first := f.incident("incident-slot-one")
	if err := f.store.WithinTx(context.Background(), func(q *Queries) error { return q.CreateIncident(context.Background(), first) }); err != nil {
		t.Fatal(err)
	}
	if err := f.store.WithinTx(context.Background(), func(q *Queries) error {
		return q.CreateAssignment(context.Background(), domain.Assignment{ID: "assignment-one", IncidentID: first.ID,
			ExpertID: f.expert.ID, SlotStart: f.now.Add(time.Hour), SlotEnd: f.now.Add(2 * time.Hour),
			Status: domain.AssignmentReserved, CreatedAt: f.now})
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.WithinTx(context.Background(), func(q *Queries) error {
		return q.UpdateIncidentState(context.Background(), first.ID, domain.StatusSubmitted,
			domain.StatusWithdrawn, 1, f.now.Format(time.RFC3339Nano))
	}); err != nil {
		t.Fatal(err)
	}
	second := f.incident("incident-slot-two")
	if err := f.store.WithinTx(context.Background(), func(q *Queries) error { return q.CreateIncident(context.Background(), second) }); err != nil {
		t.Fatal(err)
	}
	err := f.store.WithinTx(context.Background(), func(q *Queries) error {
		return q.CreateAssignment(context.Background(), domain.Assignment{ID: "assignment-two", IncidentID: second.ID,
			ExpertID: f.expert.ID, SlotStart: f.now.Add(time.Hour), SlotEnd: f.now.Add(2 * time.Hour),
			Status: domain.AssignmentReserved, CreatedAt: f.now})
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate expert slot error = %v", err)
	}
}

func TestIdempotencyKeyIncludesMethodPathAndUser(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	ctx := context.Background()
	base := IdempotencyRecord{ID: "idem-one", UserID: f.farmer.ID, Method: "POST", Path: "/v1/incidents",
		Key: "key", RequestHash: "hash", ExpiresAt: f.now.Add(time.Hour), CreatedAt: f.now}
	if err := f.store.WithinTx(ctx, func(q *Queries) error { return q.ReserveIdempotency(ctx, base) }); err != nil {
		t.Fatal(err)
	}
	method := base
	method.ID = "idem-method"
	method.Method = "PUT"
	path := base
	path.ID = "idem-path"
	path.Path = "/v1/other"
	for _, record := range []IdempotencyRecord{method, path} {
		if err := f.store.WithinTx(ctx, func(q *Queries) error { return q.ReserveIdempotency(ctx, record) }); err != nil {
			t.Fatalf("distinct idempotency scope rejected: %v", err)
		}
	}
	duplicate := base
	duplicate.ID = "idem-duplicate"
	err := f.store.WithinTx(ctx, func(q *Queries) error { return q.ReserveIdempotency(ctx, duplicate) })
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate idempotency error = %v", err)
	}
}

func TestIdempotencyCompletionCanOnlyHappenOnce(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	ctx := context.Background()
	record := IdempotencyRecord{ID: "idem", UserID: f.farmer.ID, Method: "POST", Path: "/v1/incidents",
		Key: "key", RequestHash: "hash", ExpiresAt: f.now.Add(time.Hour), CreatedAt: f.now}
	if err := f.store.WithinTx(ctx, func(q *Queries) error { return q.ReserveIdempotency(ctx, record) }); err != nil {
		t.Fatal(err)
	}
	if err := f.store.WithinTx(ctx, func(q *Queries) error { return q.CompleteIdempotency(ctx, record.ID, 201, `{"id":"one"}`) }); err != nil {
		t.Fatal(err)
	}
	err := f.store.WithinTx(ctx, func(q *Queries) error { return q.CompleteIdempotency(ctx, record.ID, 200, `{"id":"two"}`) })
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second completion error = %v", err)
	}
	var found IdempotencyRecord
	if err := f.store.Read(ctx, func(q *Queries) error {
		var err error
		found, err = q.Idempotency(ctx, f.farmer.ID, record.Method, record.Path, record.Key)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if found.ResponseCode != 201 || found.ResponseBody != `{"id":"one"}` {
		t.Fatalf("idempotency result = %#v", found)
	}
}

func TestJobLeaseRetryAndCompletion(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	ctx := context.Background()
	job := domain.OutboxJob{ID: "job", RegionID: f.region.ID, Kind: "notify", AggregateID: "incident",
		Payload: `{}`, Status: domain.JobPending, MaxAttempts: 3, RunAfter: f.now, CreatedAt: f.now, UpdatedAt: f.now}
	if err := f.store.WithinTx(ctx, func(q *Queries) error { return q.CreateJob(ctx, job) }); err != nil {
		t.Fatal(err)
	}
	var leased domain.OutboxJob
	if err := f.store.WithinTx(ctx, func(q *Queries) error {
		var err error
		leased, err = q.LeaseJob(ctx, f.now, time.Minute)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if leased.Attempts != 1 || leased.Status != domain.JobRunning || leased.LeaseUntil == nil {
		t.Fatalf("leased job = %#v", leased)
	}
	if err := f.store.WithinTx(ctx, func(q *Queries) error { return q.FailJob(ctx, leased, "temporary", f.now.Add(time.Minute)) }); err != nil {
		t.Fatal(err)
	}
	if err := f.store.WithinTx(ctx, func(q *Queries) error {
		var err error
		leased, err = q.LeaseJob(ctx, f.now.Add(2*time.Minute), time.Minute)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if leased.Attempts != 2 {
		t.Fatalf("second lease attempts = %d", leased.Attempts)
	}
	if err := f.store.WithinTx(ctx, func(q *Queries) error { return q.CompleteJob(ctx, leased.ID, f.now.Add(2*time.Minute)) }); err != nil {
		t.Fatal(err)
	}
	counts := map[domain.JobStatus]int{}
	if err := f.store.Read(ctx, func(q *Queries) error {
		var err error
		counts, err = q.JobCounts(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if counts[domain.JobSucceeded] != 1 {
		t.Fatalf("job counts = %#v", counts)
	}
}

func TestCanceledTransactionDoesNotCommit(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := f.store.WithinTx(ctx, func(q *Queries) error {
		return q.CreateIncident(ctx, f.incident("incident-canceled"))
	})
	if err == nil {
		t.Fatal("canceled transaction succeeded")
	}
}

func TestListIncidentsUsesSameFiltersForCountAndItems(t *testing.T) {
	f := newFixture(t)
	defer f.close()
	ctx := context.Background()
	for index := 0; index < 4; index++ {
		incident := f.incident(fmt.Sprintf("incident-%d", index))
		incident.CropBatchID = fmt.Sprintf("batch-%d", index)
		batch := f.batch
		batch.ID = incident.CropBatchID
		batch.Season = fmt.Sprintf("2026-%d", index)
		if err := f.store.WithinTx(ctx, func(q *Queries) error {
			if err := q.CreateCropBatch(ctx, batch); err != nil {
				return err
			}
			if err := q.CreateIncident(ctx, incident); err != nil {
				return err
			}
			if index%2 == 0 {
				return q.UpdateIncidentState(ctx, incident.ID, domain.StatusSubmitted, domain.StatusValidated,
					1, f.now.Add(time.Duration(index)*time.Minute).Format(time.RFC3339Nano))
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var items []domain.Incident
	var total int
	if err := f.store.Read(ctx, func(q *Queries) error {
		var err error
		items, total, err = q.ListIncidents(ctx, IncidentFilter{RegionID: f.region.ID,
			Status: domain.StatusValidated, Limit: 10})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || total != 2 {
		t.Fatalf("items/total = %d/%d", len(items), total)
	}
}
