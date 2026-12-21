package scriptgate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/planstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptplan/plantest"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	stores = "mcp:resource:r1"
	sheet  = "mcp:asset:a1"
	owner  = "sam@example.com"
	dana   = "dana@example.com"
)

// world is what a run meets: one resource and one asset, the approvals queue,
// what runs are held to, and the tools.
type world struct {
	t *testing.T
	m *Manager
	// head is the newest version of each file, and hidden those the run may
	// not read.
	head   map[string]int
	hidden map[string]bool
	// decided are the decisions, by "ref@version", and filed the requests.
	decided map[string]*approval.Request
	filed   []approval.SubmitFile
	asked   []string
	fileErr error
	askErr  error
	// holds are the rows of script_run_files, and gone versions not kept.
	holds   map[string][]Held
	gone    map[string]bool
	heldErr error
	putErr  error
	rowErr  error

	plans   *plantest.Store
	queue   *plantest.Queue
	pass    *Pass
	limit   int
	items   int
	calls   []string
	exports []string
	caller  *middleware.PlatformContext
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, head: map[string]int{stores: 7, sheet: 2}, hidden: map[string]bool{}, decided: map[string]*approval.Request{},
		holds: map[string][]Held{}, gone: map[string]bool{}, limit: 1000,
		plans: plantest.NewStore(), queue: plantest.NewQueue(),
		caller: &middleware.PlatformContext{UserID: "script:sync", UserEmail: owner, PersonaName: "analyst"},
	}
	plans := scriptplan.New(planstore.On(w.plans, w.queue, plantest.Lock{}), nil)
	plans.PlansWhile(func() bool { return true })
	w.m = New(Config{
		Plans: plans, Approvals: w, Files: finder{w}, Store: w, Classifier: &toolwrite.Classifier{},
		Caller: func(context.Context) *middleware.PlatformContext { return w.caller },
	})
	require.NotNil(t, w.m)
	return w
}

// finder finds files as the run (storedfile.Finder).
type finder struct{ w *world }

func (f finder) Find(ctx context.Context, ref string, want storedfile.Want) (*storedfile.File, error) {
	if middleware.GetPlatformContext(ctx) != f.w.caller {
		return nil, errors.New("found as somebody else")
	}
	head, ok := f.w.head[ref]
	if !ok || f.w.hidden[ref] {
		return nil, fmt.Errorf("finding %q: %w", ref, storedfile.ErrNotFound)
	}
	kind, id, _ := approval.FileOf(ref)
	version := head
	if held, ok := producedby.RunOf(ctx).Held(kind, id); ok {
		version = held.Version
	}
	if want.Version > 0 {
		version = want.Version
	}
	return &storedfile.File{Reference: ref, Name: "locations.csv", Version: version}, nil
}

// SubmitFile implements Approvals.
func (w *world) SubmitFile(ctx context.Context, in approval.SubmitFile) (*approval.Request, error) {
	require.NoError(w.t, ctx.Err(), "a run that is stopping still files what it needs")
	if w.fileErr != nil {
		return nil, w.fileErr
	}
	w.filed = append(w.filed, in)
	return &approval.Request{ID: "req_1"}, nil
}

// FileDecision implements Approvals.
func (w *world) FileDecision(_ context.Context, in approval.SubmitFile) (*approval.Request, error) {
	at := fmt.Sprintf("%s:%s@%d", in.File.Kind, in.File.ID, in.File.Version)
	w.asked = append(w.asked, fmt.Sprintf("%s for %s by %v", at, in.Owner, in.Approvers))
	return w.decided["mcp:"+at], w.askErr
}

func (w *world) approve(ref string, version int) {
	w.decided[fmt.Sprintf("%s@%d", ref, version)] = &approval.Request{Status: approval.StatusApproved, DecidedBy: dana}
}

// Held implements Store.
func (w *world) Held(_ context.Context, runID string) ([]Held, error) {
	return w.holds[runID], w.heldErr
}

// Hold implements Store.
func (w *world) Hold(_ context.Context, runID, kind, id string, version int) error {
	w.holds[runID] = append(w.holds[runID], Held{Kind: kind, ID: id, At: producedby.HeldVersion{Version: version, Key: "k"}})
	return w.putErr
}

// Version implements Store.
func (w *world) Version(_ context.Context, kind, id string, version int) (Row, bool, error) {
	return Row{
		At: producedby.HeldVersion{Version: version, SizeBytes: 48, Key: fmt.Sprintf("%s/%d", id, version)}, SHA256: "41d0", SavedBy: owner,
	}, !w.gone[fmt.Sprintf("mcp:%s:%s@%d", kind, id, version)], w.rowErr
}

// CallTool implements scriptrun.Caller: the run's session.
func (w *world) CallTool(ctx context.Context, name string, args map[string]any) (map[string]any, error) {
	if name == scriptsession.ApprovalRequire {
		return w.m.Require(w.pass.In(context.Background()), args)
	}
	w.calls = append(w.calls, name)
	if name != "api_invoke_endpoint" {
		return map[string]any{"columns": []any{}, "rows": []any{}}, nil
	}
	raw, err := json.Marshal(args)
	require.NoError(w.t, err)
	r := w.pass.plan.Write(ctx, &callrun.Write{
		Call:   &callhandler.Call{Tool: name, Connection: "acme-mailing", Operation: "send", Method: "POST", Path: "/send", Arguments: args, Persona: "analyst"},
		Raw:    raw,
		ID:     "c",
		Items:  w.items,
		Plans:  w.items > 0,
		Kept:   true,
		Known:  true,
		Decide: func(context.Context, bool) callrun.Verdict { return w.decide() },
		Forget: func(context.Context) {},
	})
	if r.Answer != nil {
		return map[string]any{"planned": true}, nil
	}
	return map[string]any{"status": 200}, nil
}

func (w *world) decide() callrun.Verdict {
	if w.items <= w.limit {
		return callrun.Verdict{Outcome: callrun.VerdictRuns}
	}
	return callrun.Verdict{Outcome: callrun.VerdictHeld, Approvers: []string{dana}, Asks: []approval.HandlerAsk{{ID: "limit", Script: "limit"}}}
}

// DeclaresReadOnly implements scriptrun.ReadOnlyDeclarer.
func (*world) DeclaresReadOnly(_ context.Context, name string) (readOnly, known bool) {
	return name == "vendor__read", strings.HasPrefix(name, "vendor__")
}

// Export implements scriptrun.Exporter.
func (w *world) Export(_ context.Context, req scriptrun.ExportRequest) (*scriptrun.ExportResult, error) {
	w.exports = append(w.exports, req.Name)
	return &scriptrun.ExportResult{AssetID: "x"}, nil
}

// PublishData implements scriptrun.Exporter.
func (w *world) PublishData(_ context.Context, req scriptrun.PublishRequest) (*scriptrun.ExportResult, error) {
	w.exports = append(w.exports, req.Name)
	return &scriptrun.ExportResult{AssetID: "x"}, nil
}

// secretStore answers the run's secret members (scripttoken.Caller).
type secretStore struct{}

func (secretStore) CallTool(context.Context, string, map[string]any) (map[string]any, error) {
	return map[string]any{"exists": true}, nil
}

func firstRun() *script.Run {
	return &script.Run{ID: "sr_1", ScriptID: "s1", Trigger: script.TriggerSchedule, Attempt: 1}
}

// continued is the run an approval started in place of sr_1, held to what it
// was.
func (w *world) continued(id, after string) *script.Run {
	w.holds[id] = append([]Held(nil), w.holds[after]...)
	return &script.Run{ID: id, ScriptID: "s1", Trigger: runwait.TriggerApproval, ContinuesRunID: after, Attempt: 1}
}

func (w *world) run(r *script.Run, source string) script.RunResult {
	w.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var err error
	w.pass, err = w.m.Begin(ctx, r, &script.Script{ID: "s1", Name: "sync-locations", OwnerEmail: owner}, &script.Version{ID: "v1", Source: source})
	require.NoError(w.t, err)
	opts := scriptrun.RunLimits(scriptrun.PlatformLimits{})
	opts.Source, opts.Name, opts.RunID, opts.FireTime, opts.Data = source, "sync-locations", r.ID, time.Unix(1_700_000_000, 0), r.Data
	opts.Caller, opts.Exporter, opts.Tokens = w, w, secretStore{}
	opts.Destinations = []script.Destination{script.PortalDestination()}
	opts.Live = scriptlive.New(opts.MaxLogBytes, opts.MaxResultBytes)
	res, runErr := w.pass.Run(ctx, opts)
	out := script.RunResult{Status: script.RunStatusSucceeded}
	if res != nil {
		out.Log, out.Result = res.Log, res.Return
	}
	if runErr != nil {
		out.Status, out.Error, out.Cause = script.RunStatusFailed, runErr.Error(), runstate.CauseScript
	}
	cancel()
	w.pass.Finish(ctx, &out)
	return out
}

const ask = `def main():
    v = platform.require_approved("mcp:resource:r1", approvers=["dana@example.com"])
    print("reading", v)
    platform.call("trino_execute", {"connection": "acme", "sql": "INSERT"})
`

// TestApproved is a run whose version somebody approved: it goes on, held to
// that version.
func TestApproved(t *testing.T) {
	w := newWorld(t)
	w.approve(stores, 7)
	res := w.run(firstRun(), ask)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Contains(t, res.Log, "reading 7")
	assert.Equal(t, []string{"trino_execute"}, w.calls)
	assert.Empty(t, w.filed)
	assert.False(t, w.pass.Unrecorded())
	assert.Equal(t, []runwait.File{{Reference: stores, Name: "locations.csv", Version: 7, Approved: true}}, res.Metrics.Files)
	assert.Equal(t, []string{"resource:r1@7 for sam@example.com by [dana@example.com]"}, w.asked)
	held, ok := producedby.RunOf(w.pass.In(context.Background())).Held("resource", "r1")
	require.True(t, ok)
	assert.Equal(t, "r1/7", held.Key)
}

// TestNotApproved ends the run waiting, with the request filed once it is over
// and nothing the script would have gone on to do.
func TestNotApproved(t *testing.T) {
	w := newWorld(t)
	res := w.run(firstRun(), ask)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Equal(t, "req_1", res.RequestID)
	assert.Empty(t, res.Error)
	assert.Empty(t, res.Cause)
	assert.Empty(t, w.calls)
	assert.True(t, w.pass.Unrecorded())
	require.Len(t, w.filed, 1)
	in := w.filed[0]
	assert.Equal(t, owner, in.Owner)
	assert.Equal(t, []string{dana}, in.Approvers)
	assert.Equal(t, 7, in.File.Version)
	assert.Equal(t, "41d0", in.File.SHA256)
	assert.Equal(t, int64(48), in.File.SizeBytes)
	require.Len(t, w.holds["sr_1"], 1, "the version is kept while the run waits")
	assert.Equal(t, 7, w.holds["sr_1"][0].At.Version)
}

// TestTheApprovedVersionIsRead: the run an approval starts asks about the
// version its request was for, whatever was uploaded since, and a run that
// starts afterwards asks about the newest, which nobody approved.
func TestTheApprovedVersionIsRead(t *testing.T) {
	w := newWorld(t)
	w.run(firstRun(), ask)
	w.head[stores] = 9
	w.approve(stores, 7)
	w.plans.Subject = approval.SubjectFile

	res := w.run(w.continued("sr_2", "sr_1"), ask)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Contains(t, res.Log, "reading 7")

	res = w.run(&script.Run{ID: "sr_3", Attempt: 1}, ask)
	assert.Equal(t, runwait.StatusWaiting, res.Status, "version 9 is covered by no approval of version 7")
	assert.Equal(t, 9, w.filed[len(w.filed)-1].File.Version)
}

// TestARetriedAttemptKeepsItsVersion: a run taken over from a lost worker
// goes on with the version it was reading.
func TestARetriedAttemptKeepsItsVersion(t *testing.T) {
	w := newWorld(t)
	w.approve(stores, 7)
	w.run(firstRun(), ask)
	w.head[stores] = 8
	again := firstRun()
	again.Attempt = 2
	res := w.run(again, ask)
	assert.Contains(t, res.Log, "reading 7", res.Error)
}

// TestDeclined fails the run in the approver's words, and asks nobody again.
func TestDeclined(t *testing.T) {
	w := newWorld(t)
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	w.decided[stores+"@7"] = &approval.Request{Status: approval.StatusDenied, DecidedBy: dana, DecidedAt: &at, DecisionComment: "wrong region"}
	res := w.run(firstRun(), ask)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "version 7 of locations.csv was declined by dana@example.com on December 18: wrong region. A newer version of the file can be approved")
	assert.Empty(t, w.filed)
	assert.Equal(t, []runwait.File{{Reference: stores, Name: "locations.csv", Version: 7}}, res.Metrics.Files)
}

// TestAsksFirst refuses a question that comes after a write: the approval
// would run the script again, and write it twice (#2439).
func TestAsksFirst(t *testing.T) {
	then := "\n    platform.require_approved(\"mcp:resource:r1\")\n"
	tests := []struct{ name, body, wrote string }{
		{"a tool that writes", `platform.call("trino_execute", {"connection": "acme", "sql": "INSERT"})`, "trino_execute"},
		{"a call on an api", `platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "method": "POST", "body": {"a": 1}})`, "api_invoke_endpoint"},
		{"a file", `platform.export("daily", [{"a": 1}])`, "the file daily"},
		{"a dashboard's data", `platform.publish_data("daily", {"a": 1})`, "the data of daily"},
		{"a secret", `platform.secret_put("token", "x")`, "a stored secret"},
		{"an application database", `platform.maintain("db", "ANALYZE")`, "appdb.maintain"},
		{"a tool nothing is known of", `platform.call("vendor__send", {})`, "vendor__send"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			w.approve(stores, 7)
			res := w.run(firstRun(), "def main():\n    "+tt.body+then)
			assert.Equal(t, script.RunStatusFailed, res.Status)
			assert.Contains(t, res.Error, "the script had already written something ("+tt.wrote)
			assert.Contains(t, res.Error, "ask before the first write")
			assert.Empty(t, w.asked, "refused whether or not the version is approved")
			assert.Empty(t, w.filed)
		})
	}
	t.Run("reads are no writes", func(t *testing.T) {
		w := newWorld(t)
		w.approve(stores, 7)
		res := w.run(firstRun(), `def main():
    platform.call("trino_query", {"connection": "acme", "sql": "SELECT 1"})
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "method": "GET", "path": "/x"})
    platform.call("vendor__read", {})
    platform.secret_exists("token")
    platform.query("SELECT 1", connection="db")`+then)
		assert.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	})
}

// TestPlannedToo is a script that needs an approved version and whose writes a
// policy plans: it waits once for each, and the second approval sends what the
// run that read the approved version recorded.
func TestPlannedToo(t *testing.T) {
	w := newWorld(t)
	w.items = 2500
	source := `def main():
    v = platform.require_approved("mcp:resource:r1")
    platform.call("api_invoke_endpoint", {"connection": "acme-mailing", "method": "POST", "body": {"version": v}})
`
	res := w.run(firstRun(), source)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	require.Len(t, w.filed, 1)
	assert.Empty(t, w.queue.Filed)
	assert.Empty(t, w.calls)

	w.approve(stores, 7)
	w.head[stores] = 8
	w.plans.Subject = approval.SubjectFile
	res = w.run(w.continued("sr_2", "sr_1"), source)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	require.Len(t, w.queue.Filed, 1, "the run the version's approval started is planned as any other")
	assert.Equal(t, w.queue.Filed[0].ID, res.RequestID)
	require.NotNil(t, res.Metrics.Plan)
	require.Len(t, w.filed, 1, "the version is asked about once")

	w.plans.Subject = approval.SubjectPlan
	w.items = 0
	res = w.run(w.continued("sr_3", "sr_2"), source)
	require.Equal(t, script.RunStatusSucceeded, res.Status, res.Error)
	assert.Equal(t, 1, w.queue.Results[w.queue.Filed[0].ID].Sent)
}

// TestDataEvent asks about the version the run was started for, of the people
// its handler names, unless the script names others.
func TestDataEvent(t *testing.T) {
	w := newWorld(t)
	w.head[stores] = 9
	r := firstRun()
	r.Data = map[string]any{"reference": stores, "version": float64(8), "approvers": []any{"operations"}}
	res := w.run(r, `def main():
    platform.require_approved(run.data["reference"])
`)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Equal(t, 8, w.filed[0].File.Version)
	assert.Equal(t, []string{"operations"}, w.filed[0].Approvers)

	res = w.run(&script.Run{ID: "sr_5", Data: r.Data}, ask)
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Equal(t, []string{dana}, w.filed[1].Approvers)

	res = w.run(&script.Run{ID: "sr_6", Data: r.Data}, "def main():\n    platform.require_approved(\"mcp:asset:a1\")\n")
	require.Equal(t, runwait.StatusWaiting, res.Status, res.Error)
	assert.Equal(t, 2, w.filed[2].File.Version, "another file is asked about as it is")
	assert.Empty(t, w.filed[2].Approvers)
}

// TestRefusals are the questions that have no answer.
func TestRefusals(t *testing.T) {
	many := make([]string, approval.MaxApprovers+1)
	for i := range many {
		many[i] = fmt.Sprintf("%q", fmt.Sprintf("p%d@example.com", i))
	}
	tests := []struct {
		name, call, want string
		with             func(w *world)
	}{
		{"a table", `"mcp:table:hive.sales.orders"`, "for a table, ask for the file it was made from", nil},
		{"a file the run may not read", `"mcp:resource:r1"`, "there is no stored file you can read", func(w *world) { w.hidden[stores] = true }},
		{"too many approvers", `"mcp:resource:r1", approvers=[` + strings.Join(many, ",") + `]`, "the call names 21 approvers; name at most 20", nil},
		{"an approver that is no name", `"mcp:resource:r1", approvers=[1]`, "each a string; got int", nil},
		{"a version that is not kept", `"mcp:resource:r1"`, "no longer kept", func(w *world) { w.gone[stores+"@7"] = true }},
		{"nobody to ask as", `"mcp:resource:r1"`, "cannot tell who the script runs as", func(w *world) { w.caller = nil }},
		{"holds that fail", `"mcp:resource:r1"`, "disk", func(w *world) { w.putErr = errors.New("disk") }},
		{"a row that cannot be read", `"mcp:resource:r1"`, "row", func(w *world) { w.rowErr = errors.New("row") }},
		{"a queue that does not answer", `"mcp:resource:r1"`, "queue", func(w *world) { w.askErr = errors.New("queue") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			if tt.with != nil {
				tt.with(w)
			}
			res := w.run(firstRun(), "def main():\n    platform.require_approved("+tt.call+")\n")
			assert.Equal(t, script.RunStatusFailed, res.Status)
			assert.Contains(t, res.Error, tt.want)
			assert.Empty(t, w.filed)
			assert.False(t, w.pass.Unrecorded())
		})
	}
}

// TestCannotFile fails the run with the platform's cause when its request
// cannot be filed.
func TestCannotFile(t *testing.T) {
	w := newWorld(t)
	w.fileErr = errors.New("queue down")
	res := w.run(firstRun(), ask)
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Equal(t, runstate.CausePlatform, res.Cause)
	assert.Contains(t, res.Error, "needs version 7 of locations.csv approved, and the request could not be filed: queue down")
}

// TestCanceled: a run canceled while it asked waits for nothing.
func TestCanceled(t *testing.T) {
	w := newWorld(t)
	w.run(firstRun(), ask)
	w.filed = nil
	res := script.RunResult{Status: script.RunStatusCanceled}
	w.pass.Finish(context.Background(), &res)
	assert.Equal(t, script.RunStatusCanceled, res.Status)
	assert.Empty(t, w.filed)
}

// TestOutsideARun is the question asked by a draft, and by what is no saved
// run: nothing is filed for either.
func TestOutsideARun(t *testing.T) {
	w := newWorld(t)
	args := map[string]any{scriptsession.KeyFile: stores, scriptsession.KeyApprovers: []any{dana}}
	run := producedby.InRun(context.Background(), &producedby.Run{})

	_, err := w.m.Require(run, args)
	require.ErrorContains(t, err, "nothing here waits for it")

	out, err := w.m.Require(scriptsession.WithNoWrites(run), args)
	require.NoError(t, err)
	assert.Equal(t, 7, out[scriptsession.KeyVersion])
	assert.Equal(t, "version 7 of locations.csv is not approved: a saved run would stop here and wait for dana@example.com or an administrator", out[scriptsession.KeyNote])

	serving := scriptsession.WithEndpoint(scriptsession.WithNoWrites(run), scriptsession.EndpointCaller{})
	_, err = w.m.Require(serving, args)
	require.ErrorContains(t, err, "nothing here waits for it", "a page drawn for a picture is a request like any other")

	watch := firstRun()
	watch.Trigger = runstate.TriggerWatch
	res := w.run(watch, ask)
	assert.Contains(t, res.Error, "nothing here waits for it", "a run made for one tool call does not outlive it")
	delete(w.holds, "sr_1")

	w.pass = nil
	w.approve(stores, 7)
	out, err = w.m.Require(serving, args)
	require.NoError(t, err)
	assert.Equal(t, dana, out["approved_by"])
	_, held := producedby.RunOf(run).Held("resource", "r1")
	assert.True(t, held)
	assert.Empty(t, w.filed)
	assert.Empty(t, w.holds)
}

// TestBegin are the runs that cannot start.
func TestBegin(t *testing.T) {
	w := newWorld(t)
	w.heldErr = &GoneError{Kind: "resource", Version: 7}
	_, err := w.m.Begin(context.Background(), w.continued("sr_2", "sr_1"), &script.Script{}, &script.Version{})
	var gone *GoneError
	require.ErrorAs(t, err, &gone)
	assert.Equal(t, "version 7 of the resource this run was to read is gone: the resource was deleted while the run waited", err.Error())
}

// TestNothingToGateWith is a deployment with no approvals queue: a run is as
// it was.
func TestNothingToGateWith(t *testing.T) {
	m := New(Config{})
	require.Nil(t, m)
	m.Start(context.Background())
	m.PlansWhile(func() bool { return true })
	m.Stop()
	p, err := m.Begin(context.Background(), firstRun(), nil, nil)
	require.NoError(t, err)
	ctx := context.Background()
	assert.Equal(t, ctx, p.In(ctx))
	assert.False(t, p.Unrecorded())
	res := script.RunResult{Status: script.RunStatusSucceeded}
	p.Finish(ctx, &res)
	assert.Equal(t, script.RunStatusSucceeded, res.Status)
	opts := scriptrun.RunLimits(scriptrun.PlatformLimits{})
	opts.Source, opts.Name = "def main():\n    print(1)\n", "x"
	out, err := p.Run(ctx, opts)
	require.NoError(t, err)
	assert.Equal(t, "1\n", out.Log)
}

// TestLifecycle passes the sweep's start and stop to the plans.
func TestLifecycle(t *testing.T) {
	w := newWorld(t)
	w.m.Start(context.Background())
	w.m.PlansWhile(func() bool { return false })
	w.m.Stop()
}

// TestTheFileIsNamedInOneCall: a script that reaches the host call past the
// platform's member is told the member, since its writes were not followed.
func TestTheFileIsNamedInOneCall(t *testing.T) {
	w := newWorld(t)
	res := w.run(firstRun(), "def main():\n    platform.call(\"approval.\" + \"require\", {\"file\": \"mcp:resource:r1\"})\n")
	assert.Equal(t, script.RunStatusFailed, res.Status)
	assert.Contains(t, res.Error, "platform.require_approved")
}

var _ scripttoken.Caller = secretStore{}
