package scriptlayer

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// renames is a rename store that records what it renamed.
type renames struct{ to []string }

func (*renames) GetByID(context.Context, string) (*script.Script, error) {
	return nil, nil //nolint:nilnil // not read: the layer resolves the script
}

func (*renames) NameHeld(_ context.Context, name, _ string) (bool, error) {
	return name == "shared", nil
}

func (*renames) Loaders(context.Context, string, string) ([]scriptrename.Loader, error) {
	return nil, nil
}
func (*renames) Outputs(context.Context, string, string) (int, error) { return 0, nil }
func (*renames) ReleasedIn(context.Context, string) (string, error)   { return "", nil }
func (*renames) Running(context.Context, string) (bool, error)        { return false, nil }
func (r *renames) Rename(_ context.Context, _ *script.Script, to string) error {
	r.to = append(r.to, to)
	return nil
}
func (*renames) WithSave(ctx context.Context, _ string) context.Context { return ctx }

// TestUpdateRenameTo is #2875's manage_script update rename_to: sent alone,
// by the owner or an administrator, through the renamer; refused with other
// fields, for someone else's script, from inside a run, and on a deployment
// that cannot rename.
func TestUpdateRenameTo(t *testing.T) {
	h, _ := newHandle()
	require.False(t, createDaily(t, h).IsError)

	res := h.rename(authorCtx(), nil, manageScriptInput{Command: cmdUpdate, Name: "daily", RenameTo: "nightly"})
	assert.Contains(t, resultText(res), "cannot rename")

	r := &renames{}
	h.SetRenamer(&scriptrename.Renamer{Store: r})
	res = h.rename(authorCtx(), nil, manageScriptInput{Command: cmdUpdate, Name: "daily", DisplayName: "Nightly", RenameTo: "nightly"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "rename_to is sent with name, owner_email and reason only")

	res = h.rename(callerCtx("bob@example.com", "analyst"), nil, manageScriptInput{Command: cmdUpdate, Name: "daily", OwnerEmail: "jane@example.com", RenameTo: "nightly"})
	assert.True(t, res.IsError, "someone else's script")
	assert.Empty(t, r.to)

	res = h.rename(authorCtx(), nil, manageScriptInput{Command: cmdUpdate, Name: "daily", RenameTo: "shared"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "Another automation is named shared")

	res = h.rename(authorCtx(), nil, manageScriptInput{Command: cmdUpdate, Name: "daily", RenameTo: "nightly"})
	require.False(t, res.IsError, resultText(res))
	assert.Equal(t, []string{"nightly"}, r.to)
	assert.Contains(t, resultText(res), `"renamed_from":"daily"`)

	pc := middleware.NewPlatformContext("r")
	pc.UserEmail, pc.Source = "jane@example.com", middleware.SourceScript
	res = h.rename(middleware.WithPlatformContext(context.Background(), pc), nil, manageScriptInput{Command: cmdUpdate, Name: "daily", RenameTo: "x"})
	assert.True(t, res.IsError, "a run never renames a script")
}

// TestUpdateRenameTo_ThroughTheProtocol sends rename_to as a client sends it,
// a string beside command and name.
func TestUpdateRenameTo_ThroughTheProtocol(t *testing.T) {
	h, _ := newHandle()
	require.False(t, createDaily(t, h).IsError)
	r := &renames{}
	h.SetRenamer(&scriptrename.Renamer{Store: r})
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	h.RegisterTool(server)
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			return next(authorCtxFrom(ctx), method, req)
		}
	})
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	_, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: ToolNameManageScript, Arguments: map[string]any{
		"command": "update", "name": "daily", "rename_to": "nightly", "reason": "clearer",
	}})
	require.NoError(t, err)
	require.False(t, res.IsError, resultText(res))
	assert.Equal(t, []string{"nightly"}, r.to)
}

// authorCtxFrom puts the author's platform context on ctx.
func authorCtxFrom(ctx context.Context) context.Context {
	return middleware.WithPlatformContext(ctx, middleware.GetPlatformContext(authorCtx()))
}
