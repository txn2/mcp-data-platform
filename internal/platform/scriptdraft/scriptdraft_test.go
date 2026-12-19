package scriptdraft

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/filescan/filescantest"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/toolwrite/livewrite"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
	pkgsession "github.com/txn2/mcp-data-platform/pkg/session"
)

// A draft run introduces no authority: it is the caller's own session, and the
// only thing this package decides is whose identity goes on it. These tests are
// about that decision and about the two refusals that come before it.

// jane is the person every admitted draft here runs as.
var jane = Identity{
	UserID: "u1", Email: "jane@example.com",
	Roles: []string{"dp_analyst"}, AuthType: middleware.AuthTypeOIDC,
}

// server assembles an MCP server with one tool, so a draft has something real
// to connect to and the session handshake is exercised rather than stubbed.
func server(t *testing.T) *mcp.Server {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "noop", Description: "does nothing"},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{}, nil, nil
		})
	return s
}

// TestRun_ExecutesTheSourceAndReportsIt is the ordinary case: real interpreter,
// real result, no persistence.
func TestRun_ExecutesTheSourceAndReportsIt(t *testing.T) {
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source: "print(\"hello \" + run.params[\"who\"])\n",
		Name:   "greeter", Params: map[string]any{"who": "world"},
		Identity: jane,
	})

	require.NoError(t, err)
	require.NotNil(t, outcome)
	assert.False(t, outcome.Failed())
	require.NotNil(t, outcome.Result)
	assert.Contains(t, outcome.Result.Log, "hello world")
}

// TestRun_MintsARunIDThatIsAlsoTheSessionID is what makes a run one thing in
// audit rather than one row per platform call.
func TestRun_MintsARunIDThatIsAlsoTheSessionID(t *testing.T) {
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source: "x = 1\n", Name: "trivial", Identity: jane,
	})

	require.NoError(t, err)
	assert.NotEmpty(t, outcome.RunID)
	assert.True(t, strings.HasPrefix(outcome.RunID, pkgsession.ScriptSessionPrefix),
		"the run id is the session id the audit rows carry")
}

// TestRun_CarriesAFailureRatherThanReturningIt keeps the log, which is the
// whole reason to have run a draft at all.
func TestRun_CarriesAFailureRatherThanReturningIt(t *testing.T) {
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source: "print(\"before\")\nfail(\"deliberate\")\n", Name: "boom", Identity: jane,
	})

	require.NoError(t, err, "a script failure is not the platform's failure")
	require.NotNil(t, outcome)
	assert.True(t, outcome.Failed())
	assert.Contains(t, outcome.Err.Error(), "deliberate")
	require.NotNil(t, outcome.Result)
	assert.Contains(t, outcome.Result.Log, "before")
}

// TestRun_PinsTheFireTimeSoADraftNeverReadsAClock is the determinism contract:
// what an author verifies in the loop is what a scheduled run will do.
func TestRun_PinsTheFireTimeSoADraftNeverReadsAClock(t *testing.T) {
	runner := New(server(t), nil, livewrite.Classifier(nil, nil))
	pinned := time.Date(2026, 8, 18, 7, 0, 0, 0, time.UTC)
	runner.now = func() time.Time { return pinned }

	outcome, err := runner.Run(context.Background(), Request{
		Source: "print(run.fire_time)\n", Name: "clock", Identity: jane,
	})

	require.NoError(t, err)
	require.NotNil(t, outcome.Result)
	assert.Contains(t, outcome.Result.Log, "2026-08-18")
}

// TestRun_RefusesARequestWithNobodyToRunAs is the structural half of the
// no-new-authority property: a draft has no identity of its own to fall back
// to, so a request carrying none cannot execute.
func TestRun_RefusesARequestWithNobodyToRunAs(t *testing.T) {
	_, err := New(server(t), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source: "x = 1\n", Name: "anonymous",
	})

	require.ErrorIs(t, err, ErrNoIdentity)
}

// TestRun_RefusesWhenThereIsNoServerToRunAgainst is the honest shape for a
// deployment that cannot execute anything.
func TestRun_RefusesWhenThereIsNoServerToRunAgainst(t *testing.T) {
	_, err := New(nil, nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{
		Source: "x = 1\n", Name: "nowhere", Identity: jane,
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unavailable")
}

// TestRun_OnANilRunnerRefuses covers the composition root handing a nil through
// rather than panicking per request.
func TestRun_OnANilRunnerRefuses(t *testing.T) {
	var runner *Runner
	_, err := runner.Run(context.Background(), Request{Source: "x = 1\n", Identity: jane})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unavailable")
}

func TestOutcome_FailedOnNothing(t *testing.T) {
	var none *Outcome
	assert.False(t, none.Failed())
}

// TestRun_BoundsConcurrentDrafts is the one lever that bounds the memory a
// pathological draft can reach: an interpreter's heap cannot be capped, so the
// number running at once is what is capped instead.
func TestRun_BoundsConcurrentDrafts(t *testing.T) {
	runner := New(server(t), nil, livewrite.Classifier(nil, nil))
	// Fill every slot, so the next request has nowhere to run.
	for range maxConcurrentDrafts {
		runner.slots <- struct{}{}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The wait is real time, so the request gives up on the CALLER's context
	// rather than holding the test for it. That is the same path a browser tab
	// closing takes.
	cancel()
	_, err := runner.Run(ctx, Request{Source: "x = 1\n", Name: "queued", Identity: jane})

	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}

// TestRun_ReleasesItsSlot keeps a failed run from leaking the slot it took,
// which would shrink the bound by one on every failure until nothing could run.
func TestRun_ReleasesItsSlot(t *testing.T) {
	runner := New(server(t), nil, livewrite.Classifier(nil, nil))

	for range maxConcurrentDrafts + 2 {
		outcome, err := runner.Run(context.Background(), Request{
			Source: "fail(\"deliberate\")\n", Name: "boom", Identity: jane,
		})
		require.NoError(t, err)
		assert.True(t, outcome.Failed())
	}
	assert.Empty(t, runner.slots, "every slot must be back")
}

func TestErrBusy_IsASentinelASurfaceCanMatch(t *testing.T) {
	assert.ErrorIs(t, ErrBusy, ErrBusy)
	assert.Contains(t, ErrBusy.Error(), "try again")
}

// recordingExports is a composition root's writer factory, recording the
// drafts it was asked to serve.
type recordingExports struct {
	targets []Target
	written []scriptrun.ExportRequest
}

func (r *recordingExports) exports(t Target) scriptrun.Exporter {
	r.targets = append(r.targets, t)
	return r
}

func (r *recordingExports) Export(_ context.Context, req scriptrun.ExportRequest) (*scriptrun.ExportResult, error) {
	r.written = append(r.written, req)
	return &scriptrun.ExportResult{ResourceRef: "mcp:resource:r1", ResourceID: "r1", Bytes: 1}, nil
}

func (*recordingExports) PublishData(context.Context, scriptrun.PublishRequest) (*scriptrun.ExportResult, error) {
	return &scriptrun.ExportResult{}, nil
}

// TestRun_ExportsThroughTheWriterOnlyWhenAllowed is #1822: a draft allowed to
// write persists its exports through the writer the composition root gave the
// runner, under the caller's identity and the draft's own run id, and a draft
// that was not allowed, or that carries no script record, previews.
func TestRun_ExportsThroughTheWriterOnlyWhenAllowed(t *testing.T) {
	source := `out = platform.export(name="o", rows=[{"a": 1}], format="jsonl", destination="resources", key="s/o.jsonl")
print("preview", out["preview"])
`
	sc := &script.Script{ID: "s1", Name: "staging"}
	for _, tt := range []struct {
		name        string
		allow       bool
		script      *script.Script
		wantWritten bool
	}{
		{"allowed", true, sc, true},
		{"not allowed", false, sc, false},
		{"no script record", true, nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writer := &recordingExports{}
			outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).WithExports(writer.exports).Run(context.Background(), Request{
				Source: source, Name: "staging", Script: tt.script, Identity: jane, AllowWrites: tt.allow,
			})
			require.NoError(t, err)
			require.False(t, outcome.Failed(), "%v", outcome.Err)
			assert.Equal(t, tt.allow, outcome.AllowWrites)
			if !tt.wantWritten {
				assert.Empty(t, writer.targets)
				assert.Contains(t, outcome.Result.Log, "preview True")
				return
			}
			require.Len(t, writer.targets, 1)
			assert.Equal(t, sc, writer.targets[0].Script)
			assert.Equal(t, outcome.RunID, writer.targets[0].RunID)
			assert.Equal(t, jane, writer.targets[0].Identity)
			require.Len(t, writer.written, 1)
			assert.Contains(t, outcome.Result.Log, "preview False")
		})
	}
}

func TestWithExports_OnANilRunner(t *testing.T) {
	var runner *Runner
	assert.Nil(t, runner.WithExports(nil))
	assert.Nil(t, runner.WithMemoryBudget(1))
	assert.Nil(t, runner.WithStatementCeiling(time.Minute))
}

// TestRun_HoldsADraftToTheStatementCeiling holds #2073 on the draft path: a
// draft's statement is refused above the deployment's ceiling, by name.
func TestRun_HoldsADraftToTheStatementCeiling(t *testing.T) {
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).WithStatementCeiling(30*time.Second).Run(context.Background(), Request{
		Source: "platform.call(\"trino_query\", {\"sql\": \"SELECT 1\", \"timeout_seconds\": 45})\n",
		Name:   "slow", Identity: jane,
	})
	require.NoError(t, err)
	require.True(t, outcome.Failed())
	assert.Contains(t, outcome.Err.Error(), "the most a statement may run on this deployment is 30 (scripts.sql.max_timeout_seconds)")
}

// TestRun_HoldsADraftToTheMemoryBudget holds #1861 on the draft path: a draft
// runs on a serving replica and meets the budget a platform run does, and
// reports the peak it reached.
func TestRun_HoldsADraftToTheMemoryBudget(t *testing.T) {
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).WithMemoryBudget(64<<10).Run(context.Background(), Request{
		Source: "held = [\"x\" * 1024 + str(i) for i in range(200)]\nplatform.call(\"echo\", {})\n",
		Name:   "big", Identity: jane,
	})
	require.NoError(t, err)
	require.True(t, outcome.Failed())
	assert.Contains(t, outcome.Err.Error(), "64 KiB memory budget")
	assert.Positive(t, outcome.Result.PeakMemory)
}

// recordings is an in-memory scriptrec.Store.
type recordings struct{ saved []scriptrec.Stored }

func (r *recordings) Save(_ context.Context, rec scriptrec.Stored) error {
	r.saved = append(r.saved, rec)
	return nil
}

func (*recordings) Get(context.Context, string) (*scriptrec.Stored, error) {
	return nil, scriptrec.ErrNotFound
}

func (*recordings) Recent(context.Context, string, int) ([]scriptrec.Stored, error) {
	return nil, nil
}
func (*recordings) Keep(context.Context, string, string, []string) error { return nil }
func (*recordings) Purge(context.Context, time.Duration) (int64, error)  { return 0, nil }

// A draft is recorded under its run id, for the script's tests to replay
// (#1939); a draft of a script not yet saved names no script.
func TestRun_RecordsTheDraft(t *testing.T) {
	st := &recordings{}
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).WithRecordings(st).Run(context.Background(), Request{
		Source: "print(1)\n", Name: "greeter", Identity: jane,
	})
	require.NoError(t, err)
	assert.True(t, outcome.Recorded)
	require.Len(t, st.saved, 1)
	assert.Equal(t, outcome.RunID, st.saved[0].RunID)
	assert.Equal(t, scriptrec.KindDraft, st.saved[0].Kind)
	assert.Equal(t, jane.Email, st.saved[0].RecordedBy)
	assert.Empty(t, st.saved[0].ScriptID)

	_, err = New(server(t), nil, livewrite.Classifier(nil, nil)).WithRecordings(st).Run(context.Background(), Request{
		Source: "print(1)\n", Name: "greeter", Identity: jane, Script: &script.Script{ID: "s1"},
	})
	require.NoError(t, err)
	assert.Equal(t, "s1", st.saved[1].ScriptID)

	outcome, err = New(server(t), nil, livewrite.Classifier(nil, nil)).Run(context.Background(), Request{Source: "print(1)\n", Name: "g", Identity: jane})
	require.NoError(t, err)
	assert.False(t, outcome.Recorded, "a deployment keeping no recordings records nothing")
	var none *Runner
	assert.Nil(t, none.WithRecordings(st))
}

// A draft's tokens are bound to the script it runs as, under the drafting
// person's roles (#2175), so a draft of a handler mints and verifies as its
// tests will replay.
func TestRun_TokensAreBoundToTheScriptUnderTheDrafter(t *testing.T) {
	var personas []string
	issuer := &scripttoken.Issuer{
		Keys: func(_ context.Context, _, persona string, _ bool) (string, error) {
			personas = append(personas, persona)
			return "k", nil
		},
		Authority: func(roles []string) (string, bool) { return strings.Join(roles, "+"), false },
	}
	src := `def main():
    """Mints and verifies."""
    tok = platform.mint_token({"n": 1}, 60, secret = "s")
    print(platform.verify_token(tok, secret = "s")["ok"])
`
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).WithTokens(issuer).Run(context.Background(), Request{
		Source: src, Name: "tok", Script: &script.Script{ID: "s1", Name: "tok"}, Identity: jane,
	})
	require.NoError(t, err)
	require.NoError(t, outcome.Err)
	assert.Contains(t, outcome.Result.Log, "True")
	assert.Equal(t, []string{strings.Join(jane.Roles, "+"), strings.Join(jane.Roles, "+")}, personas)

	var none *Runner
	assert.Nil(t, none.WithTokens(issuer))
}

// A draft's platform.scan asks the deployment's file scanner (#3032).
func TestRun_WithScanner(t *testing.T) {
	scanner := filescan.New(nil, filescan.Config{Address: filescantest.Start(t, filescantest.Detecting)})
	src := `def main():
    """Scans a file."""
    print(platform.scan("` + filescantest.Marker + `")["verdict"])
`
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).WithScanner(scanner).Run(context.Background(), Request{
		Source: src, Name: "scan", Script: &script.Script{ID: "s1", Name: "scan"}, Identity: jane,
	})
	require.NoError(t, err)
	require.NoError(t, outcome.Err)
	assert.Contains(t, outcome.Result.Log, filescan.VerdictInfected)

	var none *Runner
	assert.Nil(t, none.WithScanner(scanner))
}

// A token a draft mints and hands on to another call is kept out of the
// recording everywhere (#2558): in the call's arguments and in its answer,
// as in the mint's answer and the verify's argument (#2361).
func TestRun_ARecordingHoldsNoTokenTheDraftHandedOn(t *testing.T) {
	var sent string
	s := server(t)
	mcp.AddTool(s, &mcp.Tool{Name: "echo", Description: "says the text back", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(_ context.Context, _ *mcp.CallToolRequest, in struct {
			Text string `json:"text"`
		},
		) (*mcp.CallToolResult, any, error) {
			sent = in.Text
			return nil, map[string]any{"said": in.Text}, nil
		})
	issuer := &scripttoken.Issuer{
		Keys:      func(context.Context, string, string, bool) (string, error) { return "k", nil },
		Authority: func(roles []string) (string, bool) { return strings.Join(roles, "+"), false },
	}
	src := `def main():
    """Mails a link carrying a token, then checks the token."""
    tok = platform.mint_token({"n": 1}, 60, secret = "s")
    platform.call("echo", {"text": "Open https://x/signin/" + tok + " soon"})
    print(platform.verify_token(tok, secret = "s")["ok"])
`
	st := &recordings{}
	outcome, err := New(s, nil, livewrite.Classifier(nil, nil)).WithTokens(issuer).WithRecordings(st).Run(context.Background(), Request{
		Source: src, Name: "tok", Script: &script.Script{ID: "s1", Name: "tok"}, Identity: jane,
	})
	require.NoError(t, err)
	require.False(t, outcome.Failed(), "%v", outcome.Err)
	require.Len(t, st.saved, 1)
	token := strings.TrimSuffix(strings.TrimPrefix(sent, "Open https://x/signin/"), " soon")
	require.NotEmpty(t, token)
	require.NotEqual(t, sent, token)

	rec, err := scriptrec.Decode(st.saved[0].Data)
	require.NoError(t, err)
	raw, err := json.Marshal(rec)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), token, "the recording holds the token the draft handed on")
	var echoed *scriptrec.Call
	for i := range rec.Calls {
		if rec.Calls[i].Tool == "echo" {
			echoed = &rec.Calls[i]
		}
	}
	require.NotNil(t, echoed)
	assert.Equal(t, "Open https://x/signin/"+scripttoken.RecordedToken+" soon", echoed.Args["text"])
	assert.Contains(t, fmt.Sprint(echoed.Out), scripttoken.RecordedToken)
}

// TestRun_CallsAHandlerInPlaceOfMain is a form's preview (#2494): the draft
// calls the function named, with the arguments given, hands back what it
// returned, and runs no main().
func TestRun_CallsAHandlerInPlaceOfMain(t *testing.T) {
	var got starlark.Value
	st := &recordings{}
	outcome, err := New(server(t), nil, livewrite.Classifier(nil, nil)).WithRecordings(st).Run(context.Background(), Request{
		Source: "def main():\n    fail(\"main ran\")\n\ndef form_spec(req):\n    return {\"seen\": req}\n",
		Name:   "preview", Identity: jane,
		Handler: &scriptdialect.Handler{Name: "form_spec", Args: starlark.Tuple{starlark.String("r")}, Returned: func(v starlark.Value) error {
			got = v
			return nil
		}},
	})
	require.NoError(t, err)
	require.False(t, outcome.Failed(), "%v", outcome.Err)
	assert.False(t, outcome.Recorded, "a handler's draft keeps no recording: its arguments can carry a submission")
	d, ok := got.(*starlark.Dict)
	require.True(t, ok)
	seen, _, _ := d.Get(starlark.String("seen"))
	assert.Equal(t, starlark.String("r"), seen)
}

// envStub answers a draft's application environment.
type envStub struct{ err error }

func (e envStub) ForScript(_ context.Context, id, _ string) (*appenv.Script, error) {
	return &appenv.Script{OK: id == "part", Environment: "dev", Variables: map[string]string{"API_BASE": "https://part.example.com", "KEY": "{{secret:crm-key}}"}}, e.err
}

func (envStub) ForApplication(context.Context, string, string) (*appenv.Script, error) {
	return &appenv.Script{OK: true, Environment: "dev", Variables: map[string]string{"API_BASE": "https://named.example.com"}}, nil
}

// A draft reads its application's first environment and says which it ran in;
// its recording gives a test the same (#3068).
func TestRun_ADraftReadsItsApplicationsEnvironment(t *testing.T) {
	st := &recordings{}
	runner := New(server(t), nil, livewrite.Classifier(nil, nil)).WithEnvironments(envStub{}).WithRecordings(st)
	src := `print(platform.environment(), platform.env("API_BASE"), platform.env("KEY", default="none"))` + "\n"
	for _, tc := range []struct {
		req      Request
		log, env string
	}{
		{Request{Script: &script.Script{ID: "part"}}, "dev https://part.example.com {{secret:crm-key}}\n", "dev"},
		{Request{Script: &script.Script{Name: "new"}, Application: "app_1"}, "dev https://named.example.com none\n", "dev"},
		{Request{Script: &script.Script{ID: "loose"}}, "None None none\n", ""},
	} {
		tc.req.Source, tc.req.Name, tc.req.Identity = src, "x", jane
		outcome, err := runner.Run(context.Background(), tc.req)
		require.NoError(t, err)
		require.NoError(t, outcome.Err)
		assert.Equal(t, tc.log, outcome.Result.Log)
		assert.Equal(t, tc.env, outcome.Environment)
		report := Report(tc.req.Script, outcome)
		if tc.env == "" {
			assert.NotContains(t, report, "environment")
		} else {
			assert.Equal(t, tc.env, report["environment"])
		}
		rec, err := scriptrec.Decode(st.saved[len(st.saved)-1].Data)
		require.NoError(t, err)
		assert.Equal(t, tc.env, rec.Environment)
	}

	_, err := runner.WithEnvironments(envStub{err: errors.New("down")}).Run(context.Background(), Request{
		Source: src, Name: "x", Identity: jane, Script: &script.Script{ID: "part"},
	})
	require.ErrorContains(t, err, "first environment", "a draft never runs with variables it could not read")
}

// A draft's recording holds of a call what the policy keeps of it, and a call
// the policy keeps whole as it was sent (#3183).
func TestRun_RecordsACallWithoutItsArguments(t *testing.T) {
	src := "def main():\n    platform.call(\"echo\", {\"text\": \"the letter\"})\n"
	recorded := func(keeps callargs.Policy) map[string]any {
		t.Helper()
		st, s := &recordings{}, server(t)
		mcp.AddTool(s, &mcp.Tool{Name: "echo", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(_ context.Context, _ *mcp.CallToolRequest, in struct {
				Text string `json:"text"`
			},
			) (*mcp.CallToolResult, any, error) {
				return nil, map[string]any{"length": len(in.Text)}, nil
			})
		outcome, err := New(s, nil, livewrite.Classifier(nil, nil)).WithRecordings(st).WithCallArguments(keeps).
			Run(t.Context(), Request{Source: src, Name: "letters", Identity: jane})
		require.NoError(t, err)
		require.False(t, outcome.Failed(), "%v", outcome.Err)
		require.Len(t, st.saved, 1)
		rec, err := scriptrec.Decode(st.saved[0].Data)
		require.NoError(t, err)
		require.Len(t, rec.Calls, 1)
		return rec.Calls[0].Args
	}
	drops := func(context.Context, string, map[string]any) *callargs.Call {
		kept := map[string]any{"text": callargs.Marker}
		return &callargs.Call{Connection: "letters", Args: kept, Row: kept}
	}
	assert.Equal(t, callargs.Marker, recorded(drops)["text"])
	assert.Equal(t, "the letter", recorded(func(context.Context, string, map[string]any) *callargs.Call { return nil })["text"])
	var none *Runner
	assert.Nil(t, none.WithCallArguments(drops))
}
