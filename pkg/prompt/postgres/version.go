package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// Compile-time check: the PostgreSQL store provides prompt versioning.
var _ prompt.VersionStore = (*Store)(nil)

// versionColumns is the column list read by every prompt_versions SELECT,
// mirrored by scanVersion so the scan order cannot drift from the query.
const versionColumns = `id, prompt_id, version, display_name, description, content,
	arguments, tags, author, status, approved_by, approved_at, created_at,
	note, refusal, refused_by, refused_at, text_only`

// versionSelect is the base SELECT for the version columns.
const versionSelect = "SELECT " + versionColumns + " FROM prompt_versions"

// scanVersion reads one row in versionColumns order into a Version.
func scanVersion(sc rowScanner) (*prompt.Version, error) {
	v, _, err := scanDraft(sc)
	return v, err
}

// scanDraft is scanVersion that also tells whether only the text and the
// values of a draft wait. A draft of the release before holds a new name,
// description and tags too.
func scanDraft(sc rowScanner) (v *prompt.Version, textOnly bool, err error) {
	v = &prompt.Version{}
	var argsJSON []byte
	err = sc.Scan(&v.ID, &v.PromptID, &v.Version, &v.DisplayName, &v.Description,
		&v.Content, &argsJSON, pq.Array(&v.Tags), &v.Author, &v.Status,
		&v.ApprovedBy, &v.ApprovedAt, &v.CreatedAt,
		&v.Note, &v.Refusal, &v.RefusedBy, &v.RefusedAt, &textOnly)
	if err != nil {
		return nil, false, fmt.Errorf("scanning prompt version row: %w", err)
	}
	if err := json.Unmarshal(argsJSON, &v.Arguments); err != nil {
		return nil, false, fmt.Errorf("unmarshal version arguments: %w", err)
	}
	if v.Arguments == nil {
		v.Arguments = []prompt.Argument{}
	}
	if v.Tags == nil {
		v.Tags = []string{}
	}
	return v, textOnly, nil
}

// versionInsert carries one prompt_versions INSERT: the snapshot source, its
// author, the row status, and an optional approval stamp bound to the row.
type versionInsert struct {
	PromptID   string
	Version    int
	Snapshot   *prompt.Prompt
	Author     string
	Status     string
	ApprovedBy string
	ApprovedAt *time.Time
}

// insertVersionRow snapshots the versioned fields of ins.Snapshot as one
// immutable prompt_versions row within the caller's transaction.
func insertVersionRow(ctx context.Context, tx *sql.Tx, ins versionInsert) error {
	argsJSON, err := json.Marshal(ins.Snapshot.Arguments)
	if err != nil {
		return fmt.Errorf("marshal version arguments: %w", err)
	}
	tags := ins.Snapshot.Tags
	if tags == nil {
		tags = []string{}
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO prompt_versions (prompt_id, version, display_name, description,
		                             content, arguments, tags, author, status,
		                             approved_by, approved_at, by_agent, note, text_only)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		ins.PromptID, ins.Version, ins.Snapshot.DisplayName, ins.Snapshot.Description,
		ins.Snapshot.Content, argsJSON, pq.Array(tags), ins.Author, ins.Status,
		ins.ApprovedBy, ins.ApprovedAt, producedby.ByAgent(ctx), ins.Snapshot.Note, ins.Status == prompt.VersionStatusDraft,
	)
	if err != nil {
		return fmt.Errorf("insert prompt version: %w", err)
	}
	return nil
}

// lockPromptStatus locks the prompt row for the transaction and returns its
// current status, mapping a missing row to a not-found error.
func lockPromptStatus(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM prompts WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("prompt %s not found", id)
	}
	if err != nil {
		return "", fmt.Errorf("lock prompt: %w", err)
	}
	return status, nil
}

// lockPrompt locks and returns the full prompt row for the transaction, or an
// error when the prompt does not exist.
func lockPrompt(ctx context.Context, tx *sql.Tx, id string) (*prompt.Prompt, error) {
	p, err := scanPrompt(tx.QueryRowContext(ctx, promptSelect+` WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("prompt %s not found", id)
	}
	if err != nil {
		return nil, fmt.Errorf("lock prompt: %w", err)
	}
	return p, nil
}

// nextVersionNumber allocates the next version number for a prompt. Callers
// hold the prompt row lock, which serializes allocation. GREATEST guards a row
// whose live version somehow exceeds its history (no snapshot rows).
func nextVersionNumber(ctx context.Context, tx *sql.Tx, promptID string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `
		SELECT GREATEST(COALESCE(MAX(pv.version), 0),
		                (SELECT version FROM prompts WHERE id = $1)) + 1
		  FROM prompt_versions pv WHERE pv.prompt_id = $1`, promptID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("next version number: %w", err)
	}
	return n, nil
}

// stampApproval names who approved the version in use, when this write
// approved the prompt: for the first time, or again after its text changed. A
// version keeps the approver it has, and an undo, which brings back an earlier
// approval, names nobody.
func stampApproval(ctx context.Context, tx *sql.Tx, before, p *prompt.Prompt) error {
	if p.Status != prompt.StatusApproved || (before.Status == prompt.StatusApproved && !approvedLater(before, p)) {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE prompt_versions
		   SET approved_by = $2, approved_at = $3
		 WHERE prompt_id = $1
		   AND version = (SELECT version FROM prompts WHERE id = $1)
		   AND approved_at IS NULL`,
		p.ID, p.ApprovedBy, p.ApprovedAt)
	if err != nil {
		return fmt.Errorf("stamp version approval: %w", err)
	}
	return nil
}

// approvedLater tells whether p was approved after before was. The database
// keeps microseconds, so a time that was only read back is no later one.
func approvedLater(before, p *prompt.Prompt) bool {
	if p.ApprovedAt == nil || before.ApprovedAt == nil {
		return p.ApprovedAt != nil
	}
	return p.ApprovedAt.Truncate(time.Microsecond).After(*before.ApprovedAt)
}

// requireUngated re-validates the review gate against the row as locked in
// this transaction. Callers decide gating from an earlier unlocked read; if
// the prompt was approved between that read and the write (an edit racing an
// approval), applying the edit here would slip unreviewed content into an
// approved shared prompt and overwrite the fresh approval with stale state,
// so the write is rejected as a conflict for the caller to re-read and retry.
func requireUngated(locked, p *prompt.Prompt) error {
	if prompt.RequiresReview(locked, p) {
		return fmt.Errorf("prompt %s was approved while this edit was in flight; re-read and retry (content changes to an approved shared prompt require review): %w",
			p.ID, prompt.ErrVersionConflict)
	}
	return nil
}

// checkBase refuses a change that began from an older state of the prompt than
// the locked one. Who made the newer one is the author of the version written
// with it, and unknown for a change that made none.
func checkBase(ctx context.Context, tx *sql.Tx, locked *prompt.Prompt) error {
	current, by := locked.BaseVersion(), ""
	if from, ok := basedon.Version(ctx); ok && from != current {
		err := tx.QueryRowContext(ctx, `
			SELECT author FROM prompt_versions
			 WHERE prompt_id = $1 AND created_at >= $2 ORDER BY version DESC LIMIT 1`, locked.ID, locked.UpdatedAt).Scan(&by)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("reading who changed the prompt: %w", err)
		}
	}
	if err := basedon.Check(ctx, current, by, locked.UpdatedAt); err != nil {
		return fmt.Errorf("prompt %s: %w", locked.ID, err)
	}
	return nil
}

// UpdateWithVersion persists p like Update and, when any versioned snapshot
// field changed against the stored row, records a new applied version authored
// by author and advances p.Version to it. System rows are written without
// versioning (config mirrors). The review gate is re-validated under the row
// lock (see requireUngated).
func (s *Store) UpdateWithVersion(ctx context.Context, p *prompt.Prompt, author string) error {
	normalizeSlices(p)
	indexedChanged := false
	if err := s.withTx(ctx, "update prompt with version", func(tx *sql.Tx) error {
		before, err := lockPrompt(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if err := checkBase(ctx, tx, before); err != nil {
			return err
		}
		if err := checkRequested(ctx, tx, before, p); err != nil {
			return err
		}
		if err := requireUngated(before, p); err != nil {
			return err
		}
		indexedChanged = indexTextChanged(before, p)
		if err := recordChange(ctx, tx, before, p, author); err != nil {
			return err
		}
		if err := updateTx(ctx, tx, p); err != nil {
			return err
		}
		return stampApproval(ctx, tx, before, p)
	}); err != nil {
		return err
	}
	if indexedChanged {
		s.index.NotifyWrite(ctx, p.ID)
	}
	return nil
}

// recordChange records p as its newest version and advances p.Version to it,
// when a versioned field changed and p is no system row.
func recordChange(ctx context.Context, tx *sql.Tx, before, p *prompt.Prompt, author string) error {
	if !prompt.SnapshotChanged(before, p) || p.Source == prompt.SourceSystem {
		return nil
	}
	n, err := nextVersionNumber(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	p.Version = n
	return insertVersionRow(ctx, tx, versionInsert{
		PromptID: p.ID, Version: n, Snapshot: p,
		Author: author, Status: prompt.VersionStatusApplied,
	})
}

// CreateDraftVersion snapshots proposed's versioned fields as a new draft
// version of the prompt without touching the live row, returning the new
// version number. System rows are read-only config mirrors and refuse drafts.
func (s *Store) CreateDraftVersion(ctx context.Context, promptID string, proposed *prompt.Prompt, author string) (int, error) {
	var n int
	err := s.withTx(ctx, "create draft version", func(tx *sql.Tx) error {
		locked, err := lockPrompt(ctx, tx, promptID)
		if err != nil {
			return err
		}
		if locked.Source == prompt.SourceSystem {
			return fmt.Errorf("prompt %s is a read-only system prompt and cannot have draft versions: %w",
				promptID, prompt.ErrVersionConflict)
		}
		if err := checkBase(ctx, tx, locked); err != nil {
			return err
		}
		n, err = nextVersionNumber(ctx, tx, promptID)
		if err != nil {
			return err
		}
		return insertVersionRow(ctx, tx, versionInsert{
			PromptID: promptID, Version: n, Snapshot: proposed,
			Author: author, Status: prompt.VersionStatusDraft,
		})
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// ListVersions returns every version of the prompt, newest first.
func (s *Store) ListVersions(ctx context.Context, promptID string) ([]prompt.Version, error) {
	rows, err := s.db.QueryContext(ctx,
		versionSelect+` WHERE prompt_id = $1 ORDER BY version DESC`, promptID)
	if err != nil {
		return nil, fmt.Errorf("list prompt versions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []prompt.Version
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate prompt versions: %w", err)
	}
	return out, nil
}

// GetVersion returns one version with its full content, or nil, nil when the
// prompt has no such version.
func (s *Store) GetVersion(ctx context.Context, promptID string, version int) (*prompt.Version, error) {
	v, err := scanVersion(s.db.QueryRowContext(ctx,
		versionSelect+` WHERE prompt_id = $1 AND version = $2`, promptID, version))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // VersionStore contract: nil, nil means not found
	}
	if err != nil {
		return nil, fmt.Errorf("get prompt version: %w", err)
	}
	return v, nil
}

// getVersionTx reads one version row within the caller's transaction, mapping
// a missing row to nil, nil.
func getVersionTx(ctx context.Context, tx *sql.Tx, promptID string, version int) (v *prompt.Version, textOnly bool, err error) {
	v, textOnly, err = scanDraft(tx.QueryRowContext(ctx,
		versionSelect+` WHERE prompt_id = $1 AND version = $2 FOR UPDATE`, promptID, version))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get prompt version: %w", err)
	}
	return v, textOnly, nil
}

// lockApprovableDraft locks and returns the prompt and the pending draft
// version to approve, rejecting a retired prompt, a missing version, or a
// version that is not a pending draft.
func lockApprovableDraft(ctx context.Context, tx *sql.Tx, promptID string, version int) (*prompt.Prompt, *prompt.Version, error) {
	p, err := lockPrompt(ctx, tx, promptID)
	if err != nil {
		return nil, nil, err
	}
	if p.Status != prompt.StatusApproved && p.Status != prompt.StatusDraft {
		return nil, nil, fmt.Errorf("cannot approve a version of a %s prompt: %w", p.Status, prompt.ErrVersionConflict)
	}
	v, textOnly, err := getVersionTx(ctx, tx, promptID, version)
	if err != nil {
		return nil, nil, err
	}
	if v == nil {
		return nil, nil, fmt.Errorf("prompt %s has no version %d: %w", promptID, version, prompt.ErrVersionConflict)
	}
	if v.Status != prompt.VersionStatusDraft {
		return nil, nil, fmt.Errorf("version %d is %s, not a pending draft: %w", version, v.Status, prompt.ErrVersionConflict)
	}
	if textOnly {
		v.DisplayName, v.Description, v.Tags = p.DisplayName, p.Description, p.Tags
	}
	return p, v, nil
}

// applyDraftSnapshot copies the draft's versioned fields onto the live prompt
// and stamps the approval.
func applyDraftSnapshot(p *prompt.Prompt, v *prompt.Version, approver string, now time.Time) {
	p.DisplayName, p.Description, p.Content = v.DisplayName, v.Description, prompt.Braced(v.Content, v.Arguments)
	p.Arguments = v.Arguments
	p.Tags = v.Tags
	p.Version = v.Version
	p.Status = prompt.StatusApproved
	p.ApprovedBy = approver
	p.ApprovedAt = &now
}

// ApproveVersion applies draft version's snapshot to the live prompt row,
// marks the prompt approved with approver's stamp, binds the same stamp to the
// version row, and supersedes any other pending drafts. Returns the updated
// prompt.
func (s *Store) ApproveVersion(ctx context.Context, promptID string, version int, approver string) (*prompt.Prompt, error) {
	var (
		out            *prompt.Prompt
		indexedChanged bool
	)
	err := s.withTx(ctx, "approve version", func(tx *sql.Tx) error {
		p, v, err := lockApprovableDraft(ctx, tx, promptID, version)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		before := *p
		applyDraftSnapshot(p, v, approver, now)
		indexedChanged = indexTextChanged(&before, p)
		if err := updateTx(ctx, tx, p); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE prompt_versions SET status = $3, approved_by = $4, approved_at = $5,
			       display_name = $6, description = $7, tags = $8, content = $9
			 WHERE prompt_id = $1 AND version = $2`,
			promptID, version, prompt.VersionStatusApplied, approver, now,
			p.DisplayName, p.Description, pq.Array(p.Tags), p.Content); err != nil {
			return fmt.Errorf("stamp approved version: %w", err)
		}
		// Any other draft was proposed against a snapshot that is no longer
		// current; keep it in history but take it out of the pending queue.
		if _, err := tx.ExecContext(ctx, `
			UPDATE prompt_versions SET status = $3
			 WHERE prompt_id = $1 AND status = $2`,
			promptID, prompt.VersionStatusDraft, prompt.VersionStatusSuperseded); err != nil {
			return fmt.Errorf("supersede stale drafts: %w", err)
		}
		out = p
		return nil
	})
	if err != nil {
		return nil, err
	}
	if indexedChanged {
		s.index.NotifyWrite(ctx, promptID)
	}
	return out, nil
}

// RejectVersion marks a pending draft version rejected, leaving the live
// prompt row untouched.
func (s *Store) RejectVersion(ctx context.Context, promptID string, version int, by, reason string) error {
	return s.withTx(ctx, "reject version", func(tx *sql.Tx) error {
		if _, err := lockPromptStatus(ctx, tx, promptID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE prompt_versions SET status = $3, refused_by = $5, refusal = $6, refused_at = NOW()
			 WHERE prompt_id = $1 AND version = $2 AND status = $4`,
			promptID, version, prompt.VersionStatusRejected, prompt.VersionStatusDraft, by, reason)
		if err != nil {
			return fmt.Errorf("reject version: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("prompt %s has no pending draft version %d: %w", promptID, version, prompt.ErrVersionConflict)
		}
		return nil
	})
}

const requestSQL = `
	UPDATE prompts
	   SET scope = $2, personas = $3, status = $4, approved_by = $5, approved_at = $6, deprecated_at = $7,
	       superseded_by = $8, superseded_by_id = $9, review_requested = $10, requested_scope = $11, requested_personas = $12,
	       request_message = $13, requested_by = $14, refusal = $15, refused_by = $16, refused_at = $17, updated_at = NOW()
	 WHERE id = $1`

// ChangeRequest is prompt.RequestStore's. The row stays locked from the read to
// the write, so a text saved meanwhile waits and is not lost.
func (s *Store) ChangeRequest(ctx context.Context, id string, change func(p *prompt.Prompt) error) error {
	return s.withTx(ctx, "change the request of a prompt", func(tx *sql.Tx) error {
		p, err := lockPrompt(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := checkBase(ctx, tx, p); err != nil {
			return err
		}
		before := *p
		if err := change(p); err != nil {
			return err
		}
		if err := checkRequested(ctx, tx, &before, p); err != nil {
			return err
		}
		if err := saveRequest(ctx, tx, p); err != nil {
			return err
		}
		return stampApproval(ctx, tx, &before, p)
	})
}

// saveRequest writes who a prompt is for, what was asked and what was answered.
func saveRequest(ctx context.Context, tx *sql.Tx, p *prompt.Prompt) error {
	normalizeSlices(p)
	_, err := tx.ExecContext(ctx, requestSQL, p.ID, p.Scope, pq.Array(p.Personas), p.Status, p.ApprovedBy, p.ApprovedAt,
		p.DeprecatedAt, p.SupersededBy, nullableID(p.SupersededByID), p.ReviewRequested, p.RequestedScope, pq.Array(p.RequestedPersonas),
		p.RequestMessage, p.RequestedBy, p.Refusal, p.RefusedBy, p.RefusedAt)
	if isUniqueViolation(err) {
		return prompt.ErrNameTaken
	}
	if err != nil {
		return fmt.Errorf("saving the request of a prompt: %w", err)
	}
	return nil
}

// checkRequested refuses a write that approves a waiting request for somebody
// who does not name the version they read. For one who does, checkBase has
// compared it. Every write of who a prompt is for asks it, holding the row.
func checkRequested(ctx context.Context, tx *sql.Tx, before, after *prompt.Prompt) error {
	if _, read := basedon.Version(ctx); read || !prompt.ApprovesRequest(before, after) {
		return nil
	}
	refused := prompt.Unread(before)
	err := tx.QueryRowContext(ctx, `SELECT author, created_at FROM prompt_versions WHERE prompt_id = $1 AND version = $2`,
		before.ID, before.Version).Scan(&refused.By, &refused.At)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading who wrote the prompt: %w", err)
	}
	return fmt.Errorf("prompt %s: %w", before.ID, refused)
}
