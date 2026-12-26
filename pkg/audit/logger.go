// Package audit provides audit logging for the platform.
package audit

import (
	"context"
	"time"
)

// Logger defines the interface for audit logging.
type Logger interface {
	// Log records an audit event.
	Log(ctx context.Context, event Event) error

	// Query retrieves audit events matching the filter.
	Query(ctx context.Context, filter QueryFilter) ([]Event, error)

	// Close releases resources.
	Close() error
}

// Event represents an auditable event.
type Event struct {
	ID          string    `json:"id" example:"evt_a1b2c3d4e5f6"`
	Timestamp   time.Time `json:"timestamp" example:"2026-04-15T10:41:18Z"`
	DurationMS  int64     `json:"duration_ms" example:"143"`
	RequestID   string    `json:"request_id" example:"req_x9y8z7"`
	SessionID   string    `json:"session_id" example:"sess_abc123"`
	UserID      string    `json:"user_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	UserEmail   string    `json:"user_email,omitempty" example:"marcus.johnson@example.com"`
	Persona     string    `json:"persona,omitempty" example:"data-engineer"`
	ToolName    string    `json:"tool_name" example:"trino_query"`
	ToolkitKind string    `json:"toolkit_kind,omitempty" example:"trino"`
	ToolkitName string    `json:"toolkit_name,omitempty" example:"acme-catalog"`
	Connection  string    `json:"connection,omitempty" example:"acme-catalog"`
	// Purpose is the one sentence the caller gave for WHY this call was made:
	// the wider task it serves, stated by the agent as the `purpose` argument
	// and taken off the request before the tool saw it (issue #1317). Empty on a
	// call the platform does not gate, on a caller that cannot thread arguments
	// (an MCP App, a script run, the REST shim), and on every row written before
	// the feature existed. It is not an argument value, so the parameter
	// redaction policy does not apply to it.
	Purpose      string         `json:"purpose,omitempty" example:"Sizing Q3 revenue by region for the board deck."`
	Parameters   map[string]any `json:"parameters,omitempty"`
	Success      bool           `json:"success" example:"true"`
	ErrorMessage string         `json:"error_message,omitempty"`
	// ErrorCategory is the bounded class of a failed call: one of the
	// platform's error categories (authentication_failed, authorization_denied,
	// search_required, rate_limited, user_declined, prompt_unanswered,
	// input_required, client_input, ...) or an
	// upstream outcome (upstream_4xx, ...). Empty on a success. ErrorMessage
	// is the text; this is what a query groups by (#1892).
	ErrorCategory         string `json:"error_category,omitempty"`
	ResponseChars         int    `json:"response_chars" example:"2450"`
	RequestChars          int    `json:"request_chars" example:"120"`
	ContentBlocks         int    `json:"content_blocks" example:"2"`
	Transport             string `json:"transport" example:"http"`
	Source                string `json:"source" example:"mcp"`
	EnrichmentApplied     bool   `json:"enrichment_applied" example:"true"`
	EnrichmentTokensFull  int    `json:"enrichment_tokens_full" example:"850"`
	EnrichmentTokensDedup int    `json:"enrichment_tokens_dedup" example:"350"`
	EnrichmentMode        string `json:"enrichment_mode,omitempty" example:"summary"`
	// EnrichmentMatchKind records how the semantic enrichment matched
	// the target table or column: "urn" when the URN-equality lookup
	// resolved exactly, "semantic" when an exact lookup missed and the
	// platform fell back to similarity search (suggested match, not
	// asserted), or empty when no enrichment ran. Operators use this
	// to measure the false-positive rate of similarity-based
	// suggestions (issue #444).
	EnrichmentMatchKind string `json:"enrichment_match_kind,omitempty" example:"urn"`
	Authorized          bool   `json:"authorized" example:"true"`
	// EventKind is the high-level category of the event, and the value the
	// admin audit API's event_kind filter matches on. A tool call carries
	// "mcp_tool_call" for the MCP toolkits (trino, s3, mcp gateway)
	// or "apigateway_invoke" for upstream HTTP API calls via the apigateway
	// toolkit, which lets the portal split MCP activity from gateway noise
	// without coupling to tool-name patterns. The rest of the platform's
	// audited acts carry a kind of their own: "prompt_serve",
	// "resource_read", "resource_move", "script_run", and "admin". See the
	// EventType constants in event.go for the complete set.
	EventKind EventType `json:"event_kind,omitempty" example:"mcp_tool_call"`
	// CallSite is where in a managed script this call was made (#1907): the
	// source position of every call on the script's stack, outermost first,
	// as "line:col". Set only on a script's calls.
	CallSite []string `json:"call_site,omitempty"`
	// Handlers are the tool-call handlers that matched this call (#2436):
	// each one's id, kind, script, what it did and how long it took. Never
	// what it was given or printed.
	Handlers []HandlerRun `json:"handlers,omitempty"`
	// Personas is every persona the caller held, primary first; Persona is
	// the primary (#2882). AllowedBy is the one that allowed the call when
	// the caller held several.
	Personas  []string `json:"personas,omitempty"`
	AllowedBy string   `json:"allowed_by,omitempty"`
	// SignedInEmail and SignedInSubject are the address and subject that
	// actually signed in when they were an alias of the person UserEmail and
	// UserID name (#2883).
	SignedInEmail   string `json:"signed_in_email,omitempty"`
	SignedInSubject string `json:"signed_in_subject,omitempty"`
	// FeedbackPrompt is the prompt the call's result carried to post platform
	// feedback or capture knowledge (#2885): refusal, missing, gate or
	// pattern:<name>. A fixed label, never caller text; "" for none.
	FeedbackPrompt string `json:"feedback_prompt,omitempty"`
	// ArgumentsNotKept is true for a call on a connection that does not keep
	// what callers send (#3183): its path values, query, headers and body are
	// recorded as "[REDACTED]", and an upstream's error as its status.
	ArgumentsNotKept bool `json:"arguments_not_kept,omitempty"`
	// KeyName is the name of the API key the caller used, "" for any other
	// sign-in (#3486), and Secrets the names of the stored secrets the call
	// sent, never a value (#3489).
	KeyName string   `json:"api_key,omitempty"`
	Secrets []string `json:"secrets,omitempty"`
	// WorkEnded is true on the event written when work that outlived its call
	// ended, such as a background export (#3614). It has the id of the event
	// written when the call was answered, which a store changes to how the work
	// ended, whichever of the two arrives first. It is not stored.
	WorkEnded bool `json:"-"`
}

// Error categories of calls that ran nothing because a person was asked
// first (#2586).
const (
	// CategoryInputRequired is a call answered with input requests: a
	// confirmation the client must put to the person before the call runs.
	// The call ran nothing, so it is neither a success nor a source an asset
	// can cite, and the call catalog keeps no record of it.
	CategoryInputRequired = "input_required"

	// CategoryPlanned is a write a planned run recorded instead of making
	// (#2438). Like an input request it ran nothing; its row says which
	// operation it would have been and never what it would have sent.
	CategoryPlanned = "planned"

	// CategoryPromptUnanswered is a call whose confirmation came back with no
	// answer from the person (the client canceled or gave up waiting), told
	// apart from user_declined, where the person said no.
	CategoryPromptUnanswered = "prompt_unanswered"
)

// SortOrder defines sort direction.
type SortOrder string

const (
	// SortAsc sorts ascending.
	SortAsc SortOrder = "asc"

	// SortDesc sorts descending.
	SortDesc SortOrder = "desc"
)

// ValidSortColumns lists columns that can be used for ORDER BY.
var ValidSortColumns = map[string]bool{
	"timestamp":          true,
	"user_id":            true,
	"tool_name":          true,
	"toolkit_kind":       true,
	"source":             true,
	"connection":         true,
	"duration_ms":        true,
	"success":            true,
	"enrichment_applied": true,
	"enrichment_mode":    true,
}

// QueryFilter defines criteria for querying audit events.
type QueryFilter struct {
	ID string
	// IDs selects a set of events by identifier in one query. It exists for
	// provenance capture (issue #1320), which resolves the event ids an agent
	// cited as an asset's sources; combine it with UserID or SessionID to keep
	// the lookup scoped to the caller's own calls. Empty means no id-set filter.
	IDs         []string
	StartTime   *time.Time
	EndTime     *time.Time
	UserID      string
	SessionID   string
	ToolName    string
	ToolkitKind string
	// Connection is the exact name of the connection an event used.
	Connection string
	Source     string
	EventKind  string
	// APIKey is the exact name of the API key the caller used, and Secret of
	// a stored secret the call sent. SecretConnections are the connections
	// whose own configuration names that secret: their calls count as its.
	APIKey            string
	Secret            string
	SecretConnections []string
	// Search matches part of the user id, tool name, toolkit kind,
	// connection, persona, error message or purpose, ignoring case.
	Search string
	// Success keeps the calls that succeeded, or, when false, those that
	// failed. A call held for a person (RanNothing) is in neither.
	Success   *bool
	SortBy    string
	SortOrder SortOrder
	Limit     int
	Offset    int
}

// Config configures audit logging.
type Config struct {
	Enabled       bool
	LogToolCalls  bool
	RetentionDays int
}

// HandlerRun is what one tool-call handler did with a call (#2436).
type HandlerRun struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Script  string `json:"script"`
	Outcome string `json:"outcome"`
	MS      int64  `json:"ms"`
}

// Held reports whether a call recorded under category was held for a person
// rather than made.
func Held(category string) bool {
	return category == CategoryInputRequired || category == CategoryPlanned
}

// RanNothing reports whether the call was held for a person rather than made:
// it is neither a success nor a failure, and nothing can cite it.
func (e *Event) RanNothing() bool { return Held(e.ErrorCategory) }

// The same rule over a row of audit_logs, for every query that counts or lists
// calls: a held call is recorded with success false, so a query that read
// failures from success alone counted what a planned run recorded as errors.
const (
	// SQLRanNothing is a call held for a person.
	SQLRanNothing = "COALESCE(error_category, '') IN ('" + CategoryInputRequired + "', '" + CategoryPlanned + "')"
	// SQLFailed is a call that was made and did not succeed.
	SQLFailed = "(NOT success AND NOT " + SQLRanNothing + ")"
)
