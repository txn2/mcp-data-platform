package people

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

type rows struct {
	user.Store
	all []user.User
	err error
}

func (r rows) List(context.Context, user.Filter) ([]user.User, int, error) {
	return r.all, len(r.all), r.err
}

// Who a persona reaches is decided as people would sign in now: an assigned
// persona counts, one of several counts, and someone set to No access holds
// none (#3503).
func TestSignedIn_PersonaMembers(t *testing.T) {
	reg := persona.NewRegistry()
	for name, role := range map[string]string{"finance": "fin", "ops": "op"} {
		require.NoError(t, reg.Register(&persona.Persona{Name: name, Roles: []string{role}}))
	}
	reg.SetCombine(persona.CombineAll)
	r := NewResolver(nil)
	r.Set(Snapshot{
		Assigned: map[string][]string{"ana@example.com": {"ops"}},
		NoAccess: map[string]bool{"left@example.com": true},
	})
	stored := rows{all: []user.User{
		{Email: "ana@example.com", Roles: []string{"fin"}},
		{Email: "both@example.com", Roles: []string{"fin", "op"}},
		{Email: "left@example.com", Roles: []string{"op"}},
	}}
	ctx := context.Background()
	users := SignedIn(stored, r)
	assert.Equal(t, []string{"ana@example.com", "both@example.com"}, reg.Members(ctx, users, "ops"))
	assert.Equal(t, map[string]int{"finance": 2, "ops": 2}, reg.MemberCounts(ctx, users))
	assert.Equal(t, []string{"fin"}, stored.all[0].Roles, "the directory's own rows are left as they are")

	assert.Nil(t, SignedIn(nil, r))
	_, _, err := SignedIn(rows{err: assert.AnError}, r).List(ctx, user.Filter{})
	assert.ErrorIs(t, err, assert.AnError)
}

// pages answers a directory of n people a page at a time, and fails from the
// offset down on.
type pages struct {
	user.Store
	n, down int
}

func (p pages) List(_ context.Context, f user.Filter) ([]user.User, int, error) {
	if !f.ConfirmedOnly || (p.down > 0 && f.Offset >= p.down) {
		return nil, 0, assert.AnError
	}
	return make([]user.User, min(f.Limit, p.n-f.Offset)), p.n, nil
}

func TestEverybody(t *testing.T) {
	for _, n := range []int{0, 1, user.MaxListLimit, 2*user.MaxListLimit + 5} {
		all, err := Everybody(context.Background(), pages{n: n})
		require.NoError(t, err)
		assert.Len(t, all, n)
	}
	some, err := Everybody(context.Background(), pages{n: 3 * user.MaxListLimit, down: user.MaxListLimit})
	require.ErrorIs(t, err, assert.AnError)
	assert.Len(t, some, user.MaxListLimit)
}
