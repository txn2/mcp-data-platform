package alertwire

import (
	"context"
	"errors"
	"sort"

	"github.com/txn2/mcp-data-platform/internal/admin/settingsapi"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// recipientDirectory is the recipients control's preview read from the
// persona registry and the user directory (#2909).
type recipientDirectory struct {
	personas *persona.Registry
	users    user.Store
}

// newRecipientDirectory builds the preview, or nil when either is missing.
func newRecipientDirectory(pr *persona.Registry, users user.Store) settingsapi.RecipientDirectory {
	if pr == nil || users == nil {
		return nil
	}
	return recipientDirectory{personas: pr, users: users}
}

// Personas lists every persona by name with how many people it reaches now.
func (d recipientDirectory) Personas(ctx context.Context) []settingsapi.PersonaOption {
	counts := d.personas.MemberCounts(ctx, d.users)
	all := d.personas.All()
	out := make([]settingsapi.PersonaOption, 0, len(all))
	for _, p := range all {
		out = append(out, settingsapi.PersonaOption{Name: p.Name, DisplayName: p.DisplayName, People: counts[p.Name]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// HasAccount reports whether the directory holds the address. A read that
// fails for another reason is not reported as a missing account.
func (d recipientDirectory) HasAccount(ctx context.Context, email string) bool {
	_, err := d.users.Get(ctx, email)
	return !errors.Is(err, user.ErrNotFound)
}
