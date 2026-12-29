package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/dbunavailable"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// insertedColumns are the columns an event is written to, in the order
// insertedValues gives them.
var insertedColumns = []string{
	"id", colTimestamp, colDurationMS, "request_id", colSessionID,
	colUserID, colUserEmail, colPersona, colToolName, colToolkitKind,
	"toolkit_name", colConnection, colPurpose, "parameters", colSuccess, colErrorMessage, colErrorCategory,
	"created_date", "response_chars", "request_chars", "content_blocks",
	"transport", colSource, "enrichment_applied", "enrichment_tokens_full", "enrichment_tokens_dedup",
	"enrichment_mode", "enrichment_match_kind", "authorized",
	colEventKind, "call_site", "handlers", "personas",
	colAllowedBy, colSignedInEmail, colSignedInSub, colFeedback,
	"arguments_not_kept", colAPIKey, colSecrets,
}

// nullWhenEmpty are the inserted columns that hold NULL, not "", for an event
// that says nothing of them.
var nullWhenEmpty = []string{colAllowedBy, colSignedInEmail, colSignedInSub, colFeedback}

// maxRowsPerInsert keeps one statement under PostgreSQL's 65,535 parameters.
const maxRowsPerInsert = 1000

// keepRow leaves the row that is there; keepEnding writes how a call's work
// ended over the row made when it was handed over.
const (
	keepRow    = ` ON CONFLICT (id, created_date) DO NOTHING`
	keepEnding = ` ON CONFLICT (id, created_date) DO UPDATE SET
		duration_ms = EXCLUDED.duration_ms, parameters = EXCLUDED.parameters, success = EXCLUDED.success,
		error_message = EXCLUDED.error_message, error_category = EXCLUDED.error_category,
		response_chars = EXCLUDED.response_chars, content_blocks = EXCLUDED.content_blocks`
)

// Log records an audit event. A background export is recorded when it is handed
// over and again under the same id when its work ends, in either order: the row
// keeps how the work ended (audit.Event.WorkEnded).
func (s *Store) Log(ctx context.Context, event audit.Event) error {
	return s.LogBatch(ctx, []audit.Event{event})
}

// LogBatch records events in as few statements as they fit, each as Log records
// it. After an error some may be stored; recording the same events again stores
// each once. The error is an audit.ErrUnavailable when the database was not
// taking statements.
func (s *Store) LogBatch(ctx context.Context, events []audit.Event) error {
	// The endings go last, so a call handed over and ended in one batch keeps
	// how it ended.
	started, ended := make([]audit.Event, 0, len(events)), make([]audit.Event, 0)
	for _, e := range events {
		if e.WorkEnded {
			ended = append(ended, e)
		} else {
			started = append(started, e)
		}
	}
	if err := s.insert(ctx, started, keepRow); err != nil {
		return err
	}
	return s.insert(ctx, lastOfEach(ended), keepEnding)
}

// lastOfEach drops an event another one of the same row follows: a statement
// may write over a row once.
func lastOfEach(events []audit.Event) []audit.Event {
	type row struct{ id, day string }
	seen := make(map[row]bool, len(events))
	out := make([]audit.Event, 0, len(events))
	for _, e := range slices.Backward(events) {
		at := row{e.ID, createdDate(e)}
		if !seen[at] {
			seen[at] = true
			out = append(out, e)
		}
	}
	slices.Reverse(out)
	return out
}

func (s *Store) insert(ctx context.Context, events []audit.Event, onConflict string) error {
	for rows := range slices.Chunk(events, maxRowsPerInsert) {
		var args []any
		for _, e := range rows {
			args = append(args, insertedValues(e)...)
		}
		if _, err := s.db.ExecContext(ctx, buildInsert(len(rows), onConflict), args...); err != nil {
			if dbunavailable.Is(err) {
				return fmt.Errorf("inserting audit log: %w: %w", audit.ErrUnavailable, err)
			}
			return fmt.Errorf("inserting audit log: %w", err)
		}
	}
	return nil
}

// buildInsert is the statement that writes rows events.
func buildInsert(rows int, onConflict string) string {
	tuples := make([]string, 0, rows)
	n := 0
	for range rows {
		values := make([]string, 0, len(insertedColumns))
		for _, col := range insertedColumns {
			n++
			value := "$" + strconv.Itoa(n)
			if slices.Contains(nullWhenEmpty, col) {
				value = "NULLIF(" + value + ", '')"
			}
			values = append(values, value)
		}
		tuples = append(tuples, "("+strings.Join(values, ", ")+")")
	}
	return "INSERT INTO audit_logs (" + strings.Join(insertedColumns, ", ") + ") VALUES " + strings.Join(tuples, ", ") + onConflict
}

func createdDate(e audit.Event) string { return e.Timestamp.Format("2006-01-02") }

// insertedValues is an event as insertedColumns takes it.
func insertedValues(event audit.Event) []any {
	params, err := json.Marshal(event.Parameters)
	if err != nil {
		params = []byte("{}")
	}
	return storable([]any{
		event.ID,
		event.Timestamp,
		event.DurationMS,
		event.RequestID,
		event.SessionID,
		event.UserID,
		event.UserEmail,
		event.Persona,
		event.ToolName,
		event.ToolkitKind,
		event.ToolkitName,
		event.Connection,
		event.Purpose,
		storableJSON(params),
		event.Success,
		event.ErrorMessage,
		event.ErrorCategory,
		createdDate(event),
		event.ResponseChars,
		event.RequestChars,
		event.ContentBlocks,
		event.Transport,
		event.Source,
		event.EnrichmentApplied,
		event.EnrichmentTokensFull,
		event.EnrichmentTokensDedup,
		event.EnrichmentMode,
		event.EnrichmentMatchKind,
		event.Authorized,
		string(event.EventKind),
		pq.Array(event.CallSite),
		handlersJSON(event.Handlers),
		nullableArray(event.Personas),
		event.AllowedBy,
		event.SignedInEmail,
		event.SignedInSubject,
		event.FeedbackPrompt,
		event.ArgumentsNotKept,
		event.KeyName,
		pq.Array(append([]string{}, event.Secrets...)),
	})
}

// Verify interface compliance.
var _ audit.BatchLogger = (*Store)(nil)
