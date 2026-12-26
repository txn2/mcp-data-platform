// Package savedat keeps two people from overwriting each other's edit of an
// asset, a collection, a saved view or a file (#3362, #3365, #3353). A page
// sends the updated_at it was shown in the If-Match header (internal/basedon);
// an edit of a row changed since is refused with who changed it and when. The
// row says who in updated_by, which every write of it sets to Actor.
package savedat

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

type actorKey struct{}

// ActingAs is ctx for what the person with this address does.
func ActingAs(ctx context.Context, email string) context.Context {
	return context.WithValue(ctx, actorKey{}, strings.ToLower(strings.TrimSpace(email)))
}

// Anonymous is who changed a row in a tool call whose caller has no address. A
// row that names nobody is read as last changed by who added it, which must
// not be said of such a call.
const Anonymous = "anonymous"

// Actor is the address ActingAs gave, or in a tool call the address of its
// caller, Anonymous without one; empty outside of both, such as a sweep.
func Actor(ctx context.Context) string {
	if email, ok := ctx.Value(actorKey{}).(string); ok {
		return email
	}
	caller, _ := mcpcontext.GetCaller(ctx)
	email := strings.ToLower(strings.TrimSpace(caller.Email))
	if email == "" && mcpcontext.GetSource(ctx) != "" {
		return Anonymous
	}
	return email
}

// DB is a database or a transaction on it.
type DB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// The tables whose rows a person edits.
const (
	Assets      = "portal_assets"
	Collections = "portal_collections"
	Views       = "portal_views"
	Files       = "resources"
)

// holdSQL reads who changed a row last, and when, and locks it.
var holdSQL = map[string]string{
	Assets:      `SELECT updated_at, updated_by FROM portal_assets WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
	Collections: `SELECT updated_at, updated_by FROM portal_collections WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
	Views:       `SELECT updated_at, updated_by FROM portal_views WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
	Files:       `SELECT updated_at, updated_by FROM resources WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
}

// Hold refuses the edit of a row that changed since the one ctx began from,
// and keeps other writers out until tx ends. A row that is not there is left
// for the write itself to report.
func Hold(ctx context.Context, tx DB, table, id string) error {
	base, ok := basedon.Version(ctx)
	if !ok {
		return nil
	}
	var at time.Time
	var by string
	err := tx.QueryRowContext(ctx, holdSQL[table], id).Scan(&at, &by)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading when this was last changed: %w", err)
	}
	current := at.UTC().Format(time.RFC3339Nano)
	if from, err := time.Parse(time.RFC3339Nano, base); err == nil && from.Equal(at) {
		current = base // the same time as another zone writes it
	}
	if err := basedon.Check(ctx, current, by, at); err != nil {
		return fmt.Errorf("saving an edit: %w", err)
	}
	return nil
}

// Save carries out an edit of one statement under Hold. An edit that names no
// base runs on db alone.
func Save(ctx context.Context, db *sql.DB, table, id string, write func(DB) error) error {
	if _, ok := basedon.Version(ctx); !ok {
		return write(db)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning an edit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := Hold(ctx, tx, table, id); err != nil {
		return err
	}
	if err := write(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saving an edit: %w", err)
	}
	return nil
}
