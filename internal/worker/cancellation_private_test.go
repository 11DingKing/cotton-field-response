package worker

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/database"
	"github.com/11DingKing/cotton-field-response/internal/domain"
	"github.com/11DingKing/cotton-field-response/internal/repository"
)

type cancellationProbeNotifier struct {
	started  chan struct{}
	canceled chan struct{}
}

func (n *cancellationProbeNotifier) Send(ctx context.Context, _, _ string) error {
	close(n.started)
	select {
	case <-ctx.Done():
		close(n.canceled)
		return ctx.Err()
	case <-time.After(250 * time.Millisecond):
		return nil
	}
}

func TestShutdownCancelsFollowupDeliveryAndRetainsRetry(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "shutdown.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := repository.New(db)
	now := time.Now().UTC().Add(-time.Second)
	region := domain.Region{ID: "region-private", Name: "私测棉区", Timezone: "Asia/Shanghai", Active: true, CreatedAt: now}
	job := domain.OutboxJob{ID: "followup-private", RegionID: region.ID, Kind: "followup.reminder",
		AggregateID: "incident-private", Payload: `{"incident_id":"incident-private","due_at":"2026-08-30T08:00:00Z"}`,
		Status: domain.JobPending, MaxAttempts: 3, RunAfter: now, CreatedAt: now, UpdatedAt: now}
	if err := store.WithinTx(ctx, func(q *repository.Queries) error {
		if err := q.CreateRegion(ctx, region); err != nil {
			return err
		}
		return q.CreateJob(ctx, job)
	}); err != nil {
		t.Fatal(err)
	}
	notifier := &cancellationProbeNotifier{started: make(chan struct{}), canceled: make(chan struct{})}
	processor := New(store, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Millisecond)
	processor.baseBackoff = 0
	RegisterDefaults(processor, store, notifier)
	runCtx, cancel := context.WithCancel(ctx)
	result := make(chan error, 1)
	go func() {
		processed, processErr := processor.ProcessOne(runCtx)
		if !processed && processErr == nil {
			processErr = context.Canceled
		}
		result <- processErr
	}()
	select {
	case <-notifier.started:
	case <-time.After(time.Second):
		t.Fatal("followup delivery did not start")
	}
	cancel()
	if err := <-result; err != nil {
		t.Fatalf("ProcessOne() error = %v", err)
	}
	select {
	case <-notifier.canceled:
	default:
		t.Fatal("notifier did not observe worker cancellation")
	}
	var counts map[domain.JobStatus]int
	if err := store.Read(ctx, func(q *repository.Queries) error {
		var readErr error
		counts, readErr = q.JobCounts(ctx)
		return readErr
	}); err != nil {
		t.Fatal(err)
	}
	if counts[domain.JobFailed] != 1 || counts[domain.JobSucceeded] != 0 {
		t.Fatalf("canceled followup was not retained for retry: %#v", counts)
	}
}
