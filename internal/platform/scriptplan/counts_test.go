package scriptplan

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestARunSaysWhatItPlannedAndSent counts it on the run, which its history
// shows to everyone who may see the run.
func TestARunSaysWhatItPlannedAndSent(t *testing.T) {
	needs := "NEEDS_ANSWERS = True\n\n"
	next := func(r *script.Run) *script.Run {
		r.ID, r.ContinuesRunID = "sr_3", "sr_2"
		return r
	}
	for name, tt := range map[string]struct {
		fail    int
		runs    []*script.Run
		sources []string
		want    *runwait.Counts
	}{
		"waiting":   {0, []*script.Run{first()}, []string{addMembers(2500)}, &runwait.Counts{Calls: 5, Items: 2500}},
		"sent":      {0, []*script.Run{first(), approvedRun()}, []string{addMembers(2500), addMembers(2500)}, &runwait.Counts{Approved: 5, Sent: 5, SentItems: 2500}},
		"part sent": {4, []*script.Run{first(), approvedRun()}, []string{addMembers(2500), addMembers(2500)}, &runwait.Counts{Approved: 5, Sent: 3, SentItems: 1500}},
		"under every limit": {
			0, []*script.Run{first()}, []string{addMembers(400)}, &runwait.Counts{Calls: 1, Items: 400, Sent: 1, SentItems: 400},
		},
		"under every limit, needing its answers": {
			0, []*script.Run{first()}, []string{needs + addMembers(400)}, &runwait.Counts{Calls: 1, Items: 400, Sent: 1, SentItems: 400},
		},
		"past what was approved": {
			0,
			[]*script.Run{first(), approvedRun()},
			[]string{needs + addMembers(2500), needs + addMembers(3500)},
			&runwait.Counts{Calls: 2, Items: 1000, Approved: 5, Sent: 5, SentItems: 2500},
		},
		"the rest, approved": {
			0,
			[]*script.Run{first(), approvedRun(), next(approvedRun())},
			[]string{needs + addMembers(2500), needs + addMembers(3500), needs + addMembers(3500)},
			&runwait.Counts{Approved: 2, Sent: 2, SentItems: 1000},
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.fail = tt.fail
			var res script.RunResult
			for i, r := range tt.runs {
				res = w.run(r, tt.sources[i])
			}
			assert.Equal(t, tt.want, res.Metrics.Plan, res.Error)
		})
	}
	w := newWorld(t)
	w.plans = false
	assert.Nil(t, w.run(first(), addMembers(400)).Metrics.Plan, "no policy planned it")
}

// TestAPolicyThatChangedItsMind stops an approved run at the first write a
// policy now denies, whichever way the run sends.
func TestAPolicyThatChangedItsMind(t *testing.T) {
	for name, source := range map[string]string{"as recorded": addMembers(1500), "run again": "NEEDS_ANSWERS = True\n\n" + addMembers(1500)} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			require.Equal(t, runwait.StatusWaiting, w.run(first(), source).Status)
			w.deny = "the list is closed"
			res := w.run(approvedRun(), source)
			assert.Equal(t, script.RunStatusFailed, res.Status)
			assert.Contains(t, res.Error, "the list is closed")
			assert.Empty(t, w.made)
		})
	}
}

// TestAWriteThatCannotBeMarkedIsNotMade makes nothing the platform could not
// say it was making: a run taken up again would make it twice.
func TestAWriteThatCannotBeMarkedIsNotMade(t *testing.T) {
	withDatabase(t)
	const rest = `    platform.execute("INSERT INTO sent VALUES (2)", "acme-app")
`
	for name, source := range map[string]string{
		"as recorded":        addMembers(1500),
		"run again":          "NEEDS_ANSWERS = True\n\n" + addMembers(1500),
		"a statement, again": "NEEDS_ANSWERS = True\n\ndef main():\n" + rest + strings.TrimPrefix(addMembers(1500), "def main():\n"),
		"a file, once again": "NEEDS_ANSWERS = True\n\ndef main():\n    platform.export(\"a\", rows=[{\"n\": 1}], format=\"csv\")\n" + strings.TrimPrefix(addMembers(1500), "def main():\n"),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			require.Equal(t, runwait.StatusWaiting, w.run(first(), source).Status)
			w.statements = nil
			w.store.MarkErr = errors.New("the database is away")
			res := w.run(approvedRun(), source)
			assert.Equal(t, script.RunStatusFailed, res.Status)
			assert.Contains(t, res.Error, "the database is away")
			assert.Empty(t, w.made)
			assert.Empty(t, w.files)
			assert.Empty(t, w.statements)
		})
	}
}

// TestStatementsPastThePlan holds the statement a limited run makes beyond
// what was approved, and what follows it.
func TestStatementsPastThePlan(t *testing.T) {
	withDatabase(t)
	const source = `NEEDS_ANSWERS = True

def main():
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": list(range(1200))}})
    for i in range(run.params["pages"]):
        platform.execute("INSERT INTO sent VALUES (1)", "acme-app")
    platform.batch("acme-app", [{"sql": "INSERT INTO sent VALUES (3)"}])
`
	w := newWorld(t)
	require.Equal(t, runwait.StatusWaiting, w.run(pages(first(), 1), source).Status)
	res := w.run(pages(approvedRun(), 2), source)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Len(t, w.statements, 1, "the second is past what was approved")
	require.Len(t, w.queue.Filed, 2)
	assert.Equal(t, 0, w.queue.Filed[1].Plan.Calls)
	assert.Len(t, w.queue.Filed[1].Plan.Groups, 2)
}

// recorder keeps what a tool that writes a file of its own wrote.
type recorder struct {
	plainExporter
	wrote []script.RunOutput
}

func (r *recorder) RecordToolOutput(_ context.Context, out script.RunOutput) {
	r.wrote = append(r.wrote, out)
}

// TestWritesBeforeAnythingIsPlanned makes each as it is decided, and counts it
// against planning the run later.
func TestWritesBeforeAnythingIsPlanned(t *testing.T) {
	withDatabase(t)
	w := newWorld(t)
	res := w.run(first(), `def main():
    platform.execute("INSERT INTO sent VALUES (1)", "acme-app")
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "body": {"members": list(range(1200))}})
`)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Equal(t, []string{"appdb.execute INSERT INTO sent VALUES (1)"}, w.statements)
	assert.Equal(t, 1, w.pass.made)
}

// TestSecretsPastThePlan stops a limited run at a secret the approval did not
// count, and stores nothing it could not mark.
func TestSecretsPastThePlan(t *testing.T) {
	source := "NEEDS_ANSWERS = True\n\n" + addMembers(1500) + `    for i in range(run.params["pages"]):
        platform.secret_put("session-%d" % i, "s3cret-value")
`
	w := newWorld(t)
	w.tokens = &tokenCalls{}
	require.Equal(t, runwait.StatusWaiting, w.run(pages(first(), 1), source).Status)
	w.tokens.calls = nil
	res := w.run(pages(approvedRun(), 2), source)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "the run reached what was approved")
	assert.Contains(t, res.Error, "a planned run cannot change a stored secret")
	assert.NotContains(t, res.Error, "Set NEEDS_ANSWERS", "it is set")
	assert.Equal(t, []string{"platform.secret_put"}, w.tokens.calls)
	assert.Len(t, w.queue.Filed, 1)

	source = "NEEDS_ANSWERS = True\n\n" + `def main():
    platform.secret_put("session", "s3cret-value")
` + strings.TrimPrefix(addMembers(1500), "def main():\n")
	w = newWorld(t)
	w.tokens = &tokenCalls{}
	require.Equal(t, runwait.StatusWaiting, w.run(first(), source).Status)
	w.tokens.calls, w.store.MarkErr = nil, errors.New("the database is away")
	res = w.run(approvedRun(), source)
	assert.Contains(t, res.Error, "the database is away")
	assert.Empty(t, w.tokens.calls)
}

// TestWhatPassesThrough hands on what the run's own session and writer say.
func TestWhatPassesThrough(t *testing.T) {
	w := newWorld(t)
	w.readOnly = "vendor__lookup"
	readOnly, known := (&caller{p: &Pass{}, next: w}).DeclaresReadOnly(t.Context(), "vendor__lookup")
	assert.True(t, readOnly && known)
	r := &recorder{}
	(&exporter{next: r}).RecordToolOutput(t.Context(), script.RunOutput{Name: "a"})
	assert.Equal(t, []script.RunOutput{{Name: "a"}}, r.wrote)
}

// TestTheResultIsNotRecorded ends the plan all the same.
func TestTheResultIsNotRecorded(t *testing.T) {
	w := newWorld(t)
	require.Equal(t, runwait.StatusWaiting, w.run(first(), addMembers(1500)).Status)
	w.queue.Err = errors.New("the queue is away")
	res := w.run(approvedRun(), addMembers(1500))
	assert.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.True(t, w.store.Plans[w.queue.Filed[0].ID].Ended)
}
