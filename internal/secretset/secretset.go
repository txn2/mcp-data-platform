// Package secretset is the one write-only setter by which someone who is not
// an administrator stores a secret (#3116, #3129): an application's script
// storing a value a person entered, and the person an administrator named
// setting a mailbox's password.
//
// It takes a value, hands it to the target that seals it with the platform's
// rest key set (the same one the admin routes use), and answers only that a
// value is set, who set it and when. Its audit row names the target and the
// actor, never the value. Nothing it returns, logs or records holds the value.
package secretset

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// MaxValueBytes bounds a value: a password, an API key or a key file.
const MaxValueBytes = 64 * 1024

// ToolName names the audit rows a set writes.
const ToolName = "secret_set"

// ErrInvalid wraps every refusal of a value, which a surface answers as a
// bad request.
var ErrInvalid = errors.New("invalid secret value")

// Receipt is all a set answers: that a value is held, by whom and since
// when.
type Receipt struct {
	Set   bool      `json:"set"`
	SetBy string    `json:"set_by" example:"lee@example.com"`
	SetAt time.Time `json:"set_at"`
}

// Target is where one value goes: Store seals and keeps it, and Kind and
// Name say what it is for the audit row.
type Target interface {
	Store(ctx context.Context, value, actor string, at time.Time) error
	Kind() string
	Name() string
}

// Setter sets values and records each set.
type Setter struct {
	// Audit records each set; nil records none.
	Audit middleware.AuditLogger
	// Source is the surface the set came through: portal, or script for a
	// run's platform.secret_put.
	Source string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Check refuses a value no target holds: empty, past MaxValueBytes, not UTF-8
// or holding NUL. The refusal never repeats the value.
func Check(value string) error {
	switch {
	case value == "":
		return fmt.Errorf("the value is empty: %w", ErrInvalid)
	case len(value) > MaxValueBytes:
		return fmt.Errorf("the value is longer than %d bytes: %w", MaxValueBytes, ErrInvalid)
	case !utf8.ValidString(value) || strings.ContainsRune(value, 0):
		return fmt.Errorf("the value must be text without NUL characters: %w", ErrInvalid)
	}
	return nil
}

// Set stores value at t for actor and records it. The receipt is the
// answer; the error, when there is one, is the target's refusal, which never
// holds the value.
func (s Setter) Set(ctx context.Context, t Target, value, actor string) (Receipt, error) {
	if err := Check(value); err != nil {
		s.record(ctx, t, actor, err)
		return Receipt{}, err
	}
	at := s.now()
	err := t.Store(ctx, value, actor, at)
	s.record(ctx, t, actor, err)
	if err != nil {
		return Receipt{}, err //nolint:wrapcheck // Target is this package's contract; its refusal is the message the caller renders
	}
	return Receipt{Set: true, SetBy: actor, SetAt: at}, nil
}

func (s Setter) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// DeleteToolName names the audit rows a removal writes.
const DeleteToolName = "secret_delete"

// Removed records that actor removed what t names, with the removal's
// outcome.
func (s Setter) Removed(ctx context.Context, t Target, actor string, opErr error) {
	s.write(ctx, DeleteToolName, t, actor, opErr)
}

// record writes one audit row: what was set and by whom, never the value.
func (s Setter) record(ctx context.Context, t Target, actor string, opErr error) {
	s.write(ctx, ToolName, t, actor, opErr)
}

// write records one set or removal.
func (s Setter) write(ctx context.Context, tool string, t Target, actor string, opErr error) {
	if s.Audit == nil {
		return
	}
	ev := middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: s.now(), ToolName: tool, Source: s.Source, Transport: "http",
		Authorized: true, Success: opErr == nil, UserID: actor, UserEmail: actor,
		Parameters: map[string]any{"kind": t.Kind(), "name": t.Name()},
	}
	if opErr != nil {
		ev.ErrorMessage = opErr.Error()
	}
	if err := s.Audit.Log(ctx, ev); err != nil {
		slog.WarnContext(ctx, "secret set: recording the audit row failed", "kind", t.Kind(), "error", logsan.SanitizeForLog(err.Error()))
	}
}
