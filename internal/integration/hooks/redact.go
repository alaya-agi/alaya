package hooks

import "github.com/alaya-agi/alaya/internal/privacy"

// Redact returns a copy of value with sensitive map values and secret-like
// substrings replaced. The rules live in internal/privacy so hook ingestion
// and cognitive proposal boundaries share one implementation.
func Redact(value any) any {
	return privacy.Redact(value)
}
