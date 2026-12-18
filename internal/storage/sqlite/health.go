package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
)

// Probe is a lightweight snapshot of database runtime state.
type Probe struct {
	Path                 string
	SizeBytes            int64
	SQLiteVersion        string
	JournalMode          string
	ForeignKeys          bool
	ForeignKeyViolations int
}

// Inspect collects lightweight database facts without running a full
// integrity scan. It is suitable for "alaya status".
func Inspect(ctx context.Context, db *sql.DB, path string) (Probe, error) {
	p := Probe{Path: path}
	if err := db.QueryRowContext(ctx, `SELECT sqlite_version()`).Scan(&p.SQLiteVersion); err != nil {
		return Probe{}, fmt.Errorf("read sqlite version: %w", err)
	}
	var journal string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journal); err != nil {
		return Probe{}, fmt.Errorf("read journal_mode: %w", err)
	}
	p.JournalMode = strings.ToLower(journal)

	var foreignKeys int
	if err := db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil {
		return Probe{}, fmt.Errorf("read foreign_keys pragma: %w", err)
	}
	p.ForeignKeys = foreignKeys == 1

	violations, err := countRows(ctx, db, `PRAGMA foreign_key_check`)
	if err != nil {
		return Probe{}, fmt.Errorf("run foreign_key_check: %w", err)
	}
	p.ForeignKeyViolations = violations

	if info, err := os.Stat(path); err == nil {
		p.SizeBytes = info.Size()
	}
	return p, nil
}

// IntegrityCheck runs SQLite's full "PRAGMA integrity_check". It returns true
// when SQLite reports "ok".
func IntegrityCheck(ctx context.Context, db *sql.DB) (bool, []string, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return false, nil, fmt.Errorf("run integrity_check: %w", err)
	}
	defer rows.Close()
	var messages []string
	for rows.Next() {
		var msg string
		if err := rows.Scan(&msg); err != nil {
			return false, nil, fmt.Errorf("read integrity_check result: %w", err)
		}
		messages = append(messages, msg)
	}
	if err := rows.Err(); err != nil {
		return false, nil, fmt.Errorf("read integrity_check result: %w", err)
	}
	ok := len(messages) == 1 && messages[0] == "ok"
	return ok, messages, nil
}

func countRows(ctx context.Context, db *sql.DB, query string) (int, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
	}
	return n, rows.Err()
}
