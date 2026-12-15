package scripttest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
)

// muted sends a summary, or only logs it while muted (#3077).
const muted = `def main():
    """Sends the summary, or only logs it while muted."""
    if platform.env("MUTED", "no") == "yes":
        print("muted")
        return
    platform.notify("ops", "Daily summary")
`

// runWith runs the tests in source, answering "run_1" from rec.
func runWith(t *testing.T, source string, rec *scriptrec.Recording) *Report {
	t.Helper()
	report, err := Run(context.Background(), Request{
		Source: source, Name: "s",
		Load: func(_ context.Context, id string) (*scriptrec.Recording, error) {
			if id != "run_1" {
				return nil, scriptrec.ErrNotFound
			}
			return rec, nil
		},
	})
	require.NoError(t, err)
	return report
}

func passed(t *testing.T, report *Report) map[string]Result {
	t.Helper()
	out := map[string]Result{}
	for _, r := range report.Tests {
		out[r.Name] = r
	}
	return out
}

// testing.set_run(variables=, environment=) sets what platform.env and
// platform.environment read for the rest of the test, and the next test
// reads its own (#3077).
func TestSetRunSetsVariablesAndEnvironment(t *testing.T) {
	rec := &scriptrec.Recording{
		RunID: "run_1", Preview: true, Environment: "dev",
		Variables: map[string]string{"MUTED": "no", "REGION": "east"}, Params: map[string]any{"limit": 3.0},
	}
	report := runWith(t, muted+`
def test_muted():
    """Nothing is sent while muted."""
    testing.set_run(variables = {"MUTED": "yes"})
    main()
    assert.eq(len(testing.outputs().notifies), 0)

def test_loud():
    """One notification when not muted."""
    testing.set_run(variables = {"MUTED": "no"})
    testing.answer("notify", {"action": "send", "channel": "ops"}, {
        "channel": "ops", "kind": "chat", "queued": 1, "delivered": False, "detail": "accepted for delivery"})
    main()
    assert.eq(len(testing.outputs().notifies), 1)

def test_replaces_the_whole_set():
    """A name left out reads as not set, and run.params stay the recording's."""
    testing.replay("run_1")
    assert.eq(platform.env("REGION"), "east")
    assert.eq(platform.environment(), "dev")
    testing.set_run(variables = {"MUTED": "yes"}, environment = "prod")
    assert.eq(platform.env("REGION"), None)
    assert.eq(platform.environment(), "prod")
    assert.eq(run.params["limit"], 3)

def test_the_next_test_reads_its_own():
    """What one test set is not read by the next."""
    assert.eq(platform.env("MUTED", "unset"), "unset")
    assert.eq(platform.environment(), None)

def test_a_number_is_refused():
    """A variable is text."""
    testing.set_run(variables = {"MUTED": 1})

def test_an_environment_is_a_name():
    """An environment is a string."""
    testing.set_run(environment = 3)
`, rec)
	got := passed(t, report)
	for _, name := range []string{"test_muted", "test_loud", "test_replaces_the_whole_set", "test_the_next_test_reads_its_own"} {
		assert.True(t, got[name].Passed, "%s: %s", name, got[name].Failure)
	}
	assert.False(t, got["test_a_number_is_refused"].Passed)
	assert.Contains(t, got["test_a_number_is_refused"].Failure, "MUTED is int, not a string")
	assert.False(t, got["test_an_environment_is_a_name"].Passed)
	assert.Contains(t, got["test_an_environment_is_a_name"].Failure, "environment is the environment's name")
}

// rates reads one recorded table, once per currency asked for (#3078).
const rates = `def rate(code):
    """The rate for one currency."""
    rows = platform.query("SELECT code, rate FROM rates")["rows"]
    return [r["rate"] for r in rows if r["code"] == code][0]

def main():
    """Reports one rate."""
    platform.result(rate("EUR"))
`

// ratesTable answers the rates query, and a create with an acknowledgement.
type ratesTable struct{ calls int }

func (u *ratesTable) CallTool(_ context.Context, name string, _ map[string]any) (map[string]any, error) {
	u.calls++
	if name != scriptrun.ToolQuery {
		return map[string]any{"ok": true}, nil
	}
	return map[string]any{
		"columns": []any{"code", "rate"},
		"rows": []any{
			map[string]any{"code": "EUR", "rate": "1.08"},
			map[string]any{"code": "JPY", "rate": "0.0066"},
		},
		"stats": map[string]any{"row_count": 2.0},
	}, nil
}

// recordSource runs source's main once against up and returns its recording.
func recordSource(t *testing.T, source string, up scriptrun.Caller) *scriptrec.Recording {
	t.Helper()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rec := scriptrec.NewRecorder(scriptrec.Header{RunID: "run_1", FireTime: at, MaxRows: scriptrun.DraftMaxRows, Preview: true})
	_, err := scriptrun.Run(context.Background(), scriptrun.Options{Source: source, Name: "s", RunID: "run_1", FireTime: at, Caller: up, OnCall: rec.OnCall})
	require.NoError(t, err)
	data, reason := rec.Finish()
	require.Empty(t, reason)
	decoded, err := scriptrec.Decode(data)
	require.NoError(t, err)
	return decoded
}

// A test that reads a recorded table once more than the draft did gets its
// recorded answer again, and its notes say so (#3078).
func TestATestRepeatsARecordedRead(t *testing.T) {
	rec := recordSource(t, rates, &ratesTable{})
	report := runWith(t, rates+`
def test_rates():
    """Both currencies are read from the recorded table."""
    testing.replay("run_1")
    assert.eq(rate("EUR"), "1.08")
    assert.eq(rate("JPY"), "0.0066")
`, rec)
	got := report.Tests[0]
	require.True(t, got.Passed, got.Failure)
	assert.Contains(t, got.Notes, `platform.query("SELECT code, rate FROM rates") was answered again with its last recorded answer, once; `+
		`the recording holds 1 answer for it`)
}

// A write made once more than the recording holds fails as it always did.
func TestATestNeverRepeatsAWrite(t *testing.T) {
	const create = `def main():
    """Files one export."""
    platform.call("manage_resource", {"action": "create", "filename": "a.csv"})
`
	rec := recordSource(t, create, &ratesTable{})
	report := runWith(t, create+`
def test_twice():
    """A create made twice."""
    testing.replay("run_1")
    main()
    main()
    assert.eq(1, 1)
`, rec)
	got := report.Tests[0]
	assert.False(t, got.Passed)
	assert.Contains(t, got.Failure, "and it was called again")
}

// The replay a save runs against earlier runs stays strict: a script changed
// to query twice is still reported as making a new call.
func TestTheSaveReplayStaysStrict(t *testing.T) {
	rec := recordSource(t, rates, &ratesTable{})
	out := Replay(context.Background(), Request{Source: rates, Name: "s"}, rec)
	assert.Empty(t, out.Missing, "main reads once: nothing missing")
	changed := `def rate(code):
    """The rate for one currency."""
    rows = platform.query("SELECT code, rate FROM rates")["rows"]
    return [r["rate"] for r in rows if r["code"] == code][0]

def main():
    """Reports two rates."""
    platform.result([rate("EUR"), rate("JPY")])
`
	out = Replay(context.Background(), Request{Source: changed, Name: "s"}, rec)
	assert.Equal(t, `platform.query("SELECT code, rate FROM rates")`, out.Missing)
}

func TestTimesSaysHowOften(t *testing.T) {
	assert.Equal(t, "once", times(1))
	assert.Equal(t, "twice", times(2))
	assert.Equal(t, "3 times", times(3))
	assert.Equal(t, []string{`q was answered again with its last recorded answer, twice; the recording holds 2 answers for it`},
		repeatedNotes([]scriptrec.Repeated{{Call: "q", Times: 2, Held: 2}}))
}
