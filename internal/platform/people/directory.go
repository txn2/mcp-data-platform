package people

import (
	"context"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// RolesNow is the roles a person of the directory would present if they signed
// in now: the recorded ones, and the personas and roles assigned to them in the
// platform. Someone set to No access has none.
func (r *Resolver) RolesNow(u user.User) []string {
	return r.Assign(&middleware.UserInfo{
		Email: u.Email, Roles: u.Roles, AuthType: middleware.AuthTypeOIDC,
		Claims: map[string]any{claimEmailVerified: u.EmailVerified == nil || *u.EmailVerified},
	}).Roles
}

// SignedIn is the user directory with each person's roles as RolesNow (#3503).
// Whoever counts or tells the people of a persona reads this one, since the
// recorded roles leave out a persona assigned in the platform and keep those
// of someone set to No access. nil with no directory.
func SignedIn(users user.Store, r *Resolver) user.Store {
	if users == nil || r == nil {
		return users
	}
	return signedIn{Store: users, resolver: r}
}

// Directory is SignedIn with the resolver principals holds, which is what
// platform.BoundPrincipals answers; users itself when it holds none.
func Directory(users user.Store, principals any) user.Store {
	src, ok := principals.(interface{ People() *Resolver })
	if !ok {
		return users
	}
	return SignedIn(users, src.People())
}

// Lister reads the user directory a page at a time.
type Lister interface {
	List(ctx context.Context, filter user.Filter) ([]user.User, int, error)
}

// Everybody is all the people who have signed in, whatever a page holds. Those
// read before a failure come with it.
func Everybody(ctx context.Context, users Lister) ([]user.User, error) {
	all := []user.User{}
	for {
		page, _, err := users.List(ctx, user.Filter{ConfirmedOnly: true, Limit: user.MaxListLimit, Offset: len(all)})
		if err != nil {
			return all, fmt.Errorf("listing people: %w", err)
		}
		all = append(all, page...)
		if len(page) < user.MaxListLimit {
			return all, nil
		}
	}
}

// Left reports whether an address is a person set to No access, who is told
// nothing any more (#3503); nil when principals holds no resolver.
func Left(principals any) func(email string) bool {
	src, ok := principals.(interface{ People() *Resolver })
	if !ok || src.People() == nil {
		return nil
	}
	return src.People().Left
}

// Left is NoAccess of the person the address belongs to. Before the first load
// nobody has left: an alert is not lost for it.
func (r *Resolver) Left(email string) bool {
	record := r.RecordOf(email)
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.loaded && r.snap.NoAccess[record]
}

type signedIn struct {
	user.Store
	resolver *Resolver
}

// Get implements user.Store. Someone set to No access keeps the recorded
// roles, which still say whether they are external.
func (d signedIn) Get(ctx context.Context, email string) (*user.User, error) {
	found, err := d.Store.Get(ctx, email)
	if err != nil || found == nil {
		return nil, wrapGet(err)
	}
	if d.resolver.NoAccess(found.Email) {
		return found, nil
	}
	out := *found
	out.Roles = d.resolver.RolesNow(out)
	return &out, nil
}

func wrapGet(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("reading a person: %w", err)
}

// List implements user.Store.
func (d signedIn) List(ctx context.Context, filter user.Filter) ([]user.User, int, error) {
	found, total, err := d.Store.List(ctx, filter)
	if err != nil {
		return nil, 0, fmt.Errorf("listing people: %w", err)
	}
	found = slices.Clone(found)
	for i := range found {
		found[i].Roles = d.resolver.RolesNow(found[i])
	}
	return found, total, nil
}
