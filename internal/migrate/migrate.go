package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"
)

type Migration struct {
	Version int
	Name    string
	SQL     string
}

var migrations = []Migration{
	{Version: 1, Name: "core_schema", SQL: `
CREATE TABLE regions (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    timezone TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)),
    created_at TEXT NOT NULL
);
CREATE TABLE users (
    id TEXT PRIMARY KEY,
    region_id TEXT NOT NULL REFERENCES regions(id),
    name TEXT NOT NULL,
    email TEXT NOT NULL UNIQUE COLLATE NOCASE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK(role IN ('farmer','technician','expert','manager')),
    active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)),
    created_at TEXT NOT NULL
);
CREATE INDEX users_region_role_idx ON users(region_id, role, active);
CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TEXT NOT NULL,
    revoked_at TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX sessions_user_expiry_idx ON sessions(user_id, expires_at);
CREATE TABLE fields (
    id TEXT PRIMARY KEY,
    region_id TEXT NOT NULL REFERENCES regions(id),
    farmer_id TEXT NOT NULL REFERENCES users(id),
    name TEXT NOT NULL,
    area_mu REAL NOT NULL CHECK(area_mu > 0),
    latitude REAL NOT NULL,
    longitude REAL NOT NULL,
    active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)),
    created_at TEXT NOT NULL,
    UNIQUE(region_id, farmer_id, name)
);
CREATE INDEX fields_region_farmer_idx ON fields(region_id, farmer_id, active);
CREATE TABLE crop_batches (
    id TEXT PRIMARY KEY,
    field_id TEXT NOT NULL REFERENCES fields(id),
    variety TEXT NOT NULL,
    season TEXT NOT NULL,
    planted_at TEXT NOT NULL,
    ended_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(field_id, season)
);
CREATE INDEX crop_batches_field_active_idx ON crop_batches(field_id, ended_at);
CREATE TABLE incidents (
    id TEXT PRIMARY KEY,
    region_id TEXT NOT NULL REFERENCES regions(id),
    field_id TEXT NOT NULL REFERENCES fields(id),
    crop_batch_id TEXT NOT NULL REFERENCES crop_batches(id),
    reporter_id TEXT NOT NULL REFERENCES users(id),
    status TEXT NOT NULL,
    severity INTEGER NOT NULL CHECK(severity BETWEEN 1 AND 5),
    symptom TEXT NOT NULL,
    diagnosis TEXT NOT NULL DEFAULT '',
    assigned_expert TEXT REFERENCES users(id),
    version INTEGER NOT NULL DEFAULT 1,
    submitted_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    closed_at TEXT
);
CREATE INDEX incidents_region_status_idx ON incidents(region_id, status, updated_at DESC);
CREATE INDEX incidents_field_batch_idx ON incidents(field_id, crop_batch_id, submitted_at DESC);
CREATE UNIQUE INDEX incidents_one_open_per_batch_idx
ON incidents(field_id, crop_batch_id)
WHERE status NOT IN ('closed','withdrawn');
CREATE TABLE media (
    id TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    uploader_id TEXT NOT NULL REFERENCES users(id),
    object_key TEXT NOT NULL UNIQUE,
    content_type TEXT NOT NULL,
    checksum TEXT NOT NULL,
    captured_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE(incident_id, checksum)
);
CREATE INDEX media_incident_idx ON media(incident_id, created_at);
CREATE TABLE assignments (
    id TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id),
    expert_id TEXT NOT NULL REFERENCES users(id),
    slot_start TEXT NOT NULL,
    slot_end TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('reserved','accepted','released','expired')),
    created_at TEXT NOT NULL,
    accepted_at TEXT,
    UNIQUE(incident_id, expert_id)
);
CREATE UNIQUE INDEX assignments_expert_slot_idx
ON assignments(expert_id, slot_start)
WHERE status IN ('reserved','accepted');
CREATE INDEX assignments_incident_status_idx ON assignments(incident_id, status);
CREATE TABLE assignment_slots (
    assignment_id TEXT NOT NULL REFERENCES assignments(id) ON DELETE CASCADE,
    expert_id TEXT NOT NULL REFERENCES users(id),
    slot_at TEXT NOT NULL,
    PRIMARY KEY(assignment_id, slot_at),
    UNIQUE(expert_id, slot_at)
);
CREATE INDEX assignment_slots_expert_idx ON assignment_slots(expert_id, slot_at);
CREATE TABLE consultations (
    id TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
    expert_id TEXT NOT NULL REFERENCES users(id),
    seat INTEGER NOT NULL CHECK(seat > 0),
    conclusion TEXT NOT NULL DEFAULT '',
    confirmed_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(incident_id, expert_id),
    UNIQUE(incident_id, seat)
);
CREATE INDEX consultations_incident_idx ON consultations(incident_id, confirmed_at);
CREATE TABLE treatment_plans (
    id TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id),
    author_id TEXT NOT NULL REFERENCES users(id),
    instruction TEXT NOT NULL,
    safety_note TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(incident_id)
);
CREATE TABLE followups (
    id TEXT PRIMARY KEY,
    incident_id TEXT NOT NULL REFERENCES incidents(id),
    reviewer_id TEXT REFERENCES users(id),
    due_at TEXT NOT NULL,
    outcome TEXT NOT NULL DEFAULT '',
    completed_at TEXT,
    created_at TEXT NOT NULL,
    UNIQUE(incident_id, due_at)
);
CREATE INDEX followups_due_idx ON followups(due_at, completed_at);
CREATE TABLE idempotency_keys (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id),
    method TEXT NOT NULL,
    path TEXT NOT NULL,
    key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response_code INTEGER,
    response_body TEXT,
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    UNIQUE(user_id, method, path, key)
);
CREATE INDEX idempotency_expiry_idx ON idempotency_keys(expires_at);
CREATE TABLE outbox_jobs (
    id TEXT PRIMARY KEY,
    region_id TEXT NOT NULL REFERENCES regions(id),
    kind TEXT NOT NULL,
    aggregate_id TEXT NOT NULL,
    payload TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('pending','running','succeeded','failed','dead')),
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 5,
    run_after TEXT NOT NULL,
    lease_until TEXT,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX outbox_runnable_idx ON outbox_jobs(status, run_after, lease_until);
CREATE TABLE audit_events (
    id TEXT PRIMARY KEY,
    region_id TEXT NOT NULL REFERENCES regions(id),
    actor_id TEXT NOT NULL,
    object_type TEXT NOT NULL,
    object_id TEXT NOT NULL,
    action TEXT NOT NULL,
    result TEXT NOT NULL,
    request_id TEXT NOT NULL,
    details TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX audit_region_object_idx ON audit_events(region_id, object_type, object_id, created_at);
CREATE INDEX audit_actor_idx ON audit_events(actor_id, created_at DESC);
CREATE TABLE risk_summaries (
    id TEXT PRIMARY KEY,
    region_id TEXT NOT NULL REFERENCES regions(id),
    season TEXT NOT NULL,
    open_incidents INTEGER NOT NULL,
    severe_incidents INTEGER NOT NULL,
    generated_at TEXT NOT NULL,
    UNIQUE(region_id, season)
);
CREATE INDEX risk_summaries_region_idx ON risk_summaries(region_id, generated_at DESC);
`},
	{Version: 2, Name: "incident_deadlines", SQL: `
ALTER TABLE incidents ADD COLUMN triage_due_at TEXT;
ALTER TABLE incidents ADD COLUMN review_due_at TEXT;
CREATE INDEX incidents_triage_due_idx ON incidents(status, triage_due_at);
CREATE INDEX incidents_review_due_idx ON incidents(status, review_due_at);
`},
}

func Apply(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
version INTEGER PRIMARY KEY,
name TEXT NOT NULL,
applied_at TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("create migration table: %w", err)
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].Version < migrations[j].Version })
	for index, migration := range migrations {
		if migration.Version != index+1 {
			return fmt.Errorf("migration versions must be contiguous: found %d", migration.Version)
		}
		var existingName string
		err := db.QueryRowContext(ctx, "SELECT name FROM schema_migrations WHERE version = ?", migration.Version).Scan(&existingName)
		if err == nil {
			if existingName != migration.Name {
				return fmt.Errorf("migration %d name mismatch: database=%s code=%s", migration.Version, existingName, migration.Name)
			}
			continue
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("read migration %d: %w", migration.Version, err)
		}
		if err := applyOne(ctx, db, migration); err != nil {
			return err
		}
	}
	return nil
}

func applyOne(ctx context.Context, db *sql.DB, migration Migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %d: %w", migration.Version, err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, migration.SQL); err != nil {
		return fmt.Errorf("execute migration %d %s: %w", migration.Version, migration.Name, err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO schema_migrations(version, name, applied_at) VALUES(?,?,?)",
		migration.Version, migration.Name, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("record migration %d: %w", migration.Version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %d: %w", migration.Version, err)
	}
	return nil
}

func LatestVersion() int { return migrations[len(migrations)-1].Version }

func CurrentVersion(ctx context.Context, db *sql.DB) (int, error) {
	var version int
	err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM schema_migrations").Scan(&version)
	return version, err
}
