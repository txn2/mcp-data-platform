package several

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlint"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

func TestTheListsAreReadInEveryForm(t *testing.T) {
	for sent, want := range map[string]Names{
		`["a", "b"]`:       {"a", "b"},
		`"[\"a\", \"b\"]"`: {"a", "b"},
		`" [\"a\"] "`:      {"a"},
		`"a"`:              {"a"},
		`[]`:               {},
		`null`:             nil,
	} {
		var got Names
		require.NoError(t, json.Unmarshal([]byte(sent), &got), sent)
		assert.Equal(t, want, got, sent)
	}
	var edit textpatch.Edit
	require.NoError(t, json.Unmarshal([]byte(`{"op": "append", "text": "x"}`), &edit))
	entry := Entry{Name: "a", OwnerEmail: "jane@example.com", BaseVersion: 3, Edits: []textpatch.Edit{edit}}
	list := `[{"name": "a", "owner_email": "jane@example.com", "base_version": 3, "edits": [{"op": "append", "text": "x"}]}]`
	asText, err := json.Marshal(list)
	require.NoError(t, err)
	for _, sent := range []string{list, string(asText)} {
		var got List
		require.NoError(t, json.Unmarshal([]byte(sent), &got), sent)
		assert.Equal(t, List{entry}, got, sent)
	}
	for sent, into := range map[string]any{
		`{"a": 1}`: &Names{}, `""`: &Names{}, `[1]`: &Names{}, `"[1"`: &Names{},
		`"a"`: &List{}, `[{"name": "a", "edit": []}]`: &List{}, `"[{\"name\": \"a\"}] [{\"name\": \"b\"}]"`: &List{},
	} {
		assert.Error(t, json.Unmarshal([]byte(sent), into), sent)
	}
	assert.False(t, Named{}.Given())
	assert.True(t, Named{Names: Names{}}.Given())
	assert.True(t, Named{Scripts: List{}}.Given())
}

// TestPropertiesDescribeEachEdit: an entry's edits carry the patch grammar, so
// a key inside one is checked as it is in the edits of one script (#1804).
func TestPropertiesDescribeEachEdit(t *testing.T) {
	props := Properties()
	require.Len(t, props, 2)
	scripts, _ := props["scripts"].(map[string]any)
	entry, _ := scripts["items"].(map[string]any)
	fields, _ := entry["properties"].(map[string]any)
	require.NotNil(t, fields["edits"])
	assert.Equal(t, textpatch.PropertiesMap()["edits"], fields["edits"])
	assert.Equal(t, false, entry["additionalProperties"])
}

// world is a store of scripts by name, each owned by who its name says, and
// what the layer was asked to do with them.
type world struct {
	script.Store
	scripts map[string]*script.Script
	saved   []string
	landed  []string
	err     error
}

func (w *world) UpdateTogether(_ context.Context, edits []script.Edit) error {
	if w.err != nil {
		return w.err
	}
	for _, e := range edits {
		e.After.Version++
		w.scripts[e.After.Name] = e.After
		w.saved = append(w.saved, e.After.Name)
	}
	return nil
}

func newWorld(names ...string) (*world, Layer) {
	w := &world{scripts: map[string]*script.Script{}}
	for _, name := range names {
		w.scripts[name] = &script.Script{
			ID: "id-" + name, Name: name, OwnerEmail: "jane@example.com", Version: 1, Enabled: true, Status: script.StatusActive,
			Source: fmt.Sprintf("def main():\n    \"\"\"Reads one.\"\"\"\n    print(%q, \"sales.orders\")\n", name),
		}
	}
	return w, Layer{
		Store: w, Author: script.Author{Email: "jane@example.com"},
		Find: func(_ context.Context, name, owner string, change bool) (*script.Script, string) {
			for _, sc := range w.scripts {
				if sc.Name == name || "mcp:script:"+sc.ID == name {
					if change && owner == "bob@example.com" {
						return nil, "that script is not yours"
					}
					out := *sc
					return &out, ""
				}
			}
			return nil, fmt.Sprintf("script %q not found", name)
		},
		Held: func(_ context.Context, sc *script.Script) string {
			if sc.Name == "held" {
				return "you have a pending change"
			}
			return ""
		},
		Check: func(_ context.Context, _ *script.Script, source string) scriptsave.Result {
			res := scriptsave.Result{Lint: scriptlint.Result{Source: strings.TrimRight(source, "\n") + "\n"}, ChangeSummary: "Moved."}
			if strings.Contains(source, `"refused"`) {
				res.Refusal, res.ChangeNeeded = "it behaves differently", true
			}
			if strings.Contains(source, `"grows"`) {
				res.Lint.Source += "#" + strings.Repeat("x", script.MaxSourceBytes)
			}
			return res
		},
		Landed: func(_ context.Context, before, after *script.Script, out map[string]any) {
			w.landed = append(w.landed, fmt.Sprintf("%s %d to %d", after.Name, before.Version, after.Version))
			out["message"] = "saved " + after.Name
		},
	}
}

func move(to string) []textpatch.Edit {
	return []textpatch.Edit{{Op: textpatch.OpReplace, Find: "sales.orders", Replace: to}}
}

func rowsOf(t *testing.T, out map[string]any) map[string]map[string]any {
	t.Helper()
	rows, ok := out["scripts"].([]map[string]any)
	require.True(t, ok, out)
	byName := map[string]map[string]any{}
	for _, row := range rows {
		byName[fmt.Sprint(row["name"])] = row
	}
	return byName
}

func TestPatchSavesEveryScript(t *testing.T) {
	w, l := newWorld("one", "two")
	out, err := l.Patch(t.Context(), Call{Names: Names{"one", "two"}, Edits: move("sales.orders_v2")})
	require.NoError(t, err)
	assert.Equal(t, "updated", out["status"])
	assert.Equal(t, 2, out["count"])
	assert.Equal(t, []string{"one", "two"}, w.saved)
	assert.Equal(t, []string{"one 1 to 2", "two 1 to 2"}, w.landed)
	for name, row := range rowsOf(t, out) {
		assert.Equal(t, 2, row["version"])
		assert.Equal(t, "saved "+name, row["message"])
		assert.Contains(t, row["diff"], "+    print")
		assert.Equal(t, "Moved.", w.scripts[name].ChangeSummary)
		assert.Contains(t, w.scripts[name].Source, "sales.orders_v2")
	}

	// Each script its own edits, against the version it was read at.
	out, err = l.Patch(t.Context(), Call{Scripts: List{
		{Name: "one", BaseVersion: 2, Edits: move("sales.first")}, {Name: "mcp:script:id-two", Edits: move("sales.second")},
	}})
	require.NoError(t, err)
	assert.Equal(t, "updated", out["status"])
	assert.Contains(t, w.scripts["one"].Source, "sales.first_v2")
	assert.Contains(t, w.scripts["two"].Source, "sales.second_v2")
}

// TestPatchSavesNoneWhenOneIsRefused: whatever refuses one script, its row says
// so, the others say only that they would be saved, and nothing is written.
func TestPatchSavesNoneWhenOneIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		entry Entry
		want  string
		code  string
	}{
		"the gate":            {Entry{Name: "two", Edits: move("\", \"refused")}, "behaves differently", ""},
		"an edit":             {Entry{Name: "two", Edits: []textpatch.Edit{{Op: textpatch.OpReplace, Find: "absent"}}}, "", textpatch.CodeNoMatch},
		"a stale version":     {Entry{Name: "two", BaseVersion: 7, Edits: move("x")}, "", textpatch.CodeStaleBase},
		"a pending change":    {Entry{Name: "held", Edits: move("x")}, "pending change", ""},
		"what does not parse": {Entry{Name: "two", Edits: []textpatch.Edit{{Op: textpatch.OpReplace, Find: "main()", Replace: "main("}}}, "does not parse", ""},
		"the stored form":     {Entry{Name: "two", Edits: move("\", \"grows")}, "over", ""},
	} {
		t.Run(name, func(t *testing.T) {
			w, l := newWorld("one", "two", "held")
			call := Call{Scripts: List{{Name: "one", Edits: move("sales.orders_v2")}, c.entry}}
			out, err := l.Patch(t.Context(), call)
			require.NoError(t, err)
			assert.Equal(t, "invalid", out["status"])
			assert.Equal(t, false, out["ok"])
			assert.Contains(t, out["message"], c.entry.Name)
			rows := rowsOf(t, out)
			assert.Equal(t, map[string]any{"name": "one", "owner_email": "jane@example.com", "version": 1, "ok": true}, rows["one"])
			refused := rows[c.entry.Name]
			assert.Equal(t, false, refused["ok"])
			assert.Contains(t, refused["save_refusal"], c.want)
			if c.code != "" {
				assert.Equal(t, c.code, refused["code"])
			}
			asked, _ := out["change_needed"].(bool)
			assert.Equal(t, name == "the gate", asked, "only a missing agreement is asked for")
			assert.Empty(t, w.saved)
			assert.Empty(t, w.landed)

			call.DryRun = true
			out, err = l.Patch(t.Context(), call)
			require.NoError(t, err)
			assert.Equal(t, true, out["dry_run"])
			assert.Equal(t, false, out["ok"])
			assert.Contains(t, out["message"], "refused for "+c.entry.Name)
			assert.NotEmpty(t, rowsOf(t, out)["one"]["diff"], "a dry run shows every script's change")
			assert.NotContains(t, out, "status")
		})
	}
	w, l := newWorld("one")
	out, err := l.Patch(t.Context(), Call{Names: Names{"one"}, Edits: move("x"), DryRun: true})
	require.NoError(t, err)
	assert.Equal(t, true, out["ok"])
	assert.Contains(t, out["message"], "would go through")
	assert.Empty(t, w.saved)
}

func TestACallIsRefusedWhole(t *testing.T) {
	many := make(Names, 0, MaxScripts+1)
	for i := range MaxScripts + 1 {
		many = append(many, fmt.Sprint("s", i))
	}
	one := Named{Names: Names{"one"}}
	for name, c := range map[string]struct {
		call Call
		want string
	}{
		"both lists":         {Call{Names: Names{"one"}, Scripts: List{{Name: "one"}}}, "names or scripts, not both"},
		"a name as well":     {Call{Named: one, Name: "one"}, "not both"},
		"edits beside each":  {Call{Scripts: List{{Name: "one"}}, Edits: move("x")}, "its own edits"},
		"one's base_version": {Call{Named: one, Edits: move("x"), BaseVersion: 1}, "base_version"},
		"none":               {Call{Names: Names{}}, "no script"},
		"too many":           {Call{Names: many}, "names holds 21 scripts, and one call takes at most 20"},
		"too many of each":   {Call{Scripts: make(List, MaxScripts+1)}, "scripts holds 21"},
		"twice":              {Call{Names: Names{"one", "mcp:script:id-one"}}, "names one twice"},
		"not found":          {Call{Names: Names{"one", "gone", "lost"}}, "script \"gone\" not found\nscript \"lost\" not found"},
		"not theirs":         {Call{Named: one, Owner: "bob@example.com"}, "script \"one\": that script is not yours"},
		"not theirs of each": {Call{Scripts: List{{Name: "one"}}, Owner: "bob@example.com"}, "not yours"},
	} {
		t.Run(name, func(t *testing.T) {
			w, l := newWorld("one", "two")
			_, err := l.Patch(t.Context(), c.call)
			var refused RefusedError
			require.ErrorAs(t, err, &refused)
			assert.Contains(t, refused.Error(), c.want)
			assert.Empty(t, w.saved)
		})
	}

	// A script that changed meanwhile, and a caller who went away.
	w, l := newWorld("one")
	w.err = fmt.Errorf("script \"one\" changed: %w", script.ErrVersionConflict)
	_, err := l.Patch(t.Context(), Call{Named: one, Edits: move("x")})
	require.ErrorIs(t, err, script.ErrVersionConflict)
	assert.Empty(t, w.landed)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = l.Patch(gone, Call{Named: one, Edits: move("x")})
	assert.ErrorIs(t, err, context.Canceled)
}

// TestARefusalSaysHowToReportTheGate: the first one of a session, for a persona
// that may post platform feedback (#2885).
func TestARefusalSaysHowToReportTheGate(t *testing.T) {
	feedbackprompt.SetGate(func(context.Context, string) bool { return true })
	t.Cleanup(func() { feedbackprompt.SetGate(nil) })
	pc := middleware.NewPlatformContext("req")
	// The note is given once per session for the life of the process, so each
	// run names a session of its own.
	pc.SessionID, pc.PersonaName = "several-"+strconv.FormatInt(time.Now().UnixNano(), 36), "analyst"
	_, l := newWorld("held")
	out, err := l.Patch(middleware.WithPlatformContext(t.Context(), pc), Call{Names: Names{"held"}, Edits: move("x")})
	require.NoError(t, err)
	assert.NotEmpty(t, out["platform_feedback"])
}

func TestLocateSearchesEveryScript(t *testing.T) {
	w, l := newWorld("one", "two", "three")
	w.scripts["two"].Source = "def main():\n    pass\n"
	w.scripts["three"].Source += "    print(\"sales.orders\")\n"
	l.Parts = func(_ context.Context, app string) ([]string, error) {
		switch app {
		case "shop":
			return []string{"id-one", "id-two", "id-three"}, nil
		case "large":
			return slices.Repeat([]string{"id-one"}, MaxScripts+1), nil
		}
		return nil, errors.New("there is no application " + app)
	}
	q := textpatch.LocateQuery{Find: "sales.orders"}
	for name, c := range map[string]Call{
		"names":       {Names: Names{"one", "two", "three"}},
		"scripts":     {Scripts: List{{Name: "one"}, {Name: "two"}, {Name: "three"}}},
		"application": {Application: "shop"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := l.Locate(t.Context(), c, q)
			require.NoError(t, err)
			assert.Equal(t, 3, out["total"])
			assert.Equal(t, 3, out["searched"])
			assert.Equal(t, false, out["truncated"])
			rows := rowsOf(t, out)
			assert.Len(t, rows, 2, "a script without the text is not listed")
			assert.Equal(t, 1, rows["one"]["count"])
			assert.Len(t, rows["three"]["matches"], 2)
		})
	}

	// The limit is the call's: the last script's matches are counted, not shown.
	q.Limit = 1
	out, err := l.Locate(t.Context(), Call{Application: "shop"}, q)
	require.NoError(t, err)
	rows := rowsOf(t, out)
	assert.Len(t, rows["one"]["matches"], 1)
	assert.Empty(t, rows["three"]["matches"])
	assert.NotNil(t, rows["three"]["matches"])
	assert.Equal(t, 2, rows["three"]["count"])
	assert.Equal(t, 3, out["total"])
	assert.Equal(t, true, out["truncated"])

	out, err = l.Locate(t.Context(), Call{Application: "shop"}, textpatch.LocateQuery{Find: "absent"})
	require.NoError(t, err)
	assert.Equal(t, []map[string]any{}, out["scripts"])

	for want, c := range map[string]Call{
		"not both":                            {Application: "shop", Name: "one"},
		"there is no application nope":        {Application: "nope"},
		"application large holds 21 scripts":  {Application: "large"},
		"names or scripts holds no script":    {Names: Names{}},
		"script \"gone\" not found":           {Names: Names{"gone"}},
		"names holds 21 scripts, and one cal": {Names: make(Names, MaxScripts+1)},
	} {
		_, err := l.Locate(t.Context(), c, q)
		require.ErrorContains(t, err, want)
	}
	_, err = l.Locate(t.Context(), Call{Application: "shop"}, textpatch.LocateQuery{})
	require.ErrorAs(t, err, new(RefusedError), "a query of nothing is the caller's to fix")
	l.Parts = nil
	_, err = l.Locate(t.Context(), Call{Application: "shop"}, q)
	assert.ErrorContains(t, err, "unavailable")
}
