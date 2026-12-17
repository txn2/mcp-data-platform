package scriptlayer

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlint"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// untidy is a valid new-shape script in a layout nobody would store.
const untidy = "def main():\n  '''Exports one row.'''\n  platform.export(name='x',rows=[{'a':1}],format='csv')  # the output\n" +
	"def test_main():\n  '''Exports it.'''\n  main()\n  assert.eq(testing.outputs().exports[0].rows[0]['a'],1)\n"

// tidy is untidy as the formatter stores it.
const tidy = "def main():\n    \"\"\"Exports one row.\"\"\"\n    platform.export(name = \"x\", rows = [{\"a\": 1}], format = \"csv\")  # the output\n" +
	"\ndef test_main():\n    \"\"\"Exports it.\"\"\"\n    main()\n    assert.eq(testing.outputs().exports[0].rows[0][\"a\"], 1)\n"

// A save stores the formatted source and says so; saving that source again
// changes nothing in it (#1937).
func TestGates_CreateAndUpdateStoreTheFormattedSource(t *testing.T) {
	h, store := newHandle()
	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdCreate, Name: "daily", Source: untidy})
	fields := resultFields(t, res)
	require.Equal(t, "created", fields[fieldStatus], resultText(res))
	assert.Equal(t, true, fields["source_formatted"])
	require.Len(t, store.scripts, 1)
	for _, sc := range store.scripts {
		assert.Equal(t, tidy, sc.Source)
	}

	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdUpdate, Name: "daily", Source: tidy})
	fields = resultFields(t, res)
	require.Equal(t, "updated", fields[fieldStatus], resultText(res))
	assert.NotContains(t, fields, "source_formatted", "already formatted source is stored as sent")
	for _, sc := range store.scripts {
		assert.Equal(t, tidy, sc.Source)
	}
}

// A new script is refused on save while it has any finding, with the rule, the
// line and a hint; the corrected script saves (#1938, #1944).
func TestGates_CreateRefusesAFindingAndNamesIt(t *testing.T) {
	h, store := newHandle()
	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "daily", Source: "rows = platform.query(\"SELECT 1\")\nprint(rows)\n",
	})
	fields := resultFields(t, res)
	require.Equal(t, "invalid", fields[fieldStatus])
	assert.Empty(t, store.scripts)
	findings, _ := fields["findings"].([]any)
	require.NotEmpty(t, findings)
	// A source with no main() is a library, and a library may not name
	// platform; its work at the top level is the other finding (#1941).
	rules := map[string]bool{}
	for _, f := range findings {
		m, _ := f.(map[string]any)
		rule, _ := m["rule"].(string)
		rules[rule] = true
		assert.NotEmpty(t, m["hint"])
	}
	assert.True(t, rules[scriptlint.RuleLibraryEffect], "%v", rules)
	assert.True(t, rules[scriptlint.RuleTopLevelWork], "%v", rules)
	// The formatted source is the whole script again; a refusal leaves it out
	// unless asked (#2114).
	assert.NotContains(t, fields, "formatted_source")
	verbose := resultFields(t, call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "daily", Source: "rows = platform.query(\"SELECT 1\")\nprint(rows)\n", Verbose: true,
	}))
	assert.Contains(t, verbose, "formatted_source")

	res = call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "daily", Source: tested(inMain("rows = [1]\nprint(rows)\n")),
	})
	assert.Equal(t, "created", resultFields(t, res)[fieldStatus], resultText(res))
}

// validate reports the gates' findings without saving, with the formatted
// source beside them only when verbose (#3106), and ok says whether a save
// would go through.
func TestGates_ValidateReportsWithoutSaving(t *testing.T) {
	h, store := newHandle()
	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdValidate, Source: "def main():\n    print(1)\n"})
	fields := resultFields(t, res)
	assert.Equal(t, false, fields["ok"])
	assert.NotContains(t, fields, "formatted_source", "validate leaves the source out unless verbose (#3106)")
	findings, _ := fields["findings"].([]any)
	require.Len(t, findings, 1)
	f, _ := findings[0].(map[string]any)
	assert.Equal(t, scriptlint.RuleMissingDocstring, f["rule"])
	assert.EqualValues(t, 1, f["line"])
	assert.Empty(t, store.scripts)

	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdValidate, Source: untidy, Verbose: true})
	fields = resultFields(t, res)
	assert.Equal(t, true, fields["ok"])
	assert.Equal(t, tidy, fields["formatted_source"])
}

// A script saved before the gates, written to the store as it was then, is
// refused on its next save for the findings it already carried: every script
// is held to the same rules (#1965).
func TestGates_AScriptSavedBeforeTheGatesIsHeldToThemOnItsNextSave(t *testing.T) {
	h, store := newHandle()
	const old = "for r in run.params[\"ids\"]:\n    platform.call(\"x\", {\"id\": r})\n"
	sc := &script.Script{
		Name: "old", DisplayName: "Old", Source: old, OwnerEmail: "jane@example.com",
		Enabled: true, Status: script.StatusActive,
	}
	require.NoError(t, store.Create(context.Background(), sc, script.Author{Email: "jane@example.com"}))

	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdUpdate, Name: "old", Source: "# still loops\n" + old})
	fields := resultFields(t, res)
	require.Equal(t, "invalid", fields[fieldStatus], resultText(res))
	rules := map[any]bool{}
	list, _ := fields["findings"].([]any)
	for _, f := range list {
		if m, _ := f.(map[string]any); m["severity"] == "error" {
			rules[m["rule"]] = true
		}
	}
	assert.True(t, rules[scriptlint.RuleTopLevelWork], "%v", list)
	assert.True(t, rules[scriptlint.RuleCallInLoop], "%v", list)
}

// A save a gate refused tells a persona that may post platform feedback how
// to report a gate that forces a workaround, the first time in the session;
// so does a source over the size limit; a persona that may not post is told
// nothing (#2885).
func TestGates_ARefusalCarriesThePlatformFeedbackNoteOnce(t *testing.T) {
	feedbackprompt.SetGate(func(_ context.Context, persona string) bool { return persona == "analyst" })
	t.Cleanup(func() { feedbackprompt.SetGate(nil) })
	h, _ := newHandle()
	in := manageScriptInput{Command: cmdCreate, Name: "daily", Source: "rows = platform.query(\"SELECT 1\")\nprint(rows)\n"}
	// The gate sentence is recorded once per session for the life of the
	// process, so each run names sessions of its own (the schedule lane runs
	// a test several times in one binary).
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	session := func(id, persona string) context.Context {
		pc := middleware.GetPlatformContext(authorCtx())
		pc.SessionID, pc.PersonaName = id+"_"+run, persona
		return middleware.WithPlatformContext(context.Background(), pc)
	}

	ctx := session("dps_gate_1", "analyst")
	first := resultFields(t, call(t, h, ctx, in))
	require.Equal(t, "invalid", first[fieldStatus])
	assert.Contains(t, first["platform_feedback"], "action=report")
	assert.Equal(t, feedbackprompt.LabelGate, middleware.GetPlatformContext(ctx).FeedbackPrompt)
	assert.NotContains(t, resultFields(t, call(t, h, ctx, in)), "platform_feedback", "given once per session")
	assert.NotContains(t, resultFields(t, call(t, h, session("dps_gate_2", "viewer"), in)), "platform_feedback")

	big := manageScriptInput{Command: cmdCreate, Name: "big", Source: strings.Repeat("#", script.MaxSourceBytes+1)}
	res := call(t, h, session("dps_gate_3", "analyst"), big)
	assert.Contains(t, resultText(res), "over the")
	assert.Contains(t, resultText(res), "action=report")
	res = call(t, h, session("dps_gate_3", "analyst"), big)
	assert.NotContains(t, resultText(res), "action=report", "given once per session")
	assert.NotContains(t, resultText(call(t, h, session("dps_gate_4", "analyst"), manageScriptInput{Command: cmdCreate, Name: "x"})),
		"action=report", "a refusal other than the size limit carries nothing")
}
