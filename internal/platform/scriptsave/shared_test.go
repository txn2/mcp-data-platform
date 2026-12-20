package scriptsave

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptshare"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type sharedSources struct {
	sources []scriptshare.Source
	err     error
}

func (s sharedSources) CodeSources(context.Context) ([]scriptshare.Source, error) {
	return s.sources, s.err
}

const helperSource = `def window(day):
    """The week before day."""
    end = day - 1
    start = end - 6
    return [start, end]

def main():
    """Runs."""
    return window(10)
`

// TestSharedCode is #2273 at the gate: a save reports each function another
// source defines, a script is not compared with its own saved version, and a
// gate that cannot read the other sources reports none rather than refusing.
func TestSharedCode(t *testing.T) {
	ctx := context.Background()
	other := scriptshare.Source{ID: "other", Name: "weekly", Code: helperSource}
	g := &Gate{Shared: sharedSources{sources: []scriptshare.Source{other}}}
	got, kept := g.sharedCode(ctx, Request{Name: "daily"}, helperSource)
	require.Len(t, got, 1)
	assert.Zero(t, kept)
	assert.Equal(t, "window", got[0].Function)
	assert.Equal(t, []string{"weekly"}, got[0].Scripts)

	failing := &Gate{Shared: sharedSources{err: errors.New("db down")}}
	for what, none := range map[string]struct {
		gate *Gate
		req  Request
	}{
		"a script's own saved version is not another source": {g, Request{Existing: &script.Script{ID: "other"}}},
		"the other sources cannot be read":                   {failing, Request{}},
		"a gate that compares nothing":                       {&Gate{}, Request{}},
	} {
		got, kept := none.gate.sharedCode(ctx, none.req, helperSource)
		assert.Equal(t, []scriptshare.Match{}, got, what)
		assert.Zero(t, kept, what)
	}

	refused := (&Gate{}).Check(ctx, Request{Name: "d", Source: "def broken(:\n"})
	assert.Equal(t, []scriptshare.Match{}, refused.SharedCode, "a refused save reports [] , never null")
}

// #3198: an edit lists the shared functions it adds and counts the ones the
// saved version already had; asked for all of them, it lists every one.
func TestSharedCode_AnEditListsWhatItAdds(t *testing.T) {
	ctx := context.Background()
	const pages = `def pages(rows, size):
    """Cuts rows into pages of size."""
    out = []
    for i in range(0, len(rows), size):
        out.append(rows[i:i + size])
    return out

`
	g := &Gate{Shared: sharedSources{sources: []scriptshare.Source{{ID: "other", Name: "weekly", Code: pages + helperSource}}}}
	saved := &script.Script{ID: "mine", Source: helperSource}

	got, kept := g.sharedCode(ctx, Request{Existing: saved}, helperSource+"\n")
	assert.Equal(t, []scriptshare.Match{}, got)
	assert.Equal(t, 1, kept)

	got, kept = g.sharedCode(ctx, Request{Existing: saved, AllShared: true}, helperSource)
	require.Len(t, got, 1)
	assert.Equal(t, "window", got[0].Function)
	assert.Zero(t, kept)

	got, kept = g.sharedCode(ctx, Request{Existing: saved}, pages+helperSource)
	require.Len(t, got, 1)
	assert.Equal(t, "pages", got[0].Function)
	assert.Equal(t, 1, kept)
}
