package scriptlayer

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/several"
)

// severalHandle holds two scripts of jane's and one of bob's, each printing
// "hello".
func severalHandle(t *testing.T) (*Handle, *memStore, memChanges) {
	t.Helper()
	store, changes := newMemStore(), memChanges{}
	h := New(Config{Store: store, Changes: changes, Names: memNames{store}})
	for name, who := range map[string]context.Context{"one": authorCtx(), "two": authorCtx(), "bobs": callerCtx("bob@example.com", "analyst")} {
		out := resultFields(t, call(t, h, who, manageScriptInput{Command: cmdCreate, Name: name, Source: tested(inMain(`print("hello")`))}))
		require.Equal(t, "created", out[fieldStatus], out)
	}
	return h, store, changes
}

func versionsOf(store *memStore) map[string]int {
	out := map[string]int{}
	for _, sc := range store.scripts {
		out[sc.Name] = sc.Version
	}
	return out
}

func TestSeveral_PatchSavesAllOrNone(t *testing.T) {
	h, store, changes := severalHandle(t)
	both := several.Named{Names: several.Names{"one", "two"}}

	broken := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Scripts: several.List{
		{Name: "one", Edits: replace("hello", "goodbye")}, {Name: "two", Edits: replace(`print("hello")`, `print("hello"`)},
	}}))
	assert.Equal(t, "invalid", broken[fieldStatus], broken)
	assert.Empty(t, changes, "a refused call keeps nothing")
	assert.Equal(t, map[string]int{"one": 1, "two": 1, "bobs": 1}, versionsOf(store))

	saved := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Named: both, Edits: replace("hello", "goodbye")}))
	assert.Equal(t, "updated", saved[fieldStatus], saved)
	assert.Equal(t, map[string]int{"one": 2, "two": 2, "bobs": 1}, versionsOf(store))
	rows, _ := saved["scripts"].([]any)
	require.Len(t, rows, 2)
	first, _ := rows[0].(map[string]any)
	assert.NotEmpty(t, first[fieldMessage], "each script says what its save says")
}

// TestSeveral_NoRightOverAnothersScript: a call is refused whole for a script
// its caller could not patch alone, however it is named, and an administrator
// patches it as they would alone.
func TestSeveral_NoRightOverAnothersScript(t *testing.T) {
	h, store, _ := severalHandle(t)
	var id string
	for _, sc := range store.scripts {
		if sc.Name == "bobs" {
			id = sc.ID
		}
	}
	edits := replace("hello", "goodbye")
	for form, named := range map[string]several.Named{
		"by name":      {Names: several.Names{"one", "bobs"}},
		"by reference": {Names: several.Names{"one", "mcp:script:" + id}},
		"by owner":     {Scripts: several.List{{Name: "one", Edits: edits}, {Name: "bobs", OwnerEmail: "bob@example.com", Edits: edits}}},
	} {
		in := manageScriptInput{Command: cmdPatch, Named: named}
		if named.Names != nil {
			in.Edits = edits
		}
		res := call(t, h, authorCtx(), in)
		assert.True(t, res.IsError, "%s: %s", form, resultText(res))
		assert.Equal(t, map[string]int{"one": 1, "two": 1, "bobs": 1}, versionsOf(store), form)
	}
	res := call(t, h, adminCtx(), manageScriptInput{Command: cmdPatch, OwnerEmail: "bob@example.com", Names: several.Names{"bobs"}, Edits: edits})
	assert.Equal(t, "updated", resultFields(t, res)[fieldStatus])
}

func TestSeveral_APendingChangeIsNotPassedOver(t *testing.T) {
	h, store, changes := severalHandle(t)
	call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "one", Edits: replace(`print("hello")`, `print("hello"`)})
	require.Len(t, changes, 1)
	in := manageScriptInput{Command: cmdPatch, Names: several.Names{"one", "two"}, Edits: replace("hello", "goodbye")}
	held := resultFields(t, call(t, h, authorCtx(), in))
	assert.Equal(t, "invalid", held[fieldStatus])
	assert.Contains(t, resultText(call(t, h, authorCtx(), in)), "discard_pending=true")
	assert.Len(t, changes, 1)

	in.DiscardPending = true
	assert.Equal(t, "updated", resultFields(t, call(t, h, authorCtx(), in))[fieldStatus])
	assert.Empty(t, changes, "the save drops it")
	assert.Equal(t, 2, versionsOf(store)["one"])
}

func TestSeveral_OnlyTheSourceIsPatched(t *testing.T) {
	h, store, _ := severalHandle(t)
	named := several.Named{Names: several.Names{"one"}}
	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Named: named, Edits: replace("hello", "x"), Description: "New."})
	assert.Contains(t, resultText(res), "source alone")
	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Named: named, Edits: replace("hello", "x"), BaseVersion: 1})
	assert.Contains(t, resultText(res), "base_version")
	assert.Equal(t, 1, versionsOf(store)["one"])

	// A store that cannot save several together says nothing of its own.
	h.store = &unversionedStore{inner: store}
	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Named: named, Edits: replace("hello", "x")})
	assert.Contains(t, resultText(res), "patch each by itself")
}

// TestSeveral_ThroughTheProtocol sends locate's and patch's lists as a client
// sends them: names and scripts as arrays and as strings of JSON.
func TestSeveral_ThroughTheProtocol(t *testing.T) {
	h, store, _ := severalHandle(t)
	h.SetApplicationScripts(func(_ context.Context, ref string) ([]string, error) {
		assert.Equal(t, "shop", ref)
		return []string{}, nil
	})
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			return next(authorCtxFrom(ctx), method, req)
		}
	})
	h.RegisterTool(server)
	st, ct := mcp.NewInMemoryTransports()
	_, err := server.Connect(t.Context(), st, nil)
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	send := func(args map[string]any) map[string]any {
		t.Helper()
		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: ToolNameManageScript, Arguments: args})
		require.NoError(t, err)
		require.False(t, res.IsError, resultText(res))
		return resultFields(t, res)
	}
	for _, names := range []any{[]string{"one", "two", "bobs"}, `["one", "two", "bobs"]`} {
		found := send(map[string]any{"command": "locate", "names": names, "find": "hello"})
		assert.EqualValues(t, 3, found["total"], found)
	}
	assert.EqualValues(t, 0, send(map[string]any{"command": "locate", "application": "shop", "find": "hello"})["total"])
	edit := func(find, with string) []any {
		return []any{map[string]any{"op": "replace", "find": find, "replace": with}}
	}
	send(map[string]any{"command": "patch", "names": `["one", "two"]`, "edits": edit("hello", "a")})
	send(map[string]any{"command": "patch", "scripts": []any{map[string]any{"name": "one", "edits": edit(`"a"`, "\"b\"")}}})
	send(map[string]any{"command": "patch", "scripts": `[{"name": "one", "edits": [{"op": "replace", "find": "\"b\"", "replace": "\"c\""}]}]`})
	assert.Equal(t, map[string]int{"one": 4, "two": 2, "bobs": 1}, versionsOf(store))
}
