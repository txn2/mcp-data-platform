package middleware

import (
	"context"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// AuditLogger logs tool calls for auditing.
type AuditLogger interface {
	// Log records an audit event.
	Log(ctx context.Context, event AuditEvent) error
}

// AuditEvent represents an auditable event.
type AuditEvent struct {
	// ID is the identifier the tool-call middleware minted for this call before
	// the handler ran, so the call could be cited by the result it produced and
	// by an asset built from it (issue #1320). Empty on an event assembled
	// outside that path; the store adapter then mints one.
	ID        string    `json:"id,omitempty"`
	Timestamp time.Time `json:"timestamp"`
	RequestID string    `json:"request_id"`
	SessionID string    `json:"session_id"`
	UserID    string    `json:"user_id"`
	UserEmail string    `json:"user_email"`
	Persona   string    `json:"persona"`
	// AllowedBy is the persona that allowed the call for a caller holding
	// several (#2882); SignedInEmail and SignedInSubject what actually signed
	// in when it was an alias of the person (#2883).
	AllowedBy             string         `json:"allowed_by,omitempty"`
	SignedInEmail         string         `json:"signed_in_email,omitempty"`
	SignedInSubject       string         `json:"signed_in_subject,omitempty"`
	ToolName              string         `json:"tool_name"`
	ToolkitKind           string         `json:"toolkit_kind"`
	ToolkitName           string         `json:"toolkit_name"`
	Connection            string         `json:"connection"`
	Purpose               string         `json:"purpose,omitempty"`
	Parameters            map[string]any `json:"parameters"`
	Success               bool           `json:"success"`
	ErrorMessage          string         `json:"error_message,omitempty"`
	ErrorCategory         string         `json:"error_category,omitempty"`
	DurationMS            int64          `json:"duration_ms"`
	ResponseChars         int            `json:"response_chars"`
	RequestChars          int            `json:"request_chars"`
	ContentBlocks         int            `json:"content_blocks"`
	Transport             string         `json:"transport"`
	Source                string         `json:"source"`
	EnrichmentApplied     bool           `json:"enrichment_applied"`
	EnrichmentTokensFull  int            `json:"enrichment_tokens_full"`
	EnrichmentTokensDedup int            `json:"enrichment_tokens_dedup"`
	EnrichmentMode        string         `json:"enrichment_mode,omitempty"`
	// EnrichmentMatchKind records how the enrichment matched its
	// target: "urn" for exact, "semantic" for similarity-fallback,
	// empty when no enrichment ran. See pkg/audit.Event for the
	// operator-facing description.
	EnrichmentMatchKind string `json:"enrichment_match_kind,omitempty"`
	Authorized          bool   `json:"authorized"`
	// EventKind is the high-level event category ("mcp_tool_call" or
	// "apigateway_invoke"), derived from the toolkit kind at build time.
	EventKind string `json:"event_kind,omitempty"`
	// CallSite is where in a managed script the call was made (#1907), read
	// from the request's _meta on a script's calls only.
	CallSite []string `json:"call_site,omitempty"`
	// Handlers are the tool-call handlers that matched the call (#2436).
	Handlers []audit.HandlerRun `json:"handlers,omitempty"`
	// FeedbackPrompt is the prompt to post platform feedback or capture
	// knowledge the call's result carried (#2885), "" for none.
	FeedbackPrompt string `json:"feedback_prompt,omitempty"`
	// ArgumentsNotKept is true for a call on a connection whose
	// keep_call_arguments is off (#3183): Parameters says what was called and
	// not what was sent.
	ArgumentsNotKept bool `json:"arguments_not_kept,omitempty"`
	// KeyName is the name of the API key the caller used, "" for any other
	// sign-in (#3486), and Secrets the names of the stored secrets the call
	// sent, never a value (#3489).
	KeyName string   `json:"api_key,omitempty"`
	Secrets []string `json:"secrets,omitempty"`
	// WorkEnded is true on the event of work that outlived its call: see
	// audit.Event.WorkEnded.
	WorkEnded bool `json:"-"`
}

// NoopAuditLogger discards all audit events.
type NoopAuditLogger struct{}

// Log does nothing.
func (*NoopAuditLogger) Log(_ context.Context, _ AuditEvent) error {
	return nil
}
