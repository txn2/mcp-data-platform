// Package callnumbers counts the calls the audit log holds for the pages of
// administrators: the Dashboard (#3435) and the page of one tool (#3442). Every
// statement is bounded by a time, and the numbers of the time before are read
// with those of the chosen one.
package callnumbers

import (
	"slices"
	"strings"
)

// Reason is why a call failed, as a person tells it apart.
type Reason struct {
	Value string
	Name  string
	// Categories are the error categories the platform records for it.
	Categories []string
}

const (
	// notRecorded is a failure from before the platform kept why.
	notRecorded = "unknown"
	other       = "other"
)

// Reasons are in no order: a page shows the most frequent first.
var Reasons = []Reason{
	{"columns", "Asked for data before reading the table’s columns", []string{"schema_required"}},
	{"search", "Search was not used first", []string{"search_required"}},
	{"argument", "An argument the tool does not take", []string{"invalid_arguments", "client_input"}},
	{"missing", "A required argument was missing", []string{"missing_required_parameter"}},
	{"refused", "Refused by the connected system", []string{"upstream_4xx"}},
	{"system", "The connected system failed", []string{"upstream_5xx", "upstream", "upstream_other", "upstream_error", "upstream_timeout", "transport_err", "transport_error", "timeout"}},
	{"not_found", "Not found", []string{"not_found"}},
	{"persona", "Not allowed for this persona", []string{"authorization_denied"}},
	{"rule", "Stopped by a rule for calls", []string{"policy_denied", "protected_column", "transform_failed"}},
	{"approval", "Needs an approval first", []string{"approval_required"}},
	{"signed_in", "Not signed in", []string{"authentication_failed"}},
	{"session", "The session was missing or had expired", []string{"session_required", "session_expired", "setup_required"}},
	{"purpose", "No purpose was given", []string{"purpose_required"}},
	{"often", "Too many calls in a short time", []string{"rate_limited"}},
	{"declined", "A question left unanswered or declined", []string{"user_declined", "prompt_unanswered"}},
	{"tool", "The tool reported an error", []string{"tool_error"}},
	{"platform", "The platform had an error", []string{"internal", "feature_unavailable"}},
	{notRecorded, "The reason was not recorded", []string{""}},
}

// ReasonSQL is Reason.Value of a failed row of audit_logs, NULL for a call
// that did not fail.
func ReasonSQL() string {
	var b strings.Builder
	_, _ = b.WriteString("CASE WHEN NOT " + failed + " THEN NULL")
	for _, r := range Reasons {
		_, _ = b.WriteString(" WHEN COALESCE(error_category, '') IN ('" + strings.Join(r.Categories, "', '") + "') THEN '" + r.Value + "'")
	}
	_, _ = b.WriteString(" ELSE '" + other + "' END")
	return b.String()
}

// ReasonName is what a person reads for a reason.
func ReasonName(value string) string {
	i := slices.IndexFunc(Reasons, func(r Reason) bool { return r.Value == value })
	if i < 0 {
		return "Another reason"
	}
	return Reasons[i].Name
}

// CategoriesOf are the error categories of a reason, none for the reasons that
// also stand for a category that is missing or unknown.
func CategoriesOf(value string) []string {
	i := slices.IndexFunc(Reasons, func(r Reason) bool { return r.Value == value })
	if i < 0 || value == notRecorded {
		return nil
	}
	return Reasons[i].Categories
}

// ReasonOf is the reason of an error category.
func ReasonOf(category string) string {
	i := slices.IndexFunc(Reasons, func(r Reason) bool { return slices.Contains(r.Categories, category) })
	if i < 0 {
		return other
	}
	return Reasons[i].Value
}

// SourceSQL is where a row of audit_logs came from: the two names the portal's
// own calls were recorded under are one.
const SourceSQL = "CASE COALESCE(source, '') WHEN 'admin' THEN 'portal' ELSE COALESCE(source, '') END"

var sourceNames = map[string]string{
	"mcp": "Assistants", "script": "Scripts", "portal": "The portal", "endpoint": "Endpoints", "rest": "Other programs", "": "Not recorded",
}

// SourceName is what a person reads for a source.
func SourceName(value string) string {
	if name, ok := sourceNames[value]; ok {
		return name
	}
	return value
}

// PersonSQL is who made the call of a row: the address, or the name of a key
// or a script.
const PersonSQL = "COALESCE(NULLIF(user_email, ''), user_id, '')"

// PersonaSQL is the persona of a row; a person with several is counted under
// each combination.
const PersonaSQL = "COALESCE(persona, '')"
