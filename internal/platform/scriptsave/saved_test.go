package scriptsave

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestSaved tells the version's handlers after a landed save, with who saved.
func TestSaved(t *testing.T) {
	var got []any
	did := &HandlerSave{Version: 5}
	g := &Gate{HandlersSaved: func(_ context.Context, sc *script.Script, c Caller, base int) *HandlerSave {
		got = append(got, sc.Name, c.Email, c.Admin, base)
		return did
	}}
	assert.Same(t, did, g.Saved(context.Background(), &script.Script{ID: "s1", Name: "guard"}, Caller{Email: "admin@example.com", Admin: true}, 4))
	assert.Equal(t, []any{"guard", "admin@example.com", true, 4}, got)
	assert.Nil(t, g.Saved(context.Background(), nil, Caller{}, 0))
	assert.Len(t, got, 4, "no script tells no one")
	assert.Nil(t, (&Gate{}).Saved(context.Background(), &script.Script{Name: "x"}, Caller{}, 0))
}

// TestSaved_RecordingsNotKept: the save landed, so its handlers are told, and
// the failure is logged on one line whatever the script is named.
func TestSaved_RecordingsNotKept(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	did := &HandlerSave{Version: 5}
	g := &Gate{
		Recordings:    &store{err: errors.New("no connection\nto the database")},
		HandlersSaved: func(context.Context, *script.Script, Caller, int) *HandlerSave { return did },
	}
	assert.Same(t, did, g.Saved(context.Background(), &script.Script{ID: "s1", Name: "guard\nlevel=ERROR"}, Caller{}, 0))
	assert.Contains(t, logged.String(), "failed to keep the recordings")
	assert.NotContains(t, logged.String(), `\n`, "a line break of the name or the error is in the log")
}
