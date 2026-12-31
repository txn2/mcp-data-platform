package holderwire

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

type known struct {
	people []user.User
	err    error
}

func (k known) List(context.Context, user.Filter) ([]user.User, int, error) {
	return k.people, len(k.people), k.err
}

// TestDirectory: a person is named, and is external by the roles they have.
func TestDirectory(t *testing.T) {
	external := func(roles []string) bool { return slices.Contains(roles, "client") }
	got, err := directory(known{people: []user.User{
		{Email: "Dana@example.com", FirstName: "Dana", LastName: "Reyes", Roles: []string{"analyst"}}, {Email: "lee@example.com", Roles: []string{"client"}},
	}}, external)(context.Background())
	require.NoError(t, err)
	assert.Equal(t, map[string]holder.Person{"dana@example.com": {Name: "Dana Reyes"}, "lee@example.com": {External: true}}, got)
	_, err = directory(known{err: errors.New("down")}, external)(context.Background())
	require.Error(t, err)
}
