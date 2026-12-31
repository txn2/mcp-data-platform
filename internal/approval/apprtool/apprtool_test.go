package apprtool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprwaits"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// store is an approval.Store in memory.
type store struct{ rows map[string]*approval.Request }

func (s *store) Insert(_ context.Context, r *approval.Request) error {
	r.Status = approval.StatusPending
	c := *r
	s.rows[r.ID] = &c
	return nil
}

func (s *store) Get(_ context.Context, id string) (*approval.Request, error) {
	r, ok := s.rows[id]
	if !ok {
		return nil, approval.ErrNotFound
	}
	c := *r
	return &c, nil
}

func (s *store) List(_ context.Context, f approval.Filter) ([]approval.Request, error) {
	out := make([]approval.Request, 0, len(s.rows))
	for _, r := range s.rows {
		if f.Requester == "" || strings.EqualFold(f.Requester, r.RequesterEmail) {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (s *store) Count(ctx context.Context, f approval.Filter) (int, error) {
	list, err := s.List(ctx, f)
	return len(list), err
}

func (s *store) Decide(_ context.Context, id string, d approval.Decision) (*approval.Request, error) {
	r, ok := s.rows[id]
	if !ok {
		return nil, approval.ErrNotFound
	}
	if r.Status != approval.StatusPending {
		return nil, approval.ErrDecided
	}
	at := d.At
	r.Status, r.DecidedBy, r.SelfApproved, r.DecidedAt = d.Status, d.By, d.SelfApproved, &at
	r.CallsApproved, r.Until, r.DecidedRoles = d.CallsApproved, d.Until, d.Roles
	c := *r
	return &c, nil
}

func (*store) ReleaseApproved(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func (*store) LatestApproved(context.Context, string, string) (*approval.Request, error) {
	return nil, approval.ErrNotFound
}

func (*store) Unapproved(context.Context, string, int, string) ([]approval.Lines, error) {
	return nil, nil
}

type scripts struct{}

var errNoScript = errors.New("no such script")

const form = "def form_spec(req):\n    return {}\n\ndef form_submit(req, values):\n    return None\n"

func (scripts) GetByID(_ context.Context, id string) (*script.Script, error) {
	if id != "s1" {
		return nil, errNoScript
	}
	return &script.Script{ID: "s1", Name: "intake", OwnerEmail: "jane@example.com", Version: 1}, nil
}

func (scripts) GetByName(context.Context, string, string) (*script.Script, error) {
	return nil, errNoScript
}

func (scripts) GetVersion(_ context.Context, _ string, v int) (*script.Version, error) {
	if v != 1 {
		return nil, errNoScript
	}
	return &script.Version{Version: 1, Source: form}, nil
}

func as(email string, admin bool, source string) context.Context {
	return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserEmail: email, IsAdmin: admin, Roles: []string{"r"}, Source: source,
	})
}

func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	tc, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return tc.Text
}

// TestTool is #2494 through manage_approval: the owner submits, a
// non-administrator deciding is refused, an administrator approves, and a
// script run may read but not write.
func TestTool(t *testing.T) {
	tool := &Tool{
		Service: &approval.Service{Store: &store{rows: map[string]*approval.Request{}}, Scripts: scripts{}},
		Persona: func([]string) string { return "analyst" },
	}
	handle := func(ctx context.Context, in Input) *mcp.CallToolResult {
		t.Helper()
		res, _, err := tool.Handle(ctx, in)
		require.NoError(t, err)
		return res
	}
	res := handle(as("jane@example.com", false, ""), Input{Command: CmdSubmit, Script: "s1", Reason: "launch"})
	require.False(t, res.IsError, text(t, res))
	var submitted struct {
		Request approval.Request `json:"request"`
		Message string           `json:"message"`
	}
	require.NoError(t, json.Unmarshal([]byte(text(t, res)), &submitted))
	assert.Equal(t, "analyst", submitted.Request.RequesterPersona)
	assert.Contains(t, submitted.Message, "version 1 of intake")
	id := submitted.Request.ID

	res = handle(as("jane@example.com", false, ""), Input{Command: CmdDecide, ID: id, Decision: approval.DecisionApprove})
	require.True(t, res.IsError)
	assert.Contains(t, text(t, res), "administrators decide requests, including a request of your own")

	res = handle(as("jane@example.com", false, middleware.SourceScript), Input{Command: CmdSubmit, Script: "s1"})
	require.True(t, res.IsError)
	assert.Contains(t, text(t, res), "cannot be called from inside a script run")

	res = handle(as("admin@example.com", true, ""), Input{Command: CmdDecide, ID: id, Decision: approval.DecisionApprove})
	require.False(t, res.IsError, text(t, res))
	assert.Contains(t, text(t, res), `"status":"approved"`)

	res = handle(as("admin@example.com", true, ""), Input{Command: CmdDecide, ID: id, Decision: approval.DecisionApprove})
	assert.Equal(t, "the request was already decided", text(t, res))
	res = handle(as("admin@example.com", true, ""), Input{Command: CmdGet, ID: "none"})
	assert.Equal(t, "no such request", text(t, res))

	res = handle(as("jane@example.com", false, middleware.SourceScript), Input{Command: CmdList})
	require.False(t, res.IsError, "a run reads")
	assert.Contains(t, text(t, res), `"count":1,"total":1`)
	res = handle(as("jane@example.com", false, ""), Input{Command: CmdGet, ID: id})
	require.False(t, res.IsError)
	res = handle(as("jane@example.com", false, ""), Input{Command: "nope"})
	assert.Contains(t, text(t, res), "unknown command")
	res = handle(context.Background(), Input{Command: CmdList})
	assert.True(t, res.IsError, "no caller")
}

func TestRegister(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "t"}, nil)
	(&Tool{Service: &approval.Service{}}).Register(server)
	(*Tool)(nil).Register(server)
	(&Tool{}).Register(server)
	assert.NotNil(t, schema()["properties"])
}

func (*store) EnvironmentApproved(context.Context, string, string, string) (bool, error) {
	return false, nil
}

type holder struct {
	got []any
	err error
}

func (h *holder) HeldRequest(_ context.Context, held approval.HeldCall) (approval.CallRequest, error) {
	user, persona, tool, args, calls, reason := held.User, held.Persona, held.Tool, held.Arguments, held.Calls, held.Reason
	h.got = []any{user, persona, tool, args, calls, reason}
	if h.err != nil {
		return approval.CallRequest{}, h.err
	}
	return approval.CallRequest{Tool: tool, Connection: "billing-api", Operation: "addSubscribers", Arguments: args, Calls: calls, Reason: reason, Approvers: []string{"carol@example.com"}}, nil
}

// TestCallRequests is #2437 through manage_approval: submit with kind call
// asks the policies again and files what they hold; a named approver grants
// an allowance with calls and a deadline; a filed request is never changed.
func TestCallRequests(t *testing.T) {
	h := &holder{}
	tool := &Tool{
		Service: &approval.Service{Store: &store{rows: map[string]*approval.Request{}}, Scripts: scripts{}},
		Persona: func([]string) string { return "analyst" }, Calls: h,
	}
	handle := func(ctx context.Context, in Input) (*mcp.CallToolResult, string) {
		t.Helper()
		res, _, err := tool.Handle(ctx, in)
		require.NoError(t, err)
		return res, text(t, res)
	}
	args := map[string]any{"connection": "billing-api", "method": "PUT"}
	res, out := handle(as("jane@example.com", false, ""), Input{Command: CmdSubmit, Kind: approval.KindCall, Tool: "api_invoke_endpoint", Arguments: args, Calls: 2, Reason: "import"})
	require.False(t, res.IsError, out)
	assert.Equal(t, []any{"jane@example.com", "analyst", "api_invoke_endpoint", args, 2, "import"}, h.got)
	var filed approval.Request
	require.NoError(t, json.Unmarshal([]byte(out), &filed))
	assert.Equal(t, approval.SubjectCall, filed.SubjectKind)

	res, out = handle(as("jane@example.com", false, ""), Input{Command: CmdSubmit, Kind: approval.KindCall, ID: filed.ID, Tool: "api_invoke_endpoint"})
	assert.True(t, res.IsError)
	assert.Contains(t, out, "never changed")

	res, out = handle(as("carol@example.com", false, ""), Input{Command: CmdDecide, ID: filed.ID, Decision: approval.DecisionApprove, Until: "tomorrow"})
	assert.True(t, res.IsError)
	assert.Contains(t, out, "RFC 3339")
	until := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second)
	res, out = handle(as("carol@example.com", false, ""), Input{Command: CmdDecide, ID: filed.ID, Decision: approval.DecisionApprove, Calls: 1, Until: until.Format(time.RFC3339)})
	require.False(t, res.IsError, out)
	assert.Contains(t, out, `"calls_approved":1`)

	h.err = errors.New("no policy holds this call")
	res, out = handle(as("jane@example.com", false, ""), Input{Command: CmdSubmit, Kind: approval.KindCall, Tool: "api_invoke_endpoint"})
	assert.True(t, res.IsError)
	assert.Contains(t, out, "no policy holds this call")

	tool.Calls = nil
	res, out = handle(as("jane@example.com", false, ""), Input{Command: CmdSubmit, Kind: approval.KindCall, Tool: "api_invoke_endpoint"})
	assert.True(t, res.IsError)
	assert.Contains(t, out, "holds no calls")

	tool.Calls = h
	h.err = nil
	res, out = handle(as("", false, ""), Input{Command: CmdSubmit, Kind: approval.KindCall, Tool: "api_invoke_endpoint"})
	assert.True(t, res.IsError, "a request belongs to a person: %s", out)
}

// TestActorCarriesRoles: an administrator deciding a handler version through
// the tool records their roles, which the version then runs with.
func TestActorCarriesRoles(t *testing.T) {
	a := (&Tool{}).actorOf(as("admin@example.com", true, ""))
	assert.Equal(t, []string{"r"}, a.Roles)
}

// TestARunReadsWhatWasFiledForIt: the plan and the file a run waits for are
// filed for its script's owner, and a run of a version somebody else saved
// finds them by id, in the list and call by call. Who they wait on is said as
// to the author, whose roles the run has: the owner is no administrator.
func TestARunReadsWhatWasFiledForIt(t *testing.T) {
	const owner, author = "owner@example.com", "author@example.com"
	var told []approval.Actor
	svc := &approval.Service{
		Store: &store{rows: map[string]*approval.Request{}}, Scripts: scripts{}, Plans: planReader{},
		Tell: func(_ context.Context, reader approval.Actor, _ ...*approval.Request) { told = append(told, reader) },
	}
	_, err := svc.SubmitPlan(context.Background(), approval.SubmitPlan{
		ID: "apr_1", ScriptID: "s1", Script: "add-members", Version: 3, RunID: "sr_1", SHA256: "abc", Connection: "acme-mailing",
		Plan: approval.Plan{Mode: approval.PlanExact, Calls: 5, Items: 2500, Kept: true}, RequesterEmail: owner,
	})
	require.NoError(t, err)
	tool := &Tool{Service: svc}
	ask := func(as *middleware.PlatformContext, in Input) (string, bool) {
		t.Helper()
		res, _, err := tool.Handle(middleware.WithPlatformContext(context.Background(), as), in)
		require.NoError(t, err)
		return text(t, res), !res.IsError
	}
	run := &middleware.PlatformContext{UserEmail: owner, OnBehalfOfEmail: author, Source: middleware.SourceScript}
	for _, in := range []Input{{Command: CmdGet, ID: "apr_1"}, {Command: CmdGet, ID: "apr_1", Call: 2}, {Command: CmdList}} {
		said, ok := ask(run, in)
		require.True(t, ok, said)
		assert.Contains(t, said, `"run_id":"sr_1"`)
	}
	require.NotEmpty(t, told)
	for _, reader := range told {
		assert.Equal(t, author, reader.Email)
	}
	said, _ := ask(&middleware.PlatformContext{UserEmail: author, Source: middleware.SourceMCP}, Input{Command: CmdGet, ID: "apr_1"})
	assert.Equal(t, "no such request", said, "the author's own session is not the run")
}

// planReader reads the calls of the plan apr_1.
type planReader struct{ approval.WaitingRuns }

func (planReader) Call(_ context.Context, id string, n int) (*approval.PlanCall, error) {
	if n != 2 {
		return nil, approval.ErrNoPlanCall
	}
	return &approval.PlanCall{Number: n, Of: 5, Operation: "addMembers", Items: 500, Arguments: `{"id":"` + id + `"}`}, nil
}

// TestPlans reads a plan's recorded calls and withdraws it (#2438).
func TestPlans(t *testing.T) {
	st := &store{rows: map[string]*approval.Request{}}
	svc := &approval.Service{Store: st, Scripts: scripts{}, Plans: planReader{}}
	tool := &Tool{Service: svc}
	_, err := svc.SubmitPlan(context.Background(), approval.SubmitPlan{
		ID: "apr_1", ScriptID: "s1", Script: "add-members", Version: 3, RunID: "sr_1", SHA256: "abc", Connection: "acme-mailing",
		Plan: approval.Plan{Mode: approval.PlanExact, Calls: 5, Items: 2500, Kept: true}, Approvers: []string{"lead@example.com"}, RequesterEmail: "jane@example.com",
	})
	require.NoError(t, err)
	as := func(email string) context.Context {
		return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserEmail: email})
	}
	ask := func(email string, in Input) (map[string]any, string) {
		res, _, err := tool.Handle(as(email), in)
		require.NoError(t, err)
		answer, ok := res.Content[0].(*mcp.TextContent)
		require.True(t, ok)
		out := map[string]any{}
		_ = json.Unmarshal([]byte(answer.Text), &out)
		return out, answer.Text
	}
	got, _ := ask("lead@example.com", Input{Command: CmdGet, ID: "apr_1"})
	assert.Equal(t, "sr_1", got["run_id"])
	assert.NotContains(t, got, "call")
	got, _ = ask("lead@example.com", Input{Command: CmdGet, ID: "apr_1", Call: 2})
	assert.Equal(t, "plan", got["subject_kind"], "the request is answered beside the call")
	call, _ := got["call"].(map[string]any)
	assert.Equal(t, `{"id":"apr_1"}`, call["arguments"])
	_, text := ask("lead@example.com", Input{Command: CmdGet, ID: "apr_1", Call: 9})
	assert.Contains(t, text, "records no such call")
	_, text = ask("sam@example.com", Input{Command: CmdGet, ID: "apr_1", Call: 2})
	assert.Equal(t, "no such request", text, "a person no policy names reads nothing")

	_, text = ask("lead@example.com", Input{Command: CmdDecide, ID: "apr_1", Decision: approval.DecisionWithdraw})
	assert.Contains(t, text, "the person who asked withdraws a plan")
	got, _ = ask("jane@example.com", Input{Command: CmdDecide, ID: "apr_1", Decision: approval.DecisionWithdraw})
	assert.Equal(t, approval.StatusWithdrawn, got["status"])
}

// TestWaitsOn is #3710: a request that waits says who it waits on and where it
// opens, when it is filed and when it is read, and who had it only to somebody
// who may decide it. A decided one says neither.
func TestWaitsOn(t *testing.T) {
	st := &store{rows: map[string]*approval.Request{}}
	on := waitson.InQueue()
	svc := &approval.Service{
		Store: st, Scripts: scripts{},
		Tell: func(_ context.Context, _ approval.Actor, of ...*approval.Request) {
			for _, r := range of {
				if r.Status == approval.StatusPending {
					r.WaitsOn, r.URL = &on, "https://platform.example.com/portal/approvals/"+r.ID
				}
			}
		},
		Changes: func(context.Context, string) ([]holding.Change, error) {
			return []holding.Change{{What: holding.ChangeHanded, Holder: "ann@example.com", By: "bea@example.com", Note: "Jane is new."}}, nil
		},
	}
	tool := &Tool{Service: svc}
	ask := func(ctx context.Context, in Input) (said string, out map[string]any) {
		t.Helper()
		res, _, err := tool.Handle(ctx, in)
		require.NoError(t, err)
		require.False(t, res.IsError, text(t, res))
		require.NoError(t, json.Unmarshal([]byte(text(t, res)), &out))
		return text(t, res), out
	}
	jane, ann := as("jane@example.com", false, middleware.SourceMCP), as("ann@example.com", true, middleware.SourceMCP)
	_, out := ask(jane, Input{Command: CmdSubmit, Script: "s1"})
	id, _ := out["request"].(map[string]any)["id"].(string)
	page := "https://platform.example.com/portal/approvals/" + id
	assert.Contains(t, out["message"], "It waits on the administrators: any one of them decides it. The request opens at "+page)

	on = waitson.On{People: []string{"ann@example.com"}, Why: waitson.Handed, By: "bea@example.com"}
	said, out := ask(jane, Input{Command: CmdGet, ID: id})
	assert.Equal(t, map[string]any{"people": []any{"ann@example.com"}, "why": "handed", "by": "bea@example.com"}, out["waits_on"])
	assert.Equal(t, page, out["url"])
	assert.NotContains(t, said, "Jane is new.", "what was written about the request is for who may decide it")
	assert.NotContains(t, out, "holder_changes")
	_, out = ask(ann, Input{Command: CmdGet, ID: id})
	require.Len(t, out["holder_changes"], 1)
	_, out = ask(ann, Input{Command: CmdList})
	list, _ := out["requests"].([]any)
	require.Len(t, list, 1)
	first, _ := list[0].(map[string]any)
	assert.Equal(t, page, first["url"])

	st.rows[id].Status = approval.StatusApproved
	_, out = ask(ann, Input{Command: CmdGet, ID: id})
	assert.NotContains(t, out, "waits_on")
	assert.NotContains(t, out, "url")
}

// TestWaitsOn_AnAutomationNobodyIsTold: the approver a file request names has
// an automation that needs the version, so they do not decide it and it waits
// on the administrators. Whoever asked is told that, in get and in list, and
// neither whose automation nor which it is.
func TestWaitsOn_AnAutomationNobodyIsTold(t *testing.T) {
	const cam, lee = "cam@example.com", "lee@example.com"
	st := &store{rows: map[string]*approval.Request{"apr_1": {
		ID: "apr_1", SubjectKind: approval.SubjectFile, Purpose: approval.PurposeFileRead, Status: approval.StatusPending, Version: 7,
		RequesterEmail: cam, Approvers: []string{lee},
		FileSubject: approval.FileSubject{File: &approval.File{Name: "locations.csv", Version: 7, Kept: true, NeededBy: []approval.FileNeed{
			{Script: "sync-locations", Owner: cam, Runs: 1, Waiting: 1}, {Script: "lees-report", Owner: lee, Runs: 1, Waiting: 1},
		}}},
	}}}
	people := apprwaits.People{Approvers: func(context.Context) []string { return []string{"ann@example.com"} }}
	tool := &Tool{Service: &approval.Service{Store: st, Scripts: scripts{}, Tell: people.Teller("https://platform.example.com", func(context.Context) bool { return false })}}
	for _, in := range []Input{{Command: CmdGet, ID: "apr_1"}, {Command: CmdList}} {
		res, _, err := tool.Handle(as(cam, false, middleware.SourceMCP), in)
		require.NoError(t, err)
		said := text(t, res)
		require.False(t, res.IsError, said)
		assert.Contains(t, said, `"queue":"administrators"`)
		assert.NotContains(t, said, `"why":"named"`)
		assert.Contains(t, said, `"others":1`)
		assert.NotContains(t, said, "lees-report")
	}
	assert.Len(t, st.rows["apr_1"].File.NeededBy, 2, "the stored request is as it was")
}
