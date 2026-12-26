package approval

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Whose automations need a version is for those who decide on it. The owner of
// one of them reads their own, and how many more there are.
func TestFileNeeds_AreTheReadersOwn(t *testing.T) {
	s, store, _ := fileService(t)
	ctx := context.Background()
	r, err := s.SubmitFile(ctx, ask("sam@example.com", 7, "dana@example.com"))
	require.NoError(t, err)
	store.rows[r.ID].File.NeededBy = []FileNeed{{Script: "report", Owner: "lee@example.com", Waiting: 1}, {Script: "sync-locations", Owner: "sam@example.com", Waiting: 1}}

	read := func(actor Actor) *File {
		t.Helper()
		got, err := s.Get(ctx, actor, r.ID)
		require.NoError(t, err)
		if listed, err := s.List(ctx, actor, Filter{}); assert.NoError(t, err) && len(listed) > 0 {
			assert.Equal(t, got.File, listed[0].File, "the list says what the page says")
		}
		return got.File
	}
	sams := read(Actor{Email: "sam@example.com"})
	assert.Equal(t, []FileNeed{{Script: "sync-locations", Owner: "sam@example.com", Waiting: 1}}, sams.NeededBy)
	assert.Equal(t, 1, sams.Others)
	listed, err := s.List(ctx, Actor{Email: "sam@example.com"}, Filter{})
	require.NoError(t, err)
	require.Len(t, listed, 1, "the list was compared")
	for _, decides := range []Actor{{Email: "dana@example.com"}, {Email: "admin@example.com", Admin: true}} {
		assert.Len(t, read(decides).NeededBy, 2, decides.Email)
	}
	assert.Len(t, store.rows[r.ID].File.NeededBy, 2, "what is kept does not change")
}
