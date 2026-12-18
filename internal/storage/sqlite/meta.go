package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Keys stored in alaya_meta.
const (
	MetaKeyInstanceID    = "instance_id"
	MetaKeyInitializedAt = "initialized_at"
)

// EnsureInstance records a stable instance ID and initialization timestamp on
// the first call and returns the stored values on every later call, so repeated
// "alaya init" runs are idempotent.
func EnsureInstance(ctx context.Context, db *sql.DB, now time.Time) (instanceID string, initializedAt time.Time, created bool, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", time.Time{}, false, fmt.Errorf("begin instance metadata transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var storedID string
	err = tx.QueryRowContext(ctx, `SELECT value FROM alaya_meta WHERE key = ?`, MetaKeyInstanceID).Scan(&storedID)
	switch {
	case err == nil:
		var storedTS string
		if err := tx.QueryRowContext(ctx, `SELECT value FROM alaya_meta WHERE key = ?`, MetaKeyInitializedAt).Scan(&storedTS); err != nil {
			return "", time.Time{}, false, fmt.Errorf("read %s: %w", MetaKeyInitializedAt, err)
		}
		t, err := time.Parse(time.RFC3339Nano, storedTS)
		if err != nil {
			return "", time.Time{}, false, fmt.Errorf("invalid %s value %q: %w", MetaKeyInitializedAt, storedTS, err)
		}
		return storedID, t, false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return "", time.Time{}, false, fmt.Errorf("read %s: %w", MetaKeyInstanceID, err)
	}

	id := uuid.NewString()
	now = now.UTC()
	ts := now.Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO alaya_meta (key, value, updated_at) VALUES (?, ?, ?), (?, ?, ?)`,
		MetaKeyInstanceID, id, ts,
		MetaKeyInitializedAt, ts, ts,
	); err != nil {
		return "", time.Time{}, false, fmt.Errorf("write instance metadata: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", time.Time{}, false, fmt.Errorf("commit instance metadata: %w", err)
	}
	return id, now, true, nil
}

// ReadInstance returns the stored instance ID and initialization timestamp.
// ok is false when the database has not been initialized yet.
func ReadInstance(ctx context.Context, db *sql.DB) (instanceID string, initializedAt time.Time, ok bool, err error) {
	exists, err := tableExists(ctx, db, "alaya_meta")
	if err != nil {
		return "", time.Time{}, false, err
	}
	if !exists {
		return "", time.Time{}, false, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM alaya_meta WHERE key IN (?, ?)`, MetaKeyInstanceID, MetaKeyInitializedAt)
	if err != nil {
		return "", time.Time{}, false, fmt.Errorf("read instance metadata: %w", err)
	}
	defer rows.Close()

	var id, ts string
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return "", time.Time{}, false, fmt.Errorf("read instance metadata: %w", err)
		}
		switch key {
		case MetaKeyInstanceID:
			id = value
		case MetaKeyInitializedAt:
			ts = value
		}
	}
	if err := rows.Err(); err != nil {
		return "", time.Time{}, false, fmt.Errorf("read instance metadata: %w", err)
	}
	if id == "" || ts == "" {
		return "", time.Time{}, false, nil
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return "", time.Time{}, false, fmt.Errorf("invalid %s value %q: %w", MetaKeyInitializedAt, ts, err)
	}
	return id, t, true, nil
}
