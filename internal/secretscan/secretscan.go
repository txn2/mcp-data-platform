// Package secretscan finds credentials in text the platform is about to keep
// or send somewhere (#2820, and #2800's skill promotion after it).
//
// The audit sanitizer is key-based: it knows a "password" parameter is one.
// Text an agent writes in its own words has no keys, so this reads the text
// itself, two ways:
//
//   - credential shapes: a PEM private key, a bearer token, a provider token
//     with its well-known prefix, a JSON Web Token, credentials written into a
//     URL, and a password-, secret- or token-style assignment;
//   - the deployment's own secret values (stored secrets and encrypted
//     connection fields), as written and in the encodings a value is carried
//     in: base64, hex, URL-escaped and JSON-escaped.
//
// A finding names the field and the kind of match, never the value, so a
// refusal built from it repeats nothing it found.
package secretscan

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// minKnownLength is the shortest stored value matched exactly: a shorter one
// ("admin", "true") would match ordinary prose.
const minKnownLength = 8

// Kinds of finding.
const (
	KindPrivateKey = "a private key"
	KindBearer     = "a bearer token"
	KindToken      = "an access token"
	KindJWT        = "a signed web token"
	KindURLCreds   = "credentials in a URL"
	KindAssignment = "a password or secret assignment"
	KindKnown      = "a secret this deployment stores"
)

// Field is one named piece of text to scan.
type Field struct {
	Name  string
	Value string
}

// Finding is one field holding a credential, and what kind.
type Finding struct {
	Field string
	Kind  string
}

// Known lists the deployment's secret values for one scan. The values are
// held only while the scan runs and are never logged or returned.
type Known func(ctx context.Context) ([]string, error)

// Detector finds credentials in fields.
type Detector struct {
	// Known is the deployment's own secret values; nil checks shapes alone.
	Known Known
}

// shapes are the credential forms recognized by their look.
var shapes = []struct {
	kind string
	re   *regexp.Regexp
}{
	{KindPrivateKey, regexp.MustCompile(`-{5}BEGIN [A-Z0-9 ]*PRIVATE KEY-{5}`)},
	{KindBearer, regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{16,}`)},
	{KindToken, regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|(?:sk|rk)_live_[A-Za-z0-9]{16,}|glpat-[A-Za-z0-9_-]{20,})`)},
	{KindJWT, regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
	{KindURLCreds, regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^/\s:@]+:[^/\s@]+@`)},
	{KindAssignment, regexp.MustCompile(`(?i)\b(?:password|passwd|pwd|secret|api[_-]?key|access[_-]?token|auth[_-]?token|client[_-]?secret|private[_-]?key)\s*[:=]\s*["']?[^\s"',;]{6,}`)},
}

// redactShapes are shapes as Redact replaces them, each behind a literal
// every match of it holds, checked first on the lowercased text: a regular
// expression over a 2 MB body costs tens of milliseconds, and a request body
// rarely holds any of these. A private key is replaced through its END line,
// or to the end of the text when the END line is missing.
var redactShapes = []struct {
	re  *regexp.Regexp
	any []string
}{
	{regexp.MustCompile(`(?s)-{5}BEGIN [A-Z0-9 ]*PRIVATE KEY-{5}.*?(?:-{5}END [A-Z0-9 ]*PRIVATE KEY-{5}|$)`), []string{"private key-----"}},
	{shapes[1].re, []string{"bearer"}},
	{shapes[2].re, []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "sk-", "xox", "akia", "aiza", "_live_", "glpat-"}},
	{shapes[3].re, []string{"eyj"}},
	{shapes[4].re, []string{"://"}},
	{shapes[5].re, []string{"password", "passwd", "pwd", "secret", "api", "token", "private"}},
}

// urlCreds is the user and password of a URL, kept apart so Redact leaves the
// URL one: the scheme, then the replacement as its user.
var urlCreds = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/\s:@]+:[^/\s@]+@`)

// Redact is text with every credential shape replaced by replacement, and
// whether it replaced any (#2892): what a store that keeps text it did not
// check, such as an audit row, keeps in place of a credential. A match that
// already holds replacement (a value redacted by its key) is left alone, and
// so is one holding a stored secret's placeholder ({{secret:<name>}},
// {{totp:<name>}}), which names a secret and never holds its value (#2051).
func Redact(text, replacement string) (string, bool) {
	if !strings.Contains(text, "{{") {
		return redactShapesIn(text, replacement)
	}
	var out strings.Builder
	changed, last := false, 0
	for _, loc := range placeholderSpans(text) {
		part, c := redactShapesIn(text[last:loc[0]], replacement)
		_, _ = out.WriteString(part)
		_, _ = out.WriteString(text[loc[0]:loc[1]])
		changed, last = changed || c, loc[1]
	}
	part, c := redactShapesIn(text[last:], replacement)
	_, _ = out.WriteString(part)
	return out.String(), changed || c
}

// placeholders are a stored secret's well-formed placeholders,
// {{secret:<name>}} and {{totp:<name>}} with a name the platform's own
// grammar accepts, and the documentation's literal forms that write <name>:
// each names a secret and never holds its value (#3084). Braces around
// anything else are read as any other text.
var placeholders = regexp.MustCompile(`\{\{(?:secret|totp):(?:` + secretref.PlaceholderNamePattern + `|<name>)\}\}`)

// shapeText is text as the credential shapes read it: each well-formed
// placeholder becomes a space, so its own characters ("secret:" and a name)
// are never read as an assignment, while text on either side of it still is.
// Only the shapes read it; the deployment's stored values are matched
// against the whole text, placeholders included.
func shapeText(text string) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	return placeholders.ReplaceAllStringFunc(text, func(m string) string {
		if tokenShaped(m) {
			return m
		}
		return " "
	})
}

// placeholderSpans are where text holds a placeholder that is not token-shaped.
func placeholderSpans(text string) [][]int {
	var out [][]int
	for _, loc := range placeholders.FindAllStringIndex(text, -1) {
		if !tokenShaped(text[loc[0]:loc[1]]) {
			out = append(out, loc)
		}
	}
	return out
}

// tokenShaped reports whether a placeholder's name has a provider token's
// shape: the grammar admits a lower-case token, and one written in braces is
// still a token, never a name.
func tokenShaped(placeholder string) bool {
	return shapes[2].re.MatchString(placeholder)
}

// redactShapesIn replaces every credential shape in text.
func redactShapesIn(text, replacement string) (string, bool) {
	changed := false
	lower := strings.ToLower(text)
	for _, shape := range redactShapes {
		if !containsAny(lower, shape.any) || !shape.re.MatchString(text) {
			continue
		}
		text = shape.re.ReplaceAllStringFunc(text, func(m string) string {
			if strings.Contains(m, replacement) {
				return m
			}
			changed = true
			if sub := urlCreds.FindStringSubmatch(m); sub != nil {
				return sub[1] + url.QueryEscape(replacement) + "@"
			}
			return replacement
		})
	}
	return text, changed
}

func containsAny(text string, literals []string) bool {
	for _, l := range literals {
		if strings.Contains(text, l) {
			return true
		}
	}
	return false
}

// Scan reports every field holding a credential. An error reading the known
// values is returned, so a caller refuses rather than sends text it could not
// check.
func (d Detector) Scan(ctx context.Context, fields []Field) ([]Finding, error) {
	var known []string
	if d.Known != nil {
		values, err := d.Known(ctx)
		if err != nil {
			return nil, err
		}
		known = encodedForms(values)
	}
	var out []Finding
	for _, f := range fields {
		if kind := findIn(f.Value, known); kind != "" {
			out = append(out, Finding{Field: f.Name, Kind: kind})
		}
	}
	return out, nil
}

// findIn is the kind of the first credential text holds, "" for none.
func findIn(text string, known []string) string {
	if text == "" {
		return ""
	}
	for _, k := range known {
		if strings.Contains(text, k) {
			return KindKnown
		}
	}
	text = shapeText(text)
	for _, s := range shapes {
		if s.re.MatchString(text) {
			return s.kind
		}
	}
	return ""
}

// encodedForms is every value long enough to match, in each form it may be
// carried in.
func encodedForms(values []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if len(s) >= minKnownLength && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, v := range values {
		if len(v) < minKnownLength {
			continue
		}
		add(v)
		add(base64.StdEncoding.EncodeToString([]byte(v)))
		add(base64.RawStdEncoding.EncodeToString([]byte(v)))
		add(base64.URLEncoding.EncodeToString([]byte(v)))
		add(base64.RawURLEncoding.EncodeToString([]byte(v)))
		add(hex.EncodeToString([]byte(v)))
		add(strings.ToUpper(hex.EncodeToString([]byte(v))))
		add(url.QueryEscape(v))
		add(url.PathEscape(v))
		if b, err := json.Marshal(v); err == nil {
			add(strings.Trim(string(b), `"`))
		}
	}
	return out
}
