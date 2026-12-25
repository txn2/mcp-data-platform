package runcontrol

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

type stateOf func(id string) (*script.State, error)

func (f stateOf) GetState(_ context.Context, id string) (*script.State, error) { return f(id) }

// TestLiveState is what a draft reads: the live state, nil where none is kept
// or the read failed, which the run reads as {}.
func TestLiveState(t *testing.T) {
	saved := stateOf(func(id string) (*script.State, error) {
		return &script.State{Value: map[string]any{"of": id}}, nil
	})
	down := stateOf(func(string) (*script.State, error) { return nil, errors.New("boom") })
	sc := &script.Script{ID: "script_1"}

	assert.Equal(t, map[string]any{"of": "script_1"}, LiveState(t.Context(), saved, sc))
	assert.Nil(t, LiveState(t.Context(), saved, &script.Script{}), "a script that is not saved has no state")
	assert.Nil(t, LiveState(t.Context(), down, sc), "a failed read leaves the draft reading {} rather than failing it")
	assert.Nil(t, LiveState(t.Context(), nil, sc))
}
