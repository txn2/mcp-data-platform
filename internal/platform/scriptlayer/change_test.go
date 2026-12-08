package scriptlayer

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptfind"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptpending"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// memChanges keeps refused changes in a map.
type memChanges map[string]scriptpending.Change

func (m memChanges) PutChange(_ context.Context, c scriptpending.Change) error {
	m[c.ScriptID+"/"+c.Author] = c
	return nil
}

func (m memChanges) GetChange(_ context.Context, id, author string) (*scriptpending.Change, error) {
	c, ok := m[id+"/"+author]
	if !ok {
		return nil, nil //nolint:nilnil // none kept
	}
	return &c, nil
}

func (m memChanges) DeleteChange(_ context.Context, id, author string) error {
	delete(m, id+"/"+author)
	return nil
}

// memNames answers names from a store.
type memNames struct{ *memStore }

func (m memNames) Named(_ context.Context, name string) ([]scriptfind.Found, error) {
	var out []scriptfind.Found
	for _, sc := range m.scripts {
		if sc.Name == name {
			out = append(out, scriptfind.Found{ID: sc.ID, Owner: sc.OwnerEmail})
		}
	}
	return out, nil
}

func replace(find, with string) []textpatch.Edit {
	return []textpatch.Edit{{Op: "replace", Find: find, Replace: with}}
}

// The #2919 criteria: a refused patch is kept for its author, the next call
// sends only the fix, and nothing is saved until every gate passes.
func TestARefusedPatchIsKeptAndFixedByTheNext(t *testing.T) {
	store, changes := newMemStore(), memChanges{}
	h := New(Config{Store: store, Changes: changes})
	createDaily(t, h)
	broken := replace(`print("hello")`, `print(1)`+"\n    for i in range(1):\n        fail(\"unreached\")")

	refused := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", Edits: broken, Tags: []string{"kept"}}))
	require.Equal(t, "invalid", refused[fieldStatus])
	assert.Contains(t, refused["pending"], "command=patch name=daily")
	require.Len(t, changes, 1)

	mine := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdGet, Name: "daily"}))
	kept, ok := mine["pending_change"].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, kept["source"], "unreached")
	assert.NotContains(t, mine[fieldSource], "unreached", "the saved version is unchanged")
	theirs := resultFields(t, call(t, h, adminCtx(), manageScriptInput{Command: cmdGet, Name: "daily", OwnerEmail: "jane@example.com"}))
	assert.NotContains(t, theirs, "pending_change", "a pending change is its author's alone")

	saved := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", Edits: replace(`fail("unreached")`, "print(i)")}))
	require.NotEqual(t, "invalid", saved[fieldStatus], saved)
	assert.Empty(t, changes, "a saved change is no longer pending")
	for _, sc := range store.scripts {
		assert.Contains(t, sc.Source, "print(i)")
		assert.Equal(t, []string{"kept"}, sc.Tags, "the rest of the refused edit is saved with it")
	}
}

func TestAPendingChangeToAMovedVersionIsRefused(t *testing.T) {
	store, changes := newMemStore(), memChanges{}
	h := New(Config{Store: store, Changes: changes})
	createDaily(t, h)
	call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", Edits: replace(`print("hello")`, `fail("x")`)})
	require.Len(t, changes, 1)
	for k, c := range changes {
		c.BaseVersion = 99
		changes[k] = c
	}
	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", Edits: replace(`fail("x")`, `print(2)`)})
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), "was made to version 99")
	assert.Empty(t, changes)

	call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", Edits: replace(`print("hello")`, `fail("x")`)})
	require.Len(t, changes, 1)
	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", DiscardPending: true, Edits: replace(`"hello"`, `"bye"`)})
	require.False(t, res.IsError, resultText(res))
	assert.Empty(t, changes)
	for _, sc := range store.scripts {
		assert.Contains(t, sc.Source, `print("bye")`)
	}
}

// Agreement is to the source the gate described (#2919).
func TestAgreementDoesNotCarryToAnEditedChange(t *testing.T) {
	changes := memChanges{}
	store := newMemStore()
	h := New(Config{Store: store, Changes: changes})
	createDaily(t, h)
	var id, source string
	for _, sc := range store.scripts {
		id, source = sc.ID, strings.Replace(sc.Source, "hello", "pending", 1)
		require.NoError(t, changes.PutChange(context.Background(), scriptpending.Change{
			ScriptID: id, Author: "jane@example.com", BaseVersion: sc.Version, Source: source, Described: scriptpending.Digest(source), Fields: []byte(`{}`),
		}))
	}
	sc, _ := h.viewable(authorCtx(), manageScriptInput{Name: "daily"})
	same := manageScriptInput{Name: "daily", UserAgreed: true}
	res, refused, err := h.patched(authorCtx(), sc, &same)
	require.NoError(t, err)
	require.Nil(t, refused)
	assert.True(t, same.UserAgreed)
	assert.Equal(t, source, res.Body)
	assert.NotNil(t, res.Edits)

	edited := manageScriptInput{Name: "daily", UserAgreed: true, Edits: replace("pending", "other")}
	_, _, err = h.patched(authorCtx(), sc, &edited)
	require.NoError(t, err)
	assert.False(t, edited.UserAgreed, "an edit after the agreement needs it again")

	again := manageScriptInput{Name: "daily", UserAgreed: true, Edits: replace("hello", "pending")}
	_, _, err = h.patched(authorCtx(), sc, &again)
	require.NoError(t, err)
	assert.True(t, again.UserAgreed, "the refused patch sent again is the change described")
}

// The #2941 criteria.
func TestAScriptIsFoundByNameAlone(t *testing.T) {
	store := newMemStore()
	h := New(Config{Store: store, Names: memNames{store}})
	createDaily(t, h)
	stranger := callerCtx("lee@example.com", "analyst")

	got := resultFields(t, call(t, h, stranger, manageScriptInput{Command: cmdGet, Name: "daily"}))
	assert.Equal(t, "jane@example.com", got[fieldOwner])
	for _, cmd := range []string{cmdOutline, cmdGetContent, cmdVersions} {
		res := call(t, h, stranger, manageScriptInput{Command: cmd, Name: "daily"})
		assert.False(t, res.IsError, resultText(res))
	}
	_, refused := h.owned(stranger, manageScriptInput{Name: "daily"})
	require.NotNil(t, refused)
	assert.Contains(t, resultText(refused), "jane@example.com's, not yours")
	sc, refused := h.owned(adminCtx(), manageScriptInput{Name: "daily"})
	require.Nil(t, refused, "an administrator runs a colleague's script by name")
	assert.Equal(t, "jane@example.com", sc.OwnerEmail)

	res := call(t, h, adminCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", Edits: replace("hello", "bye")})
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), `owner_email "jane@example.com"`)
	for _, s := range store.scripts {
		assert.Contains(t, s.Source, "hello", "nothing was changed")
	}

	res = call(t, h, adminCtx(), manageScriptInput{Command: cmdGet, Name: "nobodys"})
	assert.Contains(t, resultText(res), "not found")
	res = call(t, h, adminCtx(), manageScriptInput{Command: cmdGet, Name: "mcp:script:nonsense"})
	assert.Contains(t, resultText(res), "not found")

	call(t, h, adminCtx(), manageScriptInput{Command: cmdCreate, Name: "daily", Source: tested(inMain("print(\"mine\")\n"))})
	own := resultFields(t, call(t, h, adminCtx(), manageScriptInput{Command: cmdGet, Name: "daily"}))
	assert.Equal(t, "admin@example.com", own[fieldOwner], "the caller's own script wins")
	res = call(t, h, stranger, manageScriptInput{Command: cmdGet, Name: "daily"})
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), "jane@example.com")
	assert.Contains(t, resultText(res), "admin@example.com")
}
