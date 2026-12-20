package hooks

import (
	"regexp"
	"strings"
)

// redacted replaces sensitive values in normalized payloads and raw events.
const redacted = "[REDACTED]"

// sensitiveKeyParts lists lowercase key names or suffixes (after replacing
// "-" with "_") whose values are replaced wholesale. Suffix matching catches
// names such as client_secret, access_token or x_api_key while leaving
// unrelated keys like max_tokens untouched.
var sensitiveKeyParts = []string{
	"authorization",
	"cookie",
	"password",
	"passwd",
	"secret",
	"token",
	"api_key",
	"apikey",
	"access_key",
	"private_key",
	"credential",
	"credentials",
}

// isSensitiveKey reports whether key names a credential-bearing field.
func isSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.ReplaceAll(k, "-", "_")
	for _, part := range sensitiveKeyParts {
		if k == part || strings.HasSuffix(k, "_"+part) {
			return true
		}
	}
	return false
}

// secretPatterns matches common credential formats inside free-form strings
// such as prompts, commands and tool output.
var secretPatterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{16,}`), `${1}` + redacted},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`), redacted},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`), redacted},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`), redacted},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), redacted},
	{regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}\b`), redacted},
	{regexp.MustCompile(`(?i)\b(api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|token|client[_-]?secret|password|passwd|secret)\b(\s*[:=]\s*)(['"]?)([^\s'",}]{8,})`), `${1}${2}${3}` + redacted},
	{regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^/\s:@]+:)([^@\s/]+)(@)`), `${1}` + redacted + `${3}`},
}

// Redact returns a copy of value with sensitive map values and secret-like
// substrings replaced. It preserves json.Number values exactly.
func Redact(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if isSensitiveKey(key) {
				out[key] = redacted
				continue
			}
			out[key] = Redact(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = Redact(item)
		}
		return out
	case map[string]string:
		out := make(map[string]string, len(v))
		for key, item := range v {
			if isSensitiveKey(key) {
				out[key] = redacted
				continue
			}
			out[key] = redactString(item)
		}
		return out
	case string:
		return redactString(v)
	default:
		return value
	}
}

func redactString(s string) string {
	for _, p := range secretPatterns {
		s = p.re.ReplaceAllString(s, p.repl)
	}
	return s
}
