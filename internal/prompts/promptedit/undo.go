package promptedit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// undoKind is a change of who has prompts, where they are, or whether they are
// in use. It holds nothing of their text.
const undoKind = "prompts"

// state is what such a change replaced for one prompt.
type state struct {
	ID string `json:"id"`
	// After is when the change was made: a later one keeps the restore out.
	After time.Time `json:"after"`

	Owner             string     `json:"owner"`
	Scope             string     `json:"scope"`
	Personas          []string   `json:"personas"`
	Enabled           bool       `json:"enabled"`
	Status            string     `json:"status"`
	ApprovedBy        string     `json:"approved_by"`
	ApprovedAt        *time.Time `json:"approved_at"`
	DeprecatedAt      *time.Time `json:"deprecated_at"`
	SupersededBy      string     `json:"superseded_by"`
	SupersededByID    string     `json:"superseded_by_id"`
	CollectionID      string     `json:"collection_id"`
	ReviewRequested   bool       `json:"review_requested"`
	RequestedScope    string     `json:"requested_scope"`
	RequestedPersonas []string   `json:"requested_personas"`
	RequestMessage    string     `json:"request_message"`
	RequestedBy       string     `json:"requested_by"`
	RequestedAt       *time.Time `json:"requested_at"`
	RequestedVersion  int        `json:"requested_version"`
	// ShareID is the share the change made for the owner there was.
	ShareID string `json:"share_id,omitempty"`
}

func stateOf(p *prompt.Prompt) *state {
	return &state{
		ID: p.ID, Owner: p.OwnerEmail, Scope: p.Scope, Personas: p.Personas, Enabled: p.Enabled, Status: p.Status,
		ApprovedBy: p.ApprovedBy, ApprovedAt: p.ApprovedAt, DeprecatedAt: p.DeprecatedAt,
		SupersededBy: p.SupersededBy, SupersededByID: p.SupersededByID, CollectionID: p.CollectionID,
		ReviewRequested: p.ReviewRequested, RequestedScope: p.RequestedScope, RequestedPersonas: p.RequestedPersonas,
		RequestMessage: p.RequestMessage, RequestedBy: p.RequestedBy, RequestedAt: p.RequestedAt,
		RequestedVersion: p.RequestedVersion,
	}
}

// step is a change as it is kept.
type step struct {
	// Admin is a change only an administrator may make, or take back.
	Admin   bool    `json:"admin"`
	Prompts []state `json:"prompts"`
}

// keep makes the step that takes a change back. A change that cannot be taken
// back was still made, so a failure here is only logged.
func (s *Service) keep(ctx context.Context, a Actor, action string, was []state) *undo.Ticket {
	if s.Steps == nil || len(was) == 0 || action == ActionDelete {
		return nil
	}
	t, err := s.Steps.Keep(ctx, s.DB, undo.Step{
		Kind: undoKind, Subject: action, By: a.Email, Before: step{Admin: a.Admin, Prompts: was},
	})
	if err != nil {
		slog.ErrorContext(ctx, "keeping what a change of prompts replaced failed", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return t
}

// Register names how a change of prompts is taken back.
func (s *Service) Register(steps *undo.Steps) {
	s.Steps = steps
	steps.Register(undoKind, undo.Route("PATCH", "/api/v1/portal/prompts/{id}"), s.mayRestore, s.restore)
}

const restoreQuery = `
UPDATE prompts SET owner_email = $3, scope = $4, personas = $5, enabled = $6, status = $7, approved_by = $8, approved_at = $9,
       deprecated_at = $10, superseded_by = $11, superseded_by_id = (SELECT o.id FROM prompts o WHERE o.id::text = $12),
       collection_id = (SELECT c.id FROM prompt_collections c WHERE c.id::text = $13),
       review_requested = $14, requested_scope = $15, requested_personas = $16, request_message = $17, requested_by = $18, requested_at = $19,
       requested_version = $20, updated_at = NOW()
 WHERE id = $1 AND updated_at = $2`

// mayRestore lets an administrator take an administrator's change back, and an
// owner their own.
func (s *Service) mayRestore(ctx context.Context, by, _ string, before json.RawMessage) error {
	var was step
	if err := json.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("reading what a change of prompts replaced: %w", err)
	}
	if was.Admin {
		if s.IsAdmin == nil || !s.IsAdmin(ctx) {
			return undo.ErrNotAllowed
		}
		return nil
	}
	for _, p := range was.Prompts {
		pr, err := s.Store.GetByID(ctx, p.ID)
		if err != nil {
			return fmt.Errorf("reading the prompt: %w", err)
		}
		if pr != nil && !strings.EqualFold(pr.OwnerEmail, by) {
			return undo.ErrNotAllowed
		}
	}
	return nil
}

// restore puts every prompt of a step back, or none.
func (s *Service) restore(ctx context.Context, by, _ string, before json.RawMessage) error {
	var was step
	if err := json.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("reading what a change of prompts replaced: %w", err)
	}
	now, err := s.current(ctx, was, by)
	if err != nil {
		return err
	}
	if err := s.restoreAll(ctx, was.Prompts); err != nil {
		return err
	}
	for i, p := range was.Prompts {
		s.unshare(ctx, p.ShareID)
		if after, err := s.fresh(ctx, p.ID); err == nil {
			s.serve(now[i], after)
		}
	}
	return nil
}

// current reads the prompts of a step, which by must still own when no
// administrator made it.
func (s *Service) current(ctx context.Context, was step, by string) ([]*prompt.Prompt, error) {
	now := make([]*prompt.Prompt, len(was.Prompts))
	for i, p := range was.Prompts {
		pr, err := s.Store.GetByID(ctx, p.ID)
		if err != nil {
			return nil, fmt.Errorf("reading the prompt: %w", err)
		}
		if pr == nil || !was.Admin && !strings.EqualFold(pr.OwnerEmail, by) {
			return nil, undo.ErrChanged
		}
		now[i] = pr
	}
	return now, nil
}

// unshare ends the share a change made, if it made one.
func (s *Service) unshare(ctx context.Context, id string) {
	if id == "" {
		return
	}
	if err := s.Shares.Revoke(ctx, id); err != nil {
		slog.ErrorContext(ctx, "revoking the share of a change that was taken back failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}

func (s *Service) restoreAll(ctx context.Context, was []state) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("taking a change of prompts back: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, p := range was {
		if err := restoreOne(ctx, tx, p); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("taking a change of prompts back: %w", err)
	}
	return nil
}

func restoreOne(ctx context.Context, tx *sql.Tx, p state) error {
	res, err := tx.ExecContext(ctx, restoreQuery, p.ID, p.After, p.Owner, p.Scope, pq.Array(p.Personas), p.Enabled, p.Status,
		p.ApprovedBy, p.ApprovedAt, p.DeprecatedAt, p.SupersededBy, p.SupersededByID, p.CollectionID,
		p.ReviewRequested, p.RequestedScope, pq.Array(p.RequestedPersonas), p.RequestMessage, p.RequestedBy, p.RequestedAt, p.RequestedVersion)
	if isUnique(err) {
		return undo.ErrChanged // somebody took the name meanwhile
	}
	if err != nil {
		return fmt.Errorf("taking a change of prompts back: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return undo.ErrChanged
	}
	return nil
}

func isUnique(err error) bool {
	var refused *pq.Error
	return errors.As(err, &refused) && refused.Code == "23505"
}
