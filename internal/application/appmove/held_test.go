package appmove

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStillHeld(t *testing.T) {
	ctx := context.Background()
	require.NoError(t, StillHeld(ctx), "work of no move")
	assert.False(t, holds(ctx, "app_1"))
	lost := errors.New("lost")
	of := context.WithValue(ctx, heldKey{}, held{id: "app_1", check: func(context.Context) error { return lost }})
	assert.True(t, holds(of, "app_1"))
	assert.False(t, holds(of, "app_2"))
	require.ErrorIs(t, (&Locks{}).StillHeld(of), lost)
}
