package chatfile

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Somebody whose files take all they have waits for their own, and nobody else does.
func TestEachPersonHasTheirOwnPartOfTheRoom(t *testing.T) {
	r := NewRoom(25, 10)
	over, cancel := context.WithCancel(t.Context())
	cancel()
	in := func(ctx context.Context, who string, size int64) (func(), error) { return r.Enter(ctx, who, size) }

	dana, err := in(t.Context(), "dana", 99)
	require.NoError(t, err, "one that is too large takes all that a person has")
	_, err = in(over, "dana", 1)
	require.ErrorIs(t, err, context.Canceled)
	kim, err := in(t.Context(), "kim", 10)
	require.NoError(t, err)
	_, err = in(over, "sam", 6)
	require.ErrorIs(t, err, context.Canceled, "there is room for everybody together too")
	sam, err := in(t.Context(), "sam", 0)
	require.NoError(t, err)

	entered := make(chan func())
	go func() {
		leave, err := in(t.Context(), "dana", 10)
		assert.NoError(t, err)
		entered <- leave
	}()
	dana()
	(<-entered)()
	kim()
	sam()
	assert.Empty(t, r.of, "nothing is kept of who has no file in it")
	all, err := in(t.Context(), "sam", 10)
	require.NoError(t, err)
	all()
}
