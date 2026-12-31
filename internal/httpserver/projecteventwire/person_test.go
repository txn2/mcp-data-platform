package projecteventwire

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/projectrun"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// TestWhoSomebodyIs (#3740): by each set of roles the directory has for them, and
// nobody for an external person who is no administrator.
func TestWhoSomebodyIs(t *testing.T) {
	var sets [][]string
	var failed error
	who := known(Deps{
		Person: func(email string, roles []string) project.Actor {
			return project.Actor{Email: email, External: slices.Contains(roles, "guest")}
		},
		IsAdmin: func(roles []string) bool { return slices.Contains(roles, "admin") },
	}, func(_ context.Context, email string) ([][]string, error) {
		assert.Equal(t, "root@example.com", email)
		return sets, failed
	})
	_, there, err := who(t.Context(), " Root@example.com ")
	require.NoError(t, err)
	assert.False(t, there)
	sets = [][]string{{"web"}, {"guest"}, {"guest", "admin"}}
	list, there, err := who(t.Context(), "root@example.com")
	require.NoError(t, err)
	assert.True(t, there)
	require.Len(t, list, 2)
	assert.Equal(t, []bool{false, true}, []bool{list[0].Admin, list[1].Admin})
	failed = assert.AnError
	_, _, err = who(t.Context(), "root@example.com")
	require.ErrorIs(t, err, assert.AnError)
}

// TestTheLastRun: none, and one whose change was not approved, which has no error.
func TestTheLastRun(t *testing.T) {
	assert.Nil(t, last(false, false, nil))
	assert.Equal(t, "What it was about to write was not approved.", last(false, false, &projectrun.LastRun{Status: "declined"}).Error)
	Start(t.Context(), nil)()
}
