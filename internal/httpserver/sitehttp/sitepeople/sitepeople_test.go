package sitepeople

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

type directory struct {
	user.Store
	people map[string]*user.User
}

func (d directory) Get(_ context.Context, email string) (*user.User, error) {
	if u, ok := d.people[email]; ok {
		return u, nil
	}
	return nil, errors.New("no such person")
}

func TestDisplayName(t *testing.T) {
	ctx := context.Background()
	d := directory{people: map[string]*user.User{"jane@example.com": {FirstName: "Jane", LastName: "Doe"}, "sam@example.com": {FirstName: "Sam"}}}
	assert.Equal(t, "Jane Doe", DisplayName(ctx, d, "jane@example.com"))
	assert.Equal(t, "Sam", DisplayName(ctx, d, "sam@example.com"))
	assert.Empty(t, DisplayName(ctx, d, "nobody@example.com"))
	assert.Empty(t, DisplayName(ctx, d, ""))
	assert.Empty(t, DisplayName(ctx, nil, "jane@example.com"))
}

func TestChecks(t *testing.T) {
	ctx := context.Background()
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{Name: "partner", Roles: []string{"partner"}, External: true}))
	require.NoError(t, reg.Register(&persona.Persona{Name: "staff", Roles: []string{"staff"}}))
	d := directory{people: map[string]*user.User{
		"ext@example.com": {Roles: []string{"partner"}},
		"lee@example.com": {Roles: []string{"staff"}},
	}}
	var dir user.Store
	external, exists := Checks(reg, func() user.Store { return dir })
	assert.False(t, external(ctx, "ext@example.com"), "no directory wired yet")
	dir = d
	assert.True(t, external(ctx, "ext@example.com"))
	assert.False(t, external(ctx, "lee@example.com"))
	assert.False(t, external(ctx, "nobody@example.com"))
	assert.True(t, exists("staff"))
	assert.False(t, exists("ghost"))
}

// #3139: an address counts as an account once someone has signed in at it; a
// person an administrator added who never signed in, an unknown address and
// no directory do not.
func TestSignedIn(t *testing.T) {
	ctx := context.Background()
	seen := time.Now()
	d := directory{people: map[string]*user.User{
		"lee@example.com":   {LastSeenAt: &seen},
		"added@example.com": {Confirmed: true},
	}}
	var dir user.Store
	signedIn := SignedIn(func() user.Store { return dir })
	assert.False(t, signedIn(ctx, "lee@example.com"), "no directory wired yet")
	dir = d
	assert.True(t, signedIn(ctx, "lee@example.com"))
	assert.False(t, signedIn(ctx, "added@example.com"))
	assert.False(t, signedIn(ctx, "jo@example.org"))
}
