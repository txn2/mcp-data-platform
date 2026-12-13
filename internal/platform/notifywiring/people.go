package notifywiring

import (
	"context"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/platform/notifylayer"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// directory is who a message may name (#3044): the user directory as the
// person would sign in. Another address a person signs in with finds them, a
// person set to No access is not there, and the roles read are the ones the
// platform would give them, assigned personas included.
type directory struct {
	users    user.Store
	resolver *people.Resolver
}

// directoryOf builds the directory, or nil with no user store.
func directoryOf(deps Deps) notifylayer.Directory {
	if deps.Users == nil {
		return nil
	}
	return directory{users: deps.Users, resolver: deps.People}
}

// Get returns the person an address signs in as.
func (d directory) Get(ctx context.Context, email string) (*user.User, error) {
	record := d.resolver.RecordOf(email)
	if d.resolver.NoAccess(record) {
		return nil, user.ErrNotFound
	}
	u, err := d.users.Get(ctx, record)
	if err != nil || u == nil {
		return nil, err //nolint:wrapcheck // the caller matches user.ErrNotFound
	}
	out := *u
	out.Roles = d.roles(out)
	return &out, nil
}

// List returns the people matching the filter, without those set to No
// access.
func (d directory) List(ctx context.Context, filter user.Filter) ([]user.User, int, error) {
	found, total, err := d.users.List(ctx, filter)
	if err != nil {
		return nil, 0, err //nolint:wrapcheck // the caller reports in its own terms
	}
	listed := len(found)
	found = slices.DeleteFunc(slices.Clone(found), func(u user.User) bool { return d.resolver.NoAccess(u.Email) })
	return found, total - (listed - len(found)), nil
}

// roles are the ones the person would present if they signed in now.
func (d directory) roles(u user.User) []string {
	return d.resolver.Assign(&middleware.UserInfo{
		Email: u.Email, Roles: u.Roles, AuthType: middleware.AuthTypeOIDC,
		Claims: map[string]any{"email_verified": true},
	}).Roles
}

// messagingOf reads a persona's Message people setting from the registry per
// call, so a change takes effect on the next message. nil with no registry,
// which leaves it to administrators.
func messagingOf(reg *persona.Registry) func(string) bool {
	if reg == nil {
		return nil
	}
	return reg.MessagingAllowed
}

// canOpenOf answers whether a person could open an asset if they signed in
// now, by the decision a mention and a thread's notifications are made with
// (internal/portal/threadreach). nil when the stores it reads are absent.
func canOpenOf(deps Deps, dir notifylayer.Directory) func(ctx context.Context, email, assetID string) bool {
	if deps.Assets == nil || deps.Shares == nil || dir == nil {
		return nil
	}
	cfg := threadreach.Config{
		Assets: deps.Assets, Collections: deps.Collections, Directory: dir,
		Access: access.New(access.Config{
			Assets: deps.Assets, Collections: deps.Collections, Shares: deps.Shares,
			AdminRule: deps.Personas.AdminRule(deps.AdminPersona),
		}),
	}
	if deps.Personas != nil {
		cfg.PersonaName = func(roles []string) string {
			if p, ok := deps.Personas.GetForRoles(roles); ok {
				return p.Name
			}
			return ""
		}
	}
	reach := threadreach.New(cfg)
	return func(ctx context.Context, email, assetID string) bool {
		if deps.People.NoAccess(deps.People.RecordOf(email)) {
			return false // a share still naming them opens nothing
		}
		return reach.CanOpen(ctx, email, "asset", assetID)
	}
}

// grantsOf narrows the share store to what giving a person access reads and
// writes, keeping an absent store absent rather than a typed nil.
func grantsOf(store portal.ShareStore) assetshare.Grants {
	if store == nil {
		return nil
	}
	return store
}
