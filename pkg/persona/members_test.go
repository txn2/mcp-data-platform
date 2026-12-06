package persona

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

// pagedUsers serves a directory a page at a time, as the Postgres store does,
// failing from failAt on when it is set.
type pagedUsers struct {
	user.Store
	all    []user.User
	failAt int
}

func (p pagedUsers) List(_ context.Context, f user.Filter) ([]user.User, int, error) {
	if p.failAt > 0 && f.Offset >= p.failAt {
		return nil, 0, errors.New("directory unreadable")
	}
	if f.Offset >= len(p.all) {
		return nil, len(p.all), nil
	}
	return p.all[f.Offset:min(f.Offset+f.Limit, len(p.all))], len(p.all), nil
}

func directory(n int) []user.User {
	all := make([]user.User, 0, n)
	for i := range n {
		roles := []string{"an"}
		if i%2 == 0 {
			roles = []string{"fin"}
		}
		all = append(all, user.User{Email: fmt.Sprintf("p%d@example.com", i), Roles: roles})
	}
	return append(all, user.User{Email: "nobody@example.com", Roles: []string{"none"}})
}

// TestMembers is who an alert routed to a persona tells (#2909) and a share
// addressed to one reaches (#2089): every confirmed person whose recorded
// roles resolve to it, across every page of the directory; nobody when the
// registry or directory is missing; and the people read before a page that
// fails.
func TestMembers(t *testing.T) {
	r := NewRegistry()
	require.NoError(t, r.Register(&Persona{Name: "finance", Roles: []string{"fin"}}))
	require.NoError(t, r.Register(&Persona{Name: "analyst", Roles: []string{"an"}}))
	n := user.MaxListLimit + 5
	users := pagedUsers{all: directory(n)}
	ctx := context.Background()

	assert.Len(t, r.Members(ctx, users, "finance"), (n+1)/2)
	assert.Contains(t, r.Members(ctx, users, "analyst"), "p1@example.com")
	assert.Equal(t, []string{}, r.Members(ctx, users, "ghost"), "a persona nobody resolves to has no members, never null")
	assert.Equal(t, map[string]int{"finance": (n + 1) / 2, "analyst": n / 2}, r.MemberCounts(ctx, users))

	assert.Empty(t, (*Registry)(nil).Members(ctx, users, "finance"))
	assert.Empty(t, r.Members(ctx, nil, "finance"))
	assert.Len(t, r.Members(ctx, pagedUsers{all: directory(n), failAt: user.MaxListLimit}, "finance"), user.MaxListLimit/2,
		"a page that cannot be read ends the walk with the people already read")
}
