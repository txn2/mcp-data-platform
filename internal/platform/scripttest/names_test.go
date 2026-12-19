package scripttest

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
)

// served is a deployment that serves one tool the platform does not name.
type served struct{ Contracts }

func (served) ToolNames() []string { return []string{"house_tool"} }

// #3185: a name nothing a script does is recorded under is refused, naming the
// closest one that is; every name a call is recorded under is taken.
func TestANameNothingIsRecordedUnderIsRefused(t *testing.T) {
	d := &declared{contracts: served{contracts}}
	for name, want := range map[string]string{
		"mint_token":               `no call a script makes is named "mint_token"; the closest is "platform.mint_token"`,
		"secret_put":               `the closest is "platform.secret_put"`,
		"platform.secret_puts":     `the closest is "platform.secret_put"`,
		"trino_qury":               `the closest is "trino_query"`,
		"platform.manage_resource": `the closest is "manage_resource"`,
		"appdb.querry":             `the closest is "appdb.query"`,
		"hose_tool":                `the closest is "house_tool"`,
		"__echo":                   `no call a script makes is named`,
		"":                         `no call a script makes is named`,
		"platform.query":           `for platform.query, its calls are answered under trino_query or appdb.query`,
		"read_resource":            `for platform.read_resource, its calls are answered under resource.read`,
		"platform.export":          `testing.outputs()`,
		"env":                      `testing.set_run`,
	} {
		require.ErrorContains(t, d.callable(name), want, name)
	}
	accepted := append(slices.Clone(toolwrite.Names()), recordedMembers...)
	for _, name := range append(accepted, "house_tool", "crm__create_invoice", "appdb.tx_execute", "resource.read") {
		assert.NoError(t, d.callable(name), name)
	}
	require.Error(t, (&declared{}).callable("house_tool"), "a deployment that does not serve it")
}

// Every member of the platform module is recorded under its own name or has
// what a test writes instead, so a new one cannot be left to the closest name.
func TestEveryPlatformMemberIsAnsweredOrExplained(t *testing.T) {
	result, err := scriptrun.Run(context.Background(), scriptrun.Options{
		Source: "def main():\n    \"\"\"Lists the members.\"\"\"\n    print(\",\".join(dir(platform)))\n", Name: "members", RunID: "r",
	})
	require.NoError(t, err)
	members := strings.Split(strings.TrimSpace(result.Log), ",")
	require.Greater(t, len(members), 20)
	for _, m := range members {
		name := "platform." + m
		_, explained := answeredElsewhere[name]
		assert.NotEqual(t, explained, slices.Contains(recordedMembers, name), "%s is in one of the two tables", name)
	}
}

const storesKey = `def main():
    """Stores the key."""
    platform.secret_put("ticket-key", "entered")
`

// The refusal is at the declaration's line, for each builtin that takes a name.
func TestEachBuiltinRefusesTheName(t *testing.T) {
	for _, call := range []string{
		`testing.answer("secret_put", {}, {"set": True})`,
		`testing.answer("secret_put", {}, error = "down")`,
		`testing.answers("secret_put", {}, [{"set": True}])`,
		`testing.sample("secret_put")`,
	} {
		report := runSampled(t, storesKey+"\ndef test_stores():\n    "+call+"\n    main()\n", portalContracts())
		got := report.Tests[0]
		assert.False(t, got.Passed, call)
		assert.Contains(t, got.Failure, `"platform.secret_put"`, call)
		assert.Equal(t, 6, got.Line, call)
	}
}

// refusing answers every call with the refusal its name has.
type refusing map[string]error

func (r refusing) CallTool(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
	return nil, r[name]
}

// recordRefused is recordSource of a run the refusal may have failed.
func recordRefused(t *testing.T, source string, up scriptrun.Caller) *scriptrec.Recording {
	t.Helper()
	rec := scriptrec.NewRecorder(scriptrec.Header{RunID: "run_1", Preview: true})
	_, err := scriptrun.Run(context.Background(), scriptrun.Options{Source: source, Name: "s", RunID: "run_1", Caller: up, OnCall: rec.OnCall})
	require.Error(t, err)
	data, reason := rec.Finish()
	require.Empty(t, reason)
	decoded, err := scriptrec.Decode(data)
	require.NoError(t, err)
	return decoded
}

// A test that fails on a refusal its recording holds says it was recorded, in
// which run, and what replaces it; a failure the recording did not give, and a
// declared one, say nothing of it.
func TestARecordedRefusalSaysItWasRecorded(t *testing.T) {
	const source = `def main():
    """Files the extract."""
    res = platform.call("manage_resource", {"action": "create"})
    platform.result(res)
`
	const branching = `def main():
    """Files the extract, reporting why it could not."""
    res = platform.call("manage_resource", {"action": "create"}, on_error = "return")
    if "error" in res:
        fail("not filed: " + res["error"]["message"])
`
	const test = `
def test_files():
    testing.replay("run_1")
    %DECLARED%
    main()
    assert.true(True)
`
	up := refusing{"manage_resource": scriptsession.NewRefusal("quota: the library is full", map[string]any{"code": "quota", "message": "the library is full"})}
	const note = `recorded in run run_1 and is replayed here; the test made no call. To replace it, declare what the call gets with testing.answer("manage_resource", args, answer), or run a new draft (run_draft)`
	for name, src := range map[string]string{"raised": source, "returned": branching} {
		rec := recordRefused(t, src, up)
		got := runTests(t, src+strings.Replace(test, "%DECLARED%", "pass", 1), rec).Tests[0]
		assert.False(t, got.Passed, name)
		assert.Contains(t, got.Failure, "the library is full", name)
		assert.Contains(t, got.Failure, note, name)

		own := `testing.answer("manage_resource", {}, error = "declared failure")`
		got = runTests(t, src+strings.Replace(test, "%DECLARED%", own, 1), rec).Tests[0]
		assert.Contains(t, got.Failure, "declared failure", name)
		assert.NotContains(t, got.Failure, "was recorded", name)
	}
}

// An output's write the recording refused has no answer to declare.
func TestARecordedOutputRefusalNamesTheDraftAlone(t *testing.T) {
	req := scriptrun.ExportRequest{Name: "weekly", Format: "csv"}
	replay := scriptrec.NewReplay(&scriptrec.Recording{Calls: []scriptrec.Call{{Key: scriptrec.ExportKey(req), Error: "disk full"}}})
	_, err := replay.Exporter().Export(context.Background(), req)
	require.EqualError(t, err, "disk full")
	got := recordedRefusal("in platform.export: disk full", "run_9", replay)
	assert.Contains(t, got, "recorded in run run_9")
	assert.Contains(t, got, "To replace it, run a new draft")
	assert.NotContains(t, got, "testing.answer")
	assert.Empty(t, recordedRefusal("another", "run_9", replay))
}
