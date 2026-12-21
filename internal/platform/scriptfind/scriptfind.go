// Package scriptfind finds a managed script by its name alone, or by the
// reference search returns (#2941). A name is unique only within its owner, so
// a name can be several people's.
package scriptfind

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/refscheme"

	"github.com/google/uuid"
)

// Found is one script with the name asked for.
type Found struct{ ID, Owner string }

// Names finds the scripts of a name, whoever owns them.
type Names interface {
	Named(ctx context.Context, name string) ([]Found, error)
}

// maxFound bounds the owners one name is answered with.
const maxFound = 25

// Postgres reads them from the scripts table.
type Postgres struct{ DB *sql.DB }

// Named implements Names.
func (p Postgres) Named(ctx context.Context, name string) ([]Found, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT id, owner_email FROM scripts WHERE name = $1 ORDER BY owner_email, id LIMIT $2`, name, maxFound)
	if err != nil {
		return nil, fmt.Errorf("finding a script by name: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Found
	for rows.Next() {
		var f Found
		if err := rows.Scan(&f.ID, &f.Owner); err != nil {
			return nil, fmt.Errorf("finding a script by name: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("finding a script by name: %w", err)
	}
	return out, nil
}

const refPrefix = refscheme.Script

// IsReference reports whether name is a script's reference.
func IsReference(name string) bool { return strings.HasPrefix(name, refPrefix) }

// Reference is the script id's reference.
func Reference(id string) string { return refPrefix + id }

// ID is the script id a reference names, "" for one that names none.
func ID(ref string) string {
	id, err := uuid.Parse(strings.TrimPrefix(ref, refPrefix))
	if err != nil {
		return ""
	}
	return id.String()
}

// Several refuses a name more than one other person's script has.
func Several(name string, found []Found) string {
	owners := make([]string, 0, len(found))
	for _, f := range found {
		owners = append(owners, fmt.Sprintf("%s (%s%s)", f.Owner, refPrefix, f.ID))
	}
	return fmt.Sprintf("script %q: you have none, and several people do: %s. Send the call again with owner_email naming one", name, strings.Join(owners, ", "))
}

// NameOwner refuses changing someone else's script found by its name alone.
func NameOwner(name, owner string) string {
	return fmt.Sprintf("script %q is %s's, not yours, and nothing was changed. Only its owner or an administrator changes it: "+
		"to change it, send the call again with owner_email %q", name, owner, owner)
}

// NotYours refuses acting on someone else's script.
func NotYours(name, owner, rule string) string {
	return fmt.Sprintf("script %q is %s's, not yours: %s", name, owner, rule)
}
