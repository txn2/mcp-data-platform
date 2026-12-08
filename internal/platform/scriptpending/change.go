package scriptpending

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// KeepChange is how long a refused change to a saved script is kept.
const KeepChange = 24 * time.Hour

// Change is an edit of a saved script the save gate refused (#2919): what the
// script would have become, kept for its author alone and never run.
type Change struct {
	ScriptID string
	// Author is who made it, and the only person it is read for.
	Author string
	// BaseVersion is the saved version it was made to.
	BaseVersion int
	Source      string
	// Described is the Digest of the source whose behavior change the gate
	// last described, "" when it described none. A person's agreement is to
	// that source and no other.
	Described string
	// Fields is the rest of the edit, as the surface that took it keeps it.
	Fields    json.RawMessage
	UpdatedAt time.Time
}

// Digest identifies a source.
func Digest(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

// Agreed reports whether agreement sent with source is to the change the gate
// described.
func (c *Change) Agreed(source string) bool {
	return c.Described != "" && c.Described == Digest(source)
}

// Moved refuses a change made to a version that is no longer the saved one.
func (c *Change) Moved(version int) string {
	return fmt.Sprintf("your pending change was made to version %d, and the script is now at version %d, so it was dropped and nothing "+
		"was saved. Read the script and send the edits again", c.BaseVersion, version)
}

// ChangeNotice is what a refusal says when its edit was kept.
func ChangeNotice(name string) string {
	return fmt.Sprintf("Kept for %d hours as your pending change to %q, in the canonical format the findings' lines refer to; nothing is saved. "+
		"command=patch name=%s now edits it, so send only the fix, or only change_summary and user_agreed once the person agrees. "+
		"command=get name=%s reads it, and patch with discard_pending=true drops it.", int(KeepChange.Hours()), name, name, name)
}

// Changes keeps the refused changes.
type Changes interface {
	PutChange(ctx context.Context, c Change) error
	// GetChange is the author's pending change to the script, nil for none.
	GetChange(ctx context.Context, scriptID, author string) (*Change, error)
	DeleteChange(ctx context.Context, scriptID, author string) error
}

// PutChange implements Changes, and drops the changes past KeepChange.
func (p *Postgres) PutChange(ctx context.Context, c Change) error {
	if _, err := p.db.ExecContext(ctx, `DELETE FROM script_pending_changes WHERE updated_at < NOW() - make_interval(secs => $1)`,
		KeepChange.Seconds()); err != nil {
		return fmt.Errorf("scriptpending: dropping expired changes: %w", err)
	}
	fields := c.Fields
	if len(fields) == 0 {
		fields = json.RawMessage(`{}`)
	}
	if _, err := p.db.ExecContext(ctx, `
		INSERT INTO script_pending_changes (script_id, author, base_version, source, described, fields, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		ON CONFLICT (script_id, author) DO UPDATE SET base_version = EXCLUDED.base_version, source = EXCLUDED.source,
			described = EXCLUDED.described, fields = EXCLUDED.fields, updated_at = NOW()`,
		c.ScriptID, c.Author, c.BaseVersion, c.Source, c.Described, []byte(fields)); err != nil {
		return fmt.Errorf("scriptpending: keeping the change: %w", err)
	}
	return nil
}

// GetChange implements Changes.
func (p *Postgres) GetChange(ctx context.Context, scriptID, author string) (*Change, error) {
	c := Change{ScriptID: scriptID, Author: author}
	var fields []byte
	err := p.db.QueryRowContext(ctx, `
		SELECT base_version, source, described, fields, updated_at FROM script_pending_changes
		 WHERE script_id = $1 AND author = $2 AND updated_at >= NOW() - make_interval(secs => $3)`,
		scriptID, author, KeepChange.Seconds()).Scan(&c.BaseVersion, &c.Source, &c.Described, &fields, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // none kept is an answer, not a failure
	}
	if err != nil {
		return nil, fmt.Errorf("scriptpending: reading the change: %w", err)
	}
	c.Fields = fields
	return &c, nil
}

// DeleteChange implements Changes.
func (p *Postgres) DeleteChange(ctx context.Context, scriptID, author string) error {
	if _, err := p.db.ExecContext(ctx, `DELETE FROM script_pending_changes WHERE script_id = $1 AND author = $2`, scriptID, author); err != nil {
		return fmt.Errorf("scriptpending: removing the change: %w", err)
	}
	return nil
}
