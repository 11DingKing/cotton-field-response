package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/database"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type workerFixture struct {
	store     *repository.Store
	processor *Processor
	regionID  string
	close     func()
}

func newWorkerFixture(t *testing.T) workerFixture {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := repository.New(db)
	region := domain.Region{ID: "region", Name: "棉区", Timezone: "Asia/Shanghai", Active: true,
		CreatedAt: time.Now().UTC()}
	if err := store.WithinTx(ctx, func(q *repository.Queries) error { return q.CreateRegion(ctx, region) }); err != nil {
		db.Close()
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	processor := New(store, logger, time.Millisecond)
	processor.baseBackoff = 0
	return workerFixture{store: store, processor: processor, regionID: region.ID, close: func() { db.Close() }}
}

func (f workerFixture) addJob(t *testing.T, id, kind, payload string, maxAttempts int) {
	t.Helper()
	now := time.Now().UTC().Add(-time.Second)
	job := domain.OutboxJob{ID: id, RegionID: f.regionID, Kind: kind, AggregateID: "aggregate",
		Payload: payload, Status: domain.JobPending, MaxAttempts: maxAttempts,
		RunAfter: now, CreatedAt: now, UpdatedAt: now}
	if err := f.store.WithinTx(context.Background(), func(q *repository.Queries) error {
		return q.CreateJob(context.Background(), job)
	}); err != nil {
		t.Fatal(err)
	}
}

func (f workerFixture) counts(t *testing.T) map[domain.JobStatus]int {
	t.Helper()
	var counts map[domain.JobStatus]int
	if err := f.store.Read(context.Background(), func(q *repository.Queries) error {
		var err error
		counts, err = q.JobCounts(context.Background())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return counts
}

func TestProcessOneCompletesSuccessfulJob(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	f.addJob(t, "job-success", "test.success", `{}`, 3)
	called := 0
	f.processor.Register("test.success", HandlerFunc(func(ctx context.Context, job domain.OutboxJob) error {
		called++
		if job.ID != "job-success" || job.Attempts != 1 || job.Status != domain.JobRunning {
			t.Fatalf("leased job = %#v", job)
		}
		return nil
	}))
	processed, err := f.processor.ProcessOne(context.Background())
	if err != nil {
		t.Fatalf("ProcessOne() error = %v", err)
	}
	if !processed || called != 1 {
		t.Fatalf("processed/called = %v/%d", processed, called)
	}
	counts := f.counts(t)
	if counts[domain.JobSucceeded] != 1 {
		t.Fatalf("job counts = %#v", counts)
	}
}

func TestProcessOneReturnsFalseWhenQueueEmpty(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	processed, err := f.processor.ProcessOne(context.Background())
	if err != nil || processed {
		t.Fatalf("ProcessOne() = %v,%v", processed, err)
	}
}

func TestUnknownHandlerRetriesThenBecomesDead(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	f.addJob(t, "job-unknown", "unknown.kind", `{}`, 2)
	processed, err := f.processor.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("first ProcessOne() = %v,%v", processed, err)
	}
	counts := f.counts(t)
	if counts[domain.JobFailed] != 1 {
		t.Fatalf("first job counts = %#v", counts)
	}
	processed, err = f.processor.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("second ProcessOne() = %v,%v", processed, err)
	}
	counts = f.counts(t)
	if counts[domain.JobDead] != 1 || counts[domain.JobFailed] != 0 {
		t.Fatalf("second job counts = %#v", counts)
	}
}

func TestTransientHandlerFailureCanResume(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	f.addJob(t, "job-resume", "test.resume", `{}`, 4)
	var mu sync.Mutex
	attempts := 0
	f.processor.Register("test.resume", HandlerFunc(func(ctx context.Context, job domain.OutboxJob) error {
		mu.Lock()
		defer mu.Unlock()
		attempts++
		if attempts == 1 {
			return errors.New("temporary notifier outage")
		}
		return nil
	}))
	if processed, err := f.processor.ProcessOne(context.Background()); err != nil || !processed {
		t.Fatalf("first ProcessOne() = %v,%v", processed, err)
	}
	if f.counts(t)[domain.JobFailed] != 1 {
		t.Fatalf("job was not retained for retry")
	}
	if processed, err := f.processor.ProcessOne(context.Background()); err != nil || !processed {
		t.Fatalf("second ProcessOne() = %v,%v", processed, err)
	}
	if f.counts(t)[domain.JobSucceeded] != 1 || attempts != 2 {
		t.Fatalf("job did not resume, counts=%#v attempts=%d", f.counts(t), attempts)
	}
}

func TestCancellationDuringHandlerPersistsRetryState(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	f.addJob(t, "job-cancel", "test.cancel", `{}`, 3)
	ctx, cancel := context.WithCancel(context.Background())
	f.processor.Register("test.cancel", HandlerFunc(func(ctx context.Context, job domain.OutboxJob) error {
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}))
	processed, err := f.processor.ProcessOne(ctx)
	if err != nil || !processed {
		t.Fatalf("ProcessOne() = %v,%v", processed, err)
	}
	counts := f.counts(t)
	if counts[domain.JobFailed] != 1 {
		t.Fatalf("canceled job counts = %#v", counts)
	}
}

func TestAlreadyCanceledContextDoesNotLeaseJob(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	f.addJob(t, "job-not-leased", "test.never", `{}`, 3)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	processed, err := f.processor.ProcessOne(ctx)
	if processed || !errors.Is(err, context.Canceled) {
		t.Fatalf("ProcessOne() = %v,%v", processed, err)
	}
	counts := f.counts(t)
	if counts[domain.JobPending] != 1 {
		t.Fatalf("canceled pre-lease job counts = %#v", counts)
	}
}

func TestRunStopsOnContextCancellation(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- f.processor.Run(ctx) }()
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not stop after cancellation")
	}
}

func TestDecodeNotificationValidatesPayload(t *testing.T) {
	t.Parallel()
	due := time.Date(2026, 8, 27, 8, 0, 0, 0, time.UTC)
	payload, err := DecodeNotification(domain.OutboxJob{Payload: `{"incident_id":"incident","due_at":"2026-08-27T08:00:00Z"}`})
	if err != nil {
		t.Fatal(err)
	}
	if payload.IncidentID != "incident" || !payload.DueAt.Equal(due) {
		t.Fatalf("payload = %#v", payload)
	}
	if _, err := DecodeNotification(domain.OutboxJob{Payload: `{bad`}); err == nil {
		t.Fatal("malformed notification payload succeeded")
	}
	if _, err := DecodeNotification(domain.OutboxJob{Payload: `{}`}); err == nil {
		t.Fatal("empty notification payload succeeded")
	}
}

type recordingNotifier struct {
	recipient string
	message   string
	err       error
}

func (n *recordingNotifier) Send(ctx context.Context, recipient, message string) error {
	n.recipient = recipient
	n.message = message
	return n.err
}

func TestDefaultFollowupHandlerUsesNotifier(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	notifier := &recordingNotifier{}
	RegisterDefaults(f.processor, f.store, notifier)
	f.addJob(t, "job-followup", "followup.reminder",
		`{"incident_id":"incident-123","due_at":"2026-08-27T08:00:00Z"}`, 3)
	processed, err := f.processor.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOne() = %v,%v", processed, err)
	}
	if notifier.recipient != "incident-123" || notifier.message == "" {
		t.Fatalf("notifier call = %q/%q", notifier.recipient, notifier.message)
	}
}

func TestDefaultMediaHandlerValidatesRequiredFields(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	RegisterDefaults(f.processor, f.store, &recordingNotifier{})
	f.addJob(t, "job-media", "media.process",
		`{"media_id":"media","incident_id":"incident","object_key":"photos/a.jpg","checksum":"sum"}`, 3)
	processed, err := f.processor.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOne() = %v,%v", processed, err)
	}
	if f.counts(t)[domain.JobSucceeded] != 1 {
		t.Fatalf("media job counts = %#v", f.counts(t))
	}
}

func TestDefaultMediaHandlerRetriesIncompletePayload(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	RegisterDefaults(f.processor, f.store, &recordingNotifier{})
	f.addJob(t, "job-media-invalid", "media.process", `{"media_id":"media"}`, 3)
	processed, err := f.processor.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOne() = %v,%v", processed, err)
	}
	if f.counts(t)[domain.JobFailed] != 1 {
		t.Fatalf("invalid media job counts = %#v", f.counts(t))
	}
}

func TestSeasonalRiskHandlerPersistsSummary(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	RegisterDefaults(f.processor, f.store, &recordingNotifier{})
	f.addJob(t, "job-risk", "risk.seasonal", `{"season":"2026"}`, 3)
	processed, err := f.processor.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOne() = %v,%v", processed, err)
	}
	var open, severe int
	var generated time.Time
	if err := f.store.Read(context.Background(), func(q *repository.Queries) error {
		var err error
		open, severe, generated, err = q.RiskSummary(context.Background(), f.regionID, "2026")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if open != 0 || severe != 0 || generated.IsZero() {
		t.Fatalf("risk summary = %d/%d/%v", open, severe, generated)
	}
}

func TestSeasonalRiskHandlerRejectsMissingSeason(t *testing.T) {
	f := newWorkerFixture(t)
	defer f.close()
	RegisterDefaults(f.processor, f.store, &recordingNotifier{})
	f.addJob(t, "job-risk-invalid", "risk.seasonal", `{}`, 3)
	processed, err := f.processor.ProcessOne(context.Background())
	if err != nil || !processed {
		t.Fatalf("ProcessOne() = %v,%v", processed, err)
	}
	if f.counts(t)[domain.JobFailed] != 1 {
		t.Fatalf("invalid risk job counts = %#v", f.counts(t))
	}
}
