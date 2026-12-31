package accessreqwire

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
)

// atOnce is how many people are judged at the same time: what a person may do
// with a file or a site is a read of its own.
const atOnce = 8

// others is accessreq.Deps.Others: who the administrators are, and whether
// somebody may give access to an item, by the roles the directory holds for
// them. Each is read when it is first asked for, once in a reading.
func (s stores) others(admins func(context.Context) []string) func(ctx context.Context) accessreq.Others {
	return func(ctx context.Context) accessreq.Others {
		isAdmin := sync.OnceValue(func() map[string]bool { return addresses(ctx, admins) })
		known := sync.OnceValue(func() map[string][]*access.User { return s.directory(ctx) })
		items := map[[2]string]func(*access.User) bool{}
		gives := func(targetType, id string) func(email string) bool {
			of := [2]string{targetType, id}
			if items[of] == nil {
				items[of] = s.giving(ctx, targetType, id)
			}
			may := items[of]
			return func(email string) bool { return slices.ContainsFunc(as(known(), email), s.internal(may)) }
		}
		return accessreq.Others{
			Admin: func(email string) bool { return isAdmin()[strings.ToLower(email)] },
			Gives: func(email, targetType, id string) bool { return gives(targetType, id)(email) },
			All: func(targetType, id string) []string {
				out := slices.Collect(maps.Keys(isAdmin()))
				if targetType == "" {
					return out
				}
				return append(out, thoseWho(known(), gives(targetType, id))...)
			},
		}
	}
}

// addresses are the ones list answers, in lower case, none for a nil list.
func addresses(ctx context.Context, list func(context.Context) []string) map[string]bool {
	out := map[string]bool{}
	if list == nil {
		return out
	}
	for _, email := range list(ctx) {
		out[strings.ToLower(email)] = true
	}
	return out
}

// internal is may for nobody of an external persona, who is refused the routes
// a request is answered through.
func (s stores) internal(may func(*access.User) bool) func(*access.User) bool {
	return func(u *access.User) bool { return !s.personas.IsExternalRoles(u.Roles) && may(u) }
}

// as is a person as the directory knows them, and by the address alone when it
// does not.
func as(known map[string][]*access.User, email string) []*access.User {
	if found := known[strings.ToLower(email)]; len(found) > 0 {
		return found
	}
	return []*access.User{asUser(externalfiles.Person{Email: email})}
}

// rolesNow is the roles everybody who signed in would present now, those given
// in the platform included, by address in lower case.
func rolesNow(users people.Lister) func(ctx context.Context) (map[string][]string, error) {
	return func(ctx context.Context) (map[string][]string, error) {
		known, err := people.Everybody(ctx, users)
		if err != nil {
			return nil, fmt.Errorf("reading the roles people have now: %w", err)
		}
		out := make(map[string][]string, len(known))
		for _, u := range known {
			out[strings.ToLower(u.Email)] = u.Roles
		}
		return out, nil
	}
}

// directory is the people who signed in, by address in lower case.
func (s stores) directory(ctx context.Context) map[string][]*access.User {
	out := map[string][]*access.User{}
	known, err := s.files.people.People(ctx)
	var roles map[string][]string
	if err == nil {
		roles, err = s.roles(ctx)
	}
	if err != nil {
		slog.WarnContext(ctx, "who may answer requests for access could not be read", "error", logsan.SanitizeForLog(err.Error()))
		return out
	}
	for _, p := range known {
		email := strings.ToLower(p.Email)
		p.Roles = roles[email]
		out[email] = append(out[email], asUser(p))
	}
	return out
}

// asUser is a person of the directory as a portal user. One without a subject
// goes by their address: no id at all would match an item whose owner has none.
func asUser(p externalfiles.Person) *access.User {
	return &access.User{UserID: cmp.Or(p.Subject, p.Email), Email: p.Email, Roles: p.Roles}
}

// thoseWho are the addresses known that may is true for.
func thoseWho(known map[string][]*access.User, may func(email string) bool) []string {
	var (
		mu  sync.Mutex
		out []string
		g   errgroup.Group
	)
	g.SetLimit(atOnce)
	for email := range known {
		g.Go(func() error {
			if may(email) {
				mu.Lock()
				defer mu.Unlock()
				out = append(out, email)
			}
			return nil
		})
	}
	_ = g.Wait() // none of them fails
	return out
}
