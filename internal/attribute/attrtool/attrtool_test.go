package attrtool

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// asked is a source that keeps what it was asked.
type asked struct {
	kind, id string
	in       attribute.Edit
	written  bool
	err      error
}

func (a *asked) Of(_ context.Context, kind, id string) ([]attribute.GroupView, error) {
	return []attribute.GroupView{{Key: kind + "/" + id}}, a.err
}

func (a *asked) Plan(_ context.Context, kind, id string, in attribute.Edit) (Write, error) {
	a.kind, a.id, a.in = kind, id, in
	return func(context.Context) error { a.written = true; return nil }, a.err
}

func TestPlanAndOf(t *testing.T) {
	t.Cleanup(func() { Install(nil) })
	ctx := context.Background()
	in := Groups{AddGroup: "a", RemoveGroup: "b", ClearValues: true}.Edit(json.RawMessage(`{}`))
	_, err := Plan(ctx, "site", "x", in)
	require.ErrorIs(t, err, ErrUnavailable)
	write, err := Plan(ctx, "site", "x", attribute.Edit{})
	require.NoError(t, err, "asking for nothing needs no attributes")
	require.NoError(t, write(ctx))
	assert.Equal(t, []attribute.GroupView{}, Of(ctx, "site", "x"))

	s := &asked{}
	Install(s)
	write, err = Plan(ctx, "site", "x", in)
	require.NoError(t, err)
	assert.Equal(t, asked{kind: "site", id: "x", in: attribute.Edit{Attributes: json.RawMessage(`{}`), AddGroup: "a", RemoveGroup: "b", Clear: true}}, *s)
	require.NoError(t, write(ctx))
	assert.True(t, s.written)
	assert.Equal(t, []attribute.GroupView{{Key: "site/x"}}, Of(ctx, "site", "x"))
	s.err = errors.New("down")
	assert.Equal(t, []attribute.GroupView{}, Of(ctx, "site", "x"))
	_, err = Plan(ctx, "site", "x", in)
	require.ErrorIs(t, err, s.err)
}

// TestProperties: the argument takes an object and a string, and says it
// filters only where the tool lists.
func TestProperties(t *testing.T) {
	text := func(noun string) string {
		out, err := json.Marshal(Properties("update", noun))
		require.NoError(t, err)
		return string(out)
	}
	assert.Contains(t, text("sites"), `"type":["object","string"]`)
	assert.Contains(t, text("sites"), "only the sites")
	assert.NotContains(t, text(""), "filter")
}
