// Package privacy provides the shared credential detection and redaction
// rules used at ingestion and cognitive proposal boundaries.
package privacy

import (
	"regexp"
	"strings"
	"unicode"
)

// Redacted replaces sensitive values in normalized payloads and raw events.
const Redacted = "[REDACTED]"

// sensitiveKeyParts lists lowercase key names or suffixes (after normalizing
// key names to snake_case) whose values are replaced wholesale. Suffix matching
// catches names such as client_secret, access_token, accessToken or
// customApiKey while leaving unrelated keys like max_tokens untouched.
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

// secretKeyPattern matches the key part of free-form "key=value" or
// "key: value" assignments inside strings.
const secretKeyPattern = `api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|secret[_-]?access[_-]?key|token|client[_-]?secret|password|passwd|secret`

// snakeKey normalizes camelCase, PascalCase, kebab-case and acronym key names
// to lowercase snake_case so suffix matching does not depend on the naming
// style (accessToken -> access_token, XApiKey -> x_api_key).
func snakeKey(key string) string {
	runes := []rune(strings.TrimSpace(key))
	var b strings.Builder
	b.Grow(len(key))
	for i, r := range runes {
		switch {
		case r == '-':
			b.WriteByte('_')
		case unicode.IsUpper(r):
			if i > 0 {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
					b.WriteByte('_')
				}
			}
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// isSensitiveKey reports whether key names a credential-bearing field.
func isSensitiveKey(key string) bool {
	k := snakeKey(key)
	for _, part := range sensitiveKeyParts {
		if k == part || strings.HasSuffix(k, "_"+part) {
			return true
		}
	}
	// Credential-bearing header/field names such as authorization_header use
	// the part as a prefix rather than a suffix.
	return strings.HasPrefix(k, "authorization_")
}

// secretPatterns matches common credential formats inside free-form strings
// such as prompts, commands and tool output.
var secretPatterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{16,}`), `${1}` + Redacted},
	{regexp.MustCompile(`(?i)(\bauthorization\s*[:=]\s*basic\s+)[A-Za-z0-9+/=]+`), `${1}` + Redacted},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`), Redacted},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`), Redacted},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`), Redacted},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), Redacted},
	{regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}\b`), Redacted},
	{regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^/\s:@]+:)([^@\s/]+)(@)`), `${1}` + Redacted + `${3}`},
}

// keyValuePattern matches "key=value" / "key: value" assignments in free-form
// strings, including quoted values that contain spaces. Values of any length
// are redacted because the key itself is credential-bearing.
var keyValuePattern = regexp.MustCompile(`(?i)(?:(` + secretKeyPattern + `)\b)(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,}]+)`)

// redactKeyValues replaces the value part of key/value assignments while
// preserving quotes so surrounding JSON-like text stays well-formed.
func redactKeyValues(s string) string {
	return keyValuePattern.ReplaceAllStringFunc(s, func(match string) string {
		loc := keyValuePattern.FindStringSubmatchIndex(match)
		if loc == nil {
			return match
		}
		prefix := match[:loc[6]]
		value := match[loc[6]:loc[7]]
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			quote := string(value[0])
			return prefix + quote + Redacted + quote
		}
		return prefix + Redacted
	})
}

// Redact returns a copy of value with sensitive map values and secret-like
// substrings replaced. It preserves json.Number values exactly.
func Redact(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if isSensitiveKey(key) {
				out[key] = Redacted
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
				out[key] = Redacted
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

// ContainsSensitive reports whether value has a sensitive key or a string
// that the shared redaction rules would change.
func ContainsSensitive(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if isSensitiveKey(key) || ContainsSensitive(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if ContainsSensitive(item) {
				return true
			}
		}
	case map[string]string:
		for key, item := range v {
			if isSensitiveKey(key) || redactString(item) != item {
				return true
			}
		}
	case string:
		return redactString(v) != v
	}
	return false
}

func redactString(s string) string {
	for _, p := range secretPatterns {
		s = p.re.ReplaceAllString(s, p.repl)
	}
	return redactKeyValues(s)
}
