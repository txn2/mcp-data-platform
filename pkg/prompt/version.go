package prompt

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// ErrVersionConflict marks a version write rejected because the prompt or
// version state changed underneath the caller (a draft already resolved, a
// prompt retired, an edit racing an approval). REST handlers map it to 409;
// any other store error is an internal failure.
var ErrVersionConflict = errors.New("prompt version conflict")

// Version status constants. A version row is the immutable snapshot of a
// prompt's reviewable substance at one mutation:
//
//   - draft: a proposed edit to an approved shared prompt, awaiting admin
//     approval; the live prompt row continues to serve the previously applied
//     snapshot.
//   - applied: the snapshot was applied to the live row (either directly, for
//     edits that need no review, or via ApproveVersion). The version the live
//     row currently serves is Prompt.Version; older applied rows are history.
//   - superseded: a draft that was still pending when a different draft was
//     approved; kept for history, never applicable.
//   - rejected: a draft an admin explicitly rejected.
const (
	VersionStatusDraft      = "draft"
	VersionStatusApplied    = "applied"
	VersionStatusSuperseded = "superseded"
	VersionStatusRejected   = "rejected"
)

// Version is one immutable snapshot of a prompt's versioned fields (content,
// display name, description, arguments, tags), with the author who produced it
// and the approval stamp bound to this specific version. Approval stamps on a
// version never change once set: approving v5 does not alter the recorded
// approval of v4.
type Version struct {
	ID          string     `json:"id" example:"ver_a1b2c3d4"`
	PromptID    string     `json:"prompt_id" example:"prompt_a1b2c3d4"`
	Version     int        `json:"version" example:"4"`
	DisplayName string     `json:"display_name" example:"Daily Sales Report"`
	Description string     `json:"description" example:"Generate a daily sales summary by region"`
	Content     string     `json:"content" example:"Analyze sales data for {{date}} grouped by region."`
	Arguments   []Argument `json:"arguments"`
	Tags        []string   `json:"tags" example:"sales,reporting"`
	Author      string     `json:"author" example:"jane@example.com"`
	Status      string     `json:"status" example:"applied"`
	ApprovedBy  string     `json:"approved_by,omitempty" example:"admin@example.com"`
	ApprovedAt  *time.Time `json:"approved_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at" example:"2026-06-12T14:30:00Z"`
	// Note is what the version changed, as its author put it, and Refusal why
	// it was refused (#3428).
	Note      string     `json:"note,omitempty" example:"Asks for the length"`
	Refusal   string     `json:"refusal,omitempty" example:"Name the table it reads."`
	RefusedBy string     `json:"refused_by,omitempty" example:"admin@example.com"`
	RefusedAt *time.Time `json:"refused_at,omitempty"`
}

// VersionStore is the optional versioning capability of a prompt store. The
// PostgreSQL store implements it; a store without it (some tests) degrades to
// unversioned updates via ApplyEdit's fallback. All write methods are
// transactional with the prompts row they touch.
type VersionStore interface {
	// UpdateWithVersion persists p like Store.Update and, when any versioned
	// snapshot field (content, display name, description, arguments, tags)
	// differs from the stored row, records a new applied version authored by
	// author and advances p.Version to it.
	UpdateWithVersion(ctx context.Context, p *Prompt, author string) error

	// CreateDraftVersion snapshots proposed as a new draft version of the
	// prompt without touching the live row, returning the new version number.
	// Only its text and values wait: approving it leaves the name, description
	// and tags the prompt has by then.
	CreateDraftVersion(ctx context.Context, promptID string, proposed *Prompt, author string) (int, error)

	// ListVersions returns every version of the prompt, newest first.
	ListVersions(ctx context.Context, promptID string) ([]Version, error)

	// GetVersion returns one version with its full content, or nil, nil when
	// the prompt has no such version.
	GetVersion(ctx context.Context, promptID string, version int) (*Version, error)

	// ApproveVersion applies draft version's snapshot to the live prompt row,
	// marks the prompt approved with approver's stamp, binds the same stamp to
	// the version row (status applied), and supersedes any other pending
	// drafts. Returns the updated prompt.
	ApproveVersion(ctx context.Context, promptID string, version int, approver string) (*Prompt, error)

	// RejectVersion marks a pending draft version rejected by whom and why,
	// leaving the live prompt row untouched.
	RejectVersion(ctx context.Context, promptID string, version int, by, reason string) error
}

// RequestStore is the optional capability of a prompt store to change where a
// prompt is and who asked for that, and nothing else of it.
type RequestStore interface {
	// ChangeRequest gives change the prompt as it is now, while nobody else
	// writes it, and saves its scope, its status and its request. The text and
	// the rest that change may have set are not saved. A change that approves a
	// request needs the version the caller has read in ctx (see
	// ApprovesRequest).
	ChangeRequest(ctx context.Context, id string, change func(p *Prompt) error) error
}

// ApprovesRequest reports whether a write answers the request that waits for a
// prompt by giving it to others. It needs the version somebody has read in its
// context (basedon), whichever route or tool it comes from: a store refuses it
// otherwise with Unread.
func ApprovesRequest(before, after *Prompt) bool {
	return before.ReviewRequested && before.Scope == ScopePersonal && after.Scope != ScopePersonal
}

// Unread refuses to approve p for somebody who does not say which version of it
// they read.
func Unread(p *Prompt) *basedon.NewerError {
	out := &basedon.NewerError{
		Of: "The prompt", Asked: p.RequestedVersion, Current: p.Version, At: p.UpdatedAt,
		Says: "Read the prompt first and send the version you read with your answer. Nothing was changed.",
	}
	if p.RequestedVersion != 0 && p.RequestedVersion != p.Version {
		out.Says = "The prompt was changed after it was offered. Read the newer text first, then approve it. Nothing was changed."
	}
	return out
}

// NotAsRead is what an assistant is told when err refuses its change because the
// prompt is not as it was read, or waits for a person who read it; "" for any
// other error.
func NotAsRead(err error) string {
	if _, ok := errors.AsType[*basedon.NewerError](err); ok {
		return "a request to offer this prompt to others waits for an administrator, who reads the prompt and answers on its page in the portal; nothing was changed"
	}
	if stale, ok := errors.AsType[*basedon.StaleError](err); ok {
		return "nothing was changed: " + stale.Error() + "; get the prompt again and repeat the change"
	}
	return ""
}

// ChangeRequest changes the request of a prompt through store. A store that is
// no RequestStore saves the whole prompt as it was read.
func ChangeRequest(ctx context.Context, store Store, id string, change func(p *Prompt) error) error {
	if s, ok := store.(RequestStore); ok {
		if err := s.ChangeRequest(ctx, id, change); err != nil {
			return fmt.Errorf("changing the request of a prompt: %w", err)
		}
		return nil
	}
	p, err := store.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("reading the prompt: %w", err)
	}
	if p == nil {
		return fmt.Errorf("prompt %s not found", id)
	}
	if err := change(p); err != nil {
		return err
	}
	if err := store.Update(ctx, p); err != nil {
		return fmt.Errorf("saving the prompt: %w", err)
	}
	return nil
}

// Usage is the audit-derived usage rollup for one prompt: how many times it
// was served (prompts/get or manage_prompt use) within the audit retention
// window, and when it was last served. A prompt that was never served has no
// entry in a usage map.
type Usage struct {
	RunCount  int64      `json:"run_count" example:"37"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`
}

// UsageReader reports serve-derived usage for a set of prompt IDs. The audit
// store implements it by aggregating prompt_serve audit events; prompts absent
// from the returned map have never been served (within retention).
type UsageReader interface {
	PromptUsage(ctx context.Context, promptIDs []string) (map[string]Usage, error)
}
