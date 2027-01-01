package audit

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
	"github.com/txn2/mcp-data-platform/internal/pglex"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
)

// redactedSentinel replaces a sensitive value in a stored parameter map.
const redactedSentinel = "[REDACTED]"

// sensitiveKeyParts are the words that make an argument key sensitive wherever
// it appears in the arguments, compared against the key lowercased with "-"
// read as "_": "password", "previous_secret", "X-API-Key", "Authorization",
// "session_token", "client_secret", "mtls_client_key_pem", "database_dsn".
var sensitiveKeyParts = []string{
	"password", "secret", "token", "api_key", "apikey", "credential",
	"private_key", "authorization", "cookie", "_pem", "service_account_json", "dsn",
}

// sensitiveKeySuffix is the ending that makes a key sensitive on its own:
// "subscription_key", "access_key", "secret_key".
const sensitiveKeySuffix = "_key"

// notSecretSuffixes end keys that name or describe a secret rather than hold
// one: token_path, signature_header, secret_name, token_url, secret_set.
var notSecretSuffixes = []string{
	"_path", "_header", "_name", "_names", "_set", "_url", "_encoding",
	"_until", "_at", "_count", "_type", "_placement", "_id", "_ids",
}

// secretMapKeys hold a map whose every value is a secret under a name the
// operator chose, such as a header the upstream reads its key from: a
// connection's static_headers and session_login_headers (#2359).
var secretMapKeys = map[string]bool{"static_headers": true, "session_login_headers": true}

// platformFeedbackTextKeys are the free-text fields of a platform feedback
// post (#2820): text an agent wrote for the platform's operator, which may
// hold what it read. A post is kept in its own table once it passes the
// content secret check, and a refused one must leave nothing behind, so the
// audit row keeps none of it. An improvement post's observed, proposal and
// benefit are the same kind of text (#2885);
// TestEveryFreeTextFieldIsRedactedInTheAuditRow (internal/platformfeedback)
// fails when a post gains a text field this list does not name.
var platformFeedbackTextKeys = map[string]bool{
	"trying_to": true, "blocked_by": true, "suggestion": true, "observed": true, "proposal": true, "benefit": true,
}

// secretValuePaths are the admin routes whose request body carries a stored
// secret's value under "value" (#2356).
var secretValuePaths = []string{"/admin/secrets"}

// SanitizeParameters returns a copy of a tool call's arguments with every
// value under a sensitive key replaced, at any depth (#2356). A string that
// holds a JSON object or array, such as an api_invoke_endpoint body sent as
// text, is read and redacted the same way. A call to an admin route that sets
// a stored secret has the "value" in its body replaced too. Nothing that is
// redacted reaches audit_logs.parameters. A string holding SQL that gives a
// role, user or group a password (manage_schema's up and down, a statement a
// script executes) has the password literal replaced, by the rule the
// migration review refuses the statement by (#2475).
func SanitizeParameters(params map[string]any) map[string]any {
	if params == nil {
		return nil
	}
	s := sanitizer{secretValue: callSetsSecret(params), platformFeedback: isPlatformReport(params)}
	out, _ := s.value(params).(map[string]any)
	return withoutChatText(withoutCommentText(withoutLogValues(withoutAttributeValues(withoutEndpointRequest(withoutCopiedURLSecrets(out))))))
}

// endpointRequestKeys are what manage_script's handler_call sends an endpoint
// (#3171).
var endpointRequestKeys = []string{pathKey, "query", "body"}

// withoutEndpointRequest keeps a tool call to an endpoint to what the
// endpoint's own audit row keeps of any request: its name, environment and
// method, never its path, query or body, which may hold what a person sent.
func withoutEndpointRequest(params map[string]any) map[string]any {
	if params["command"] != "handler_call" {
		return params
	}
	for _, k := range endpointRequestKeys {
		if _, sent := params[k]; sent {
			params[k] = redactedSentinel
		}
	}
	return params
}

// platformReportKeys are the free-text fields only a platform report takes.
// suggestion is left out: a thread's kind has that name too.
var platformReportKeys = []string{"trying_to", "blocked_by", "observed", "proposal", "benefit"}

// isPlatformReport reports whether a call is, or was meant as, a platform
// report (#2820, #2891): action=report, the retired topic=platform, or a call
// carrying a field only a report takes, which manage_feedback refuses on a
// create and the audit row records all the same. Its free text is never kept.
func isPlatformReport(params map[string]any) bool {
	if action, _ := params["action"].(string); action == "report" {
		return true
	}
	if topic, _ := params["topic"].(string); topic == "platform" {
		return true
	}
	for _, k := range platformReportKeys {
		if _, ok := params[k]; ok {
			return true
		}
	}
	return false
}

// withoutCopiedURLSecrets keeps a site copy's address to its scheme, host and
// path (#2559): a user name, a password or a token in the query is not a value
// the sensitive-key rules can see, since the key is only "url".
func withoutCopiedURLSecrets(params map[string]any) map[string]any {
	raw, isText := params["url"].(string)
	if params["command"] != "crawl" || !isText {
		return params
	}
	u, err := url.Parse(raw)
	if err != nil {
		params["url"] = redactedSentinel
		return params
	}
	params["url"] = (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
	return params
}

// sanitizer walks one call's arguments.
type sanitizer struct {
	// secretValue is set when the call's path is an admin route that takes
	// a stored secret's value under "value".
	secretValue bool
	// platformFeedback is set for a platform feedback post, whose free-text
	// fields are never kept (#2820).
	platformFeedback bool
	// inQuery is how many queries the text being read is a value of.
	inQuery int
}

// queriesDeep is how many queries inside one another are read: the address in a
// query of an address, and one more. Text such as "a=a=a=..." is a query in a
// query for as long as it goes on, and each is read over all that is left.
const queriesDeep = 3

// value returns v with every sensitive value replaced.
func (s sanitizer) value(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, inner := range t {
			switch {
			case s.sensitive(k):
				out[k] = redactedSentinel
			case secretMapKeys[strings.ToLower(k)]:
				out[k] = redactAll(inner)
			case strings.EqualFold(k, captureStepsKey):
				out[k] = withoutTypedText(s.value(inner))
			case strings.EqualFold(k, pathKey):
				out[k] = s.path(inner)
			default:
				out[k] = s.value(inner)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, inner := range t {
			out[i] = s.value(inner)
		}
		return out
	case string:
		return byShape(s.jsonText(t))
	}
	return v
}

// byShape redacts a credential written where no key says so (a project field's
// value, a note), found by its shape (#2892).
func byShape(text string) string {
	text, _ = secretscan.Redact(pglex.RedactPasswords(text), redactedSentinel)
	return text
}

// path returns a call's path with the query written after it redacted as
// query_params is (#3728): each value is read decoded, and by the same rules.
// It is read so whatever it holds, whitespace included, since a call that is
// refused for what is in it is recorded too.
func (s sanitizer) path(v any) any {
	text, isText := v.(string)
	at := pathtemplate.ReadAddress(text)
	if !isText || at.Query == "" {
		return s.value(v)
	}
	at.Query = s.query(at.Query)
	return byShape(at.String())
}

// query redacts the values of a query string: that of a sensitive name, and
// what a value itself holds.
func (s sanitizer) query(query string) string {
	within := s
	within.inQuery++
	return pathtemplate.EditQuery(query, func(name, value string) (string, bool) {
		if s.sensitive(name) {
			return redactedSentinel, true
		}
		kept, _ := within.value(value).(string)
		// The sentinel stays readable among the escaped rest.
		return strings.ReplaceAll(pathtemplate.Escape(kept), pathtemplate.Escape(redactedSentinel), redactedSentinel), kept != value
	})
}

// captureStepsKey holds what a capture does on a page before its picture
// (#3029). A fill step's value is text the caller typed into the page, a
// search term or a form's answer, and is never kept.
const captureStepsKey = "steps"

// withoutTypedText is a list of capture steps with each step's value
// replaced and the rest kept. Anything that is not a list of steps is
// returned as it is.
func withoutTypedText(v any) any {
	list, ok := v.([]any)
	if !ok {
		return v
	}
	for _, item := range list {
		if step, isStep := item.(map[string]any); isStep {
			if _, typed := step["value"]; typed {
				step["value"] = redactedSentinel
			}
		}
	}
	return list
}

// redactAll is a secret map with each value replaced and its names kept.
func redactAll(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return redactedSentinel
	}
	out := make(map[string]any, len(m))
	for k := range m {
		out[k] = redactedSentinel
	}
	return out
}

// jsonText redacts a string that holds a JSON object or array, or a query
// string, and returns any other string as it is.
func (s sanitizer) jsonText(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return s.queryText(text)
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var doc any
	if dec.Decode(&doc) != nil || dec.More() {
		return text
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(s.value(doc)) != nil {
		return redactedSentinel
	}
	return strings.TrimRight(buf.String(), "\n")
}

// queryText redacts the sensitive values of a string written as a query: a
// form-encoded body ("user=a&password=b"), or a path or URL carrying one
// ("/v1/items?api_key=..."). A string holding whitespace is prose or a query
// language, never one of these, and is returned as it is.
func (s sanitizer) queryText(text string) string {
	if s.inQuery >= queriesDeep || !strings.Contains(text, "=") || strings.ContainsAny(text, " \t\n\r") {
		return text
	}
	prefix, query := "", text
	if i := strings.IndexByte(text, '?'); i >= 0 {
		prefix, query = text[:i+1], text[i+1:]
	}
	return prefix + s.query(query)
}

// sensitive reports whether a key's value is a secret.
func (s sanitizer) sensitive(key string) bool {
	k := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(key)), "-", "_")
	if s.secretValue && k == "value" {
		return true
	}
	if s.platformFeedback && platformFeedbackTextKeys[k] {
		return true
	}
	for _, suffix := range notSecretSuffixes {
		if strings.HasSuffix(k, suffix) {
			return false
		}
	}
	if strings.HasSuffix(k, sensitiveKeySuffix) {
		return true
	}
	for _, part := range sensitiveKeyParts {
		if strings.Contains(k, part) {
			return true
		}
	}
	return false
}

// callSetsSecret reports whether the call names an admin route that takes a
// stored secret's value, by its "path" or its "operation_id".
func callSetsSecret(params map[string]any) bool { return namesRoute(params, secretValuePaths) }
