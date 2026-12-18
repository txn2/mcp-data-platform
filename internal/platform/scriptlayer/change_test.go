package scriptlayer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptfind"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/drafted"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptpending"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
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

// behavior is a script whose result the replay of its tests compares, at v.
func behavior(v int) string {
	return fmt.Sprintf(`def main():
    """Publishes a number."""
    platform.result({"v": %d})

def test_main():
    """The number is published."""
    main()
    assert.eq(testing.outputs().result, {"v": %d})
`, v, v)
}

// replayed answers one recorded run of any script, which is what a save
// compares the new source's behavior over.
type replayed struct {
	scriptrec.Store
	data []byte
}

func (r replayed) Recent(_ context.Context, scriptID string, _ int) ([]scriptrec.Stored, error) {
	return []scriptrec.Stored{{RunID: "dpx_1", ScriptID: scriptID, Kind: scriptrec.KindRun, Succeeded: true, Data: r.data}}, nil
}

func (replayed) Keep(context.Context, string, string, []string) error { return nil }

// behaviorHandle is a layer holding one saved script, "daily", that publishes
// 1 and has run once, so an edit of the number is a change of behavior.
func behaviorHandle(t *testing.T) (*Handle, *memStore, memChanges) {
	t.Helper()
	data, err := scriptrec.Encode(&scriptrec.Recording{RunID: "dpx_1"})
	require.NoError(t, err)
	store, changes := newMemStore(), memChanges{}
	h := New(Config{Store: store, Changes: changes, Recordings: replayed{data: data}})
	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdCreate, Name: "daily", Source: behavior(1)})
	require.False(t, res.IsError, resultText(res))
	require.Len(t, store.scripts, 1)
	return h, store, changes
}

func only(t *testing.T, store *memStore) *script.Script {
	t.Helper()
	for _, sc := range store.scripts {
		return sc
	}
	t.Fatal("no script is saved")
	return nil
}

func edits(pairs ...string) []textpatch.Edit {
	out := make([]textpatch.Edit, 0, len(pairs)/2)
	for pair := range slices.Chunk(pairs, 2) {
		out = append(out, replace(pair[0], pair[1])...)
	}
	return out
}

// TestAgreementIsToTheSourceTheCallSaves is #3167: with or without a pending
// change, a patch carrying the summary and the agreement saves in that call,
// and one without the agreement is refused with the differences.
func TestAgreementIsToTheSourceTheCallSaves(t *testing.T) {
	const summary = "Publishes three."
	fix := edits(`result({"v": 2})`, `result({"v": 3})`, `result, {"v": 1}`, `result, {"v": 3}`)
	pend := func(t *testing.T) (*Handle, *memStore, memChanges) {
		t.Helper()
		h, store, changes := behaviorHandle(t)
		refused := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", Edits: edits(`result({"v": 1})`, `result({"v": 2})`)}))
		require.Contains(t, refused[fieldMessage], "a test failed")
		require.Len(t, changes, 1)
		return h, store, changes
	}

	h, store, changes := pend(t)
	for _, in := range []manageScriptInput{
		{ChangeSummary: summary}, {UserAgreed: true},
	} {
		h, store, _ := pend(t)
		in.Command, in.Name, in.Edits = cmdPatch, "daily", fix
		refused := resultFields(t, call(t, h, authorCtx(), in))
		assert.Equal(t, true, refused["change_needed"], refused)
		assert.NotEmpty(t, refused["differences"])
		assert.Equal(t, 1, only(t, store).Version)
	}
	saved := resultFields(t, call(t, h, authorCtx(), manageScriptInput{
		Command: cmdPatch, Name: "daily", Edits: fix, ChangeSummary: summary, UserAgreed: true,
	}))
	require.Equal(t, "updated", saved[fieldStatus], saved)
	sc := only(t, store)
	assert.Contains(t, sc.Source, `platform.result({"v": 3})`)
	assert.Equal(t, summary, sc.ChangeSummary)
	assert.Equal(t, "jane@example.com", sc.ChangeAgreedBy)
	assert.Empty(t, changes)

	// The summary and the agreement alone save the pending change, by patch
	// and by update.
	for _, cmd := range []string{cmdPatch, cmdUpdate} {
		h, store, _ := behaviorHandle(t)
		call(t, h, authorCtx(), manageScriptInput{Command: cmdPatch, Name: "daily", Edits: edits(`result({"v": 1})`, `result({"v": 3})`, `result, {"v": 1}`, `result, {"v": 3}`)})
		require.Equal(t, 1, only(t, store).Version)
		out := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmd, Name: "daily", ChangeSummary: summary, UserAgreed: true}))
		assert.Equal(t, "updated", out[fieldStatus], out)
		assert.Equal(t, summary, only(t, store).ChangeSummary)
	}
}

// TestDraftsActOnThePendingChange is #3168: test, validate and run_draft take
// edits, keep them as the caller's pending change, and read it when a call
// sends no source.
func TestDraftsActOnThePendingChange(t *testing.T) {
	h, store, changes := behaviorHandle(t)
	author := authorCtx()

	failing := resultFields(t, call(t, h, author, manageScriptInput{Command: cmdTest, Name: "daily", Edits: edits(`result, {"v": 1}`, `result, {"v": 7}`), Tags: []string{"kept"}}))
	assert.Equal(t, false, failing["ok"], failing)
	assert.Equal(t, drafted.PendingChange, failing["source_used"])
	assert.Contains(t, failing["pending"], "command=patch name=daily")
	require.Len(t, changes, 1)

	again := resultFields(t, call(t, h, author, manageScriptInput{Command: cmdTest, Name: "daily"}))
	assert.Equal(t, false, again["ok"], "the edited test is the one tested")
	assert.Equal(t, drafted.PendingChange, again["source_used"])
	assert.NotContains(t, again, "pending", "a call with no edits keeps nothing")

	validated := resultFields(t, call(t, h, author, manageScriptInput{Command: cmdValidate, Name: "daily", Edits: edits(`result({"v": 1})`, `result({"v": 7})`)}))
	assert.Equal(t, drafted.PendingChange, validated["source_used"])
	assert.Equal(t, true, validated["change_needed"], validated)
	passing := resultFields(t, call(t, h, author, manageScriptInput{Command: cmdTest, Name: "daily"}))
	assert.Equal(t, true, passing["ok"], passing)

	assert.Equal(t, 1, only(t, store).Version, "nothing is saved")
	saved := resultFields(t, call(t, h, author, manageScriptInput{Command: cmdPatch, Name: "daily", ChangeSummary: "Seven.", UserAgreed: true}))
	require.Equal(t, "updated", saved[fieldStatus], saved)
	assert.Contains(t, only(t, store).Source, `{"v": 7}`)
	assert.Equal(t, []string{"kept"}, only(t, store).Tags, "a pending change keeps the fields sent with it")
	after := resultFields(t, call(t, h, author, manageScriptInput{Command: cmdTest, Name: "daily"}))
	assert.Equal(t, drafted.Saved, after["source_used"])
	sent := resultFields(t, call(t, h, author, manageScriptInput{Command: cmdTest, Source: behavior(4)}))
	assert.Equal(t, drafted.Sent, sent["source_used"])
}

// What a call with edits is refused, each leaving what was pending as it was.
func TestEditedDraftRefusals(t *testing.T) {
	h, store, changes := behaviorHandle(t)
	author := authorCtx()
	ok := edits(`{"v": 1})`+"\n\ndef", `{"v": 1})`+"\n\n\ndef")
	for name, c := range map[string]struct {
		in   manageScriptInput
		want string
	}{
		"an anchor that is not there": {manageScriptInput{Edits: replace("no such text", "x")}, "PATCH_NO_MATCH"},
		"source as well":              {manageScriptInput{Source: behavior(2), Edits: ok}, "source or edits, not both"},
		"an older version":            {manageScriptInput{BaseVersion: 9, Edits: ok}, "PATCH_STALE_BASE"},
		"no source left":              {manageScriptInput{Edits: []textpatch.Edit{{Op: "replace", Pattern: `(?s).+`, Replace: ""}}}, "no source"},
		"too long":                    {manageScriptInput{Edits: []textpatch.Edit{{Op: "append", Text: "# " + strings.Repeat("x", script.MaxSourceBytes)}}}, "over the"},
	} {
		for _, cmd := range []string{cmdTest, cmdValidate, cmdRunDraft} {
			c.in.Command, c.in.Name = cmd, "daily"
			res := call(t, h, author, c.in)
			require.True(t, res.IsError, "%s %s: %s", cmd, name, resultText(res))
			assert.Contains(t, resultText(res), c.want, "%s %s", cmd, name)
		}
	}
	assert.Empty(t, changes)

	// Another person's script, and one named without its owner.
	stranger := call(t, h, callerCtx("lee@example.com", "analyst"), manageScriptInput{Command: cmdTest, Name: "daily", OwnerEmail: "jane@example.com", Edits: ok})
	assert.True(t, stranger.IsError)
	assert.Empty(t, changes)

	none := New(Config{Store: store})
	res := call(t, none, author, manageScriptInput{Command: cmdTest, Name: "daily", Edits: ok})
	assert.Contains(t, resultText(res), "keeps no pending changes")
	down := New(Config{Store: store, Changes: failingChanges{changes}})
	res = call(t, down, author, manageScriptInput{Command: cmdTest, Name: "daily", Edits: ok})
	assert.Contains(t, resultText(res), "could not be kept")
	assert.NotContains(t, resultText(res), "db down", "the store's error stays in the log")

	inRun := middleware.WithPlatformContext(author, &middleware.PlatformContext{UserEmail: "jane@example.com", Source: middleware.SourceScript})
	res = call(t, h, inRun, manageScriptInput{Command: cmdTest, Name: "daily", Edits: ok})
	assert.Contains(t, resultText(res), "which a script run has none of")
	assert.Empty(t, changes)

	dry := resultFields(t, call(t, h, author, manageScriptInput{Command: cmdTest, Name: "daily", DryRun: true, Edits: edits(`result, {"v": 1}`, `result, {"v": 7}`)}))
	assert.Equal(t, false, dry["ok"])
	assert.Empty(t, changes, "a dry run keeps nothing")
}

// failingChanges cannot keep anything.
type failingChanges struct{ memChanges }

func (failingChanges) PutChange(context.Context, scriptpending.Change) error {
	return errors.New("db down")
}

// TestADryRunPatchSaysWhatASaveWould is #3168's other half: the gate runs on
// the edited source, nothing is saved, and the pending change stays as it was.
func TestADryRunPatchSaysWhatASaveWould(t *testing.T) {
	h, store, changes := behaviorHandle(t)
	author := authorCtx()
	call(t, h, author, manageScriptInput{Command: cmdPatch, Name: "daily", Edits: edits(`result({"v": 1})`, `result({"v": 2})`)})
	require.Len(t, changes, 1)
	before := changes[only(t, store).ID+"/jane@example.com"]
	both := edits(`result({"v": 2})`, `result({"v": 3})`, `result, {"v": 1}`, `result, {"v": 3}`)

	run := func(in manageScriptInput) map[string]any {
		t.Helper()
		in.Command, in.Name, in.DryRun = cmdPatch, "daily", true
		out := resultFields(t, call(t, h, author, in))
		assert.Equal(t, true, out["dry_run"])
		assert.Equal(t, before, changes[only(t, store).ID+"/jane@example.com"])
		assert.Equal(t, 1, only(t, store).Version)
		assert.NotNil(t, out["findings"])
		assert.NotNil(t, out["differences"])
		return out
	}
	refused := run(manageScriptInput{Edits: both})
	assert.Equal(t, false, refused["ok"])
	assert.Equal(t, true, refused["change_needed"])
	assert.NotEmpty(t, refused["differences"])
	assert.Equal(t, []any{"dpx_1"}, refused["replayed"])
	tests, _ := refused["tests"].(map[string]any)
	assert.EqualValues(t, 1, tests["passed"], tests)
	assert.Contains(t, refused["diff"], `{"v": 3}`)

	agreed := run(manageScriptInput{Edits: both, ChangeSummary: "Three.", UserAgreed: true})
	assert.Equal(t, true, agreed["ok"], agreed)
	assert.NotContains(t, agreed, "save_refusal")

	failing := run(manageScriptInput{Edits: edits(`result({"v": 2})`, `result({"v": 4})`)})
	assert.Contains(t, failing["save_refusal"], "a test failed")
	broken := run(manageScriptInput{Edits: edits("def main():", "def main(:")})
	assert.Contains(t, broken["save_refusal"], "does not parse")
	assert.NotEmpty(t, broken["findings"])
	empty := run(manageScriptInput{Edits: []textpatch.Edit{{Op: "replace", Pattern: `(?s).+`, Replace: ""}}})
	assert.Contains(t, empty["save_refusal"], "source")
	discarding := run(manageScriptInput{DiscardPending: true, Edits: replace("Publishes a number.", "Publishes one.")})
	assert.Equal(t, true, discarding["ok"], discarding)

	moved := before
	moved.BaseVersion = 9
	changes[only(t, store).ID+"/jane@example.com"] = moved
	res := call(t, h, author, manageScriptInput{Command: cmdPatch, Name: "daily", DryRun: true, Edits: both})
	assert.Contains(t, resultText(res), "This dry run left it")
	assert.Len(t, changes, 1)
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

// brokenChanges keeps nothing.
type brokenChanges struct{ memChanges }

func (brokenChanges) PutChange(context.Context, scriptpending.Change) error {
	return errors.New("the database is down")
}

// TestKeepChange_SaysPendingOnlyWhenItIs: a refusal names a pending change only
// when one was kept, and carries the fields an update sent beside the source.
func TestKeepChange_SaysPendingOnlyWhenItIs(t *testing.T) {
	sc := &script.Script{ID: "s1", Name: "daily", Version: 4}
	input := manageScriptInput{Command: cmdUpdate, Description: "Counts orders."}
	kept := memChanges{}
	for name, tc := range map[string]struct {
		h       *Handle
		sc      *script.Script
		pending bool
	}{
		"kept":                      {&Handle{changes: kept}, sc, true},
		"the store fails":           {&Handle{changes: brokenChanges{}}, sc, false},
		"nowhere to keep it":        {&Handle{}, sc, false},
		"a script not saved before": {&Handle{changes: memChanges{}}, &script.Script{Name: "new"}, false},
	} {
		out := tc.h.keepChange(authorCtx(), tc.sc, input, "x = 1\n", map[string]any{"error": "refused"})
		assert.Equal(t, "refused", out["error"], name)
		assert.Equal(t, tc.pending, out["pending"] != nil, name)
	}
	require.Len(t, kept, 1)
	for _, c := range kept {
		assert.Equal(t, 4, c.BaseVersion)
		assert.Equal(t, "x = 1\n", c.Source)
		assert.Contains(t, string(c.Fields), "Counts orders.")
	}
}
