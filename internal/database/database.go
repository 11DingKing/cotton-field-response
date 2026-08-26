package database

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/11DingKing/cotton-field-response/internal/migrate"
	_ "modernc.org/sqlite"
)

func Open(ctx context.Context, path string) (*sql.DB, error) {
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}
	dsn := dsn(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if err := migrate.Apply(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func dsn(path string) string {
	if path == ":memory:" {
		path = fmt.Sprintf("file:cotton-%d?mode=memory&cache=shared", time.Now().UnixNano())
	}
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	parameters := url.Values{}
	parameters.Add("_pragma", "foreign_keys(ON)")
	parameters.Add("_pragma", "journal_mode(WAL)")
	parameters.Add("_pragma", "busy_timeout(5000)")
	parameters.Add("_pragma", "synchronous(NORMAL)")
	return path + separator + parameters.Encode()
}

func Ready(ctx context.Context, db *sql.DB) error {
	var value int
	if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&value); err != nil {
		return fmt.Errorf("readiness query: %w", err)
	}
	if value != 1 {
		return fmt.Errorf("readiness query returned %d", value)
	}
	return nil
}
