// Package migrations embeds ALAYA's versioned SQL schema migrations.
//
// Files are named NNNN_short_name.sql and are immutable once released: the
// SQLite migration runner records a SHA-256 checksum for every applied
// migration and refuses to run if a released file changes.
package migrations

import "embed"

// FS holds every migration shipped with this binary.
//
//go:embed *.sql
var FS embed.FS
