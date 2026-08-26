package database

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/migrate"
)

func TestOpenAppliesAllMigrations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "nested", "cotton.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	version, err := migrate.CurrentVersion(ctx, db)
	if err != nil {
		t.Fatalf("CurrentVersion() error = %v", err)
	}
	if version != migrate.LatestVersion() {
		t.Fatalf("migration version = %d, want %d", version, migrate.LatestVersion())
	}
	tables := []string{
		"regions", "users", "sessions", "fields", "crop_batches", "incidents", "media",
		"assignments", "consultations", "treatment_plans", "followups", "idempotency_keys",
		"outbox_jobs", "audit_events", "schema_migrations",
	}
	for _, table := range tables {
		var found string
		err := db.QueryRowContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&found)
		if err != nil {
			t.Errorf("table %s missing: %v", table, err)
		}
	}
}

func TestOpenIsIdempotentAcrossRestart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cotton.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO regions(id,name,timezone,active,created_at)
VALUES('region-1','北部棉区','Asia/Shanghai',1,?)`, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen error = %v", err)
	}
	defer reopened.Close()
	var name string
	if err := reopened.QueryRowContext(ctx, "SELECT name FROM regions WHERE id='region-1'").Scan(&name); err != nil {
		t.Fatalf("persisted row missing: %v", err)
	}
	if name != "北部棉区" {
		t.Fatalf("name = %q", name)
	}
	var count int
	if err := reopened.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != migrate.LatestVersion() {
		t.Fatalf("migration count = %d", count)
	}
}

func TestForeignKeysAreEnforced(t *testing.T) {
	t.Parallel()
	db, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO users(id,region_id,name,email,password_hash,role,active,created_at)
VALUES('user','missing','name','user@example.test','hash','farmer',1,?)`, time.Now().UTC().Format(time.RFC3339Nano))
	if err == nil {
		t.Fatal("foreign key violation succeeded")
	}
}

func TestReadyReflectsConnectionState(t *testing.T) {
	t.Parallel()
	db, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := Ready(context.Background(), db); err != nil {
		t.Fatalf("Ready() error = %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Ready(context.Background(), db); err == nil {
		t.Fatal("closed database reported ready")
	}
}

func TestOpenHonorsCanceledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "canceled.db"))
	if db != nil {
		db.Close()
	}
	if err == nil {
		t.Fatal("Open() succeeded with canceled context")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Open() error = %v, want context canceled", err)
	}
}

func TestMigrationNameMismatchStopsStartup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "mismatch.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE schema_migrations SET name='wrong' WHERE version=1"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, err = Open(ctx, path)
	if err == nil {
		t.Fatal("migration mismatch was silently accepted")
	}
}

func TestDatabaseSupportsConcurrentReaders(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "concurrent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `INSERT INTO regions(id,name,timezone,active,created_at)
VALUES('region','region','UTC',1,?)`, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	errorsChannel := make(chan error, 16)
	for index := 0; index < 16; index++ {
		go func() {
			var count int
			errorsChannel <- db.QueryRowContext(ctx, "SELECT COUNT(*) FROM regions").Scan(&count)
		}()
	}
	for index := 0; index < 16; index++ {
		if err := <-errorsChannel; err != nil {
			t.Errorf("concurrent read error = %v", err)
		}
	}
}

func TestInMemoryInstancesAreIsolated(t *testing.T) {
	t.Parallel()
	first, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if _, err := first.Exec(`INSERT INTO regions(id,name,timezone,active,created_at)
VALUES('one','one','UTC',1,'2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := second.QueryRow("SELECT COUNT(*) FROM regions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("second in-memory database saw %d rows", count)
	}
}

func TestBusyTimeoutConfigured(t *testing.T) {
	t.Parallel()
	db, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var timeout int
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil {
		t.Fatal(err)
	}
	if timeout != 5000 {
		t.Fatalf("busy_timeout = %d", timeout)
	}
}

func TestJournalModeConfigured(t *testing.T) {
	t.Parallel()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "wal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q", mode)
	}
}

func TestSchemaMigrationTableRejectsDuplicateVersion(t *testing.T) {
	t.Parallel()
	db, err := Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec("INSERT INTO schema_migrations(version,name,applied_at) VALUES(1,'duplicate','now')")
	if err == nil {
		t.Fatal("duplicate migration version succeeded")
	}
	if errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unexpected error classification: %v", err)
	}
}
