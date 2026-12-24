package feedbackprompt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/notification/notifypeople"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// allow installs a gate letting only the named personas post, removed when
// the test ends.
func allow(t *testing.T, personas ...string) {
	t.Helper()
	SetGate(func(_ context.Context, p string) bool {
		return slices.Contains(personas, p)
	})
	t.Cleanup(func() { SetGate(nil) })
}

// harness drives the middleware: each call runs through it with a fresh
// platform context, as the tool-call middleware gives every call.
type harness struct {
	t       *testing.T
	mw      mcp.Middleware
	session string
	persona string
	now     time.Time
	n       int
	// last is the platform context of the newest call.
	last *middleware.PlatformContext
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, session: "dps_1", persona: "analyst", now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	h.mw = Middleware(Options{
		Session: func(context.Context) string { return h.session },
		Now:     func() time.Time { return h.now },
	})
	return h
}

// run calls tool with args through the middleware, answered by answer.
func (h *harness) run(ctx context.Context, tool, args string, answer mcp.MethodHandler) (mcp.Result, error) {
	h.t.Helper()
	h.n++
	h.now = h.now.Add(time.Second)
	h.last = &middleware.PlatformContext{SessionID: h.session, PersonaName: h.persona, EventID: fmt.Sprintf("ev%d", h.n)}
	ctx = middleware.WithPlatformContext(ctx, h.last)
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: tool, Arguments: json.RawMessage(args)}}
	return h.mw(answer)(ctx, methodToolsCall, req)
}

// text is the result's joined text, failing on an error.
func (h *harness) text(res mcp.Result, err error) string {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
	ctr, ok := res.(*mcp.CallToolResult)
	if !ok {
		h.t.Fatalf("result = %T", res)
	}
	var parts []string
	for _, c := range ctr.Content {
		if tc, isText := c.(*mcp.TextContent); isText {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func ok(text string) mcp.MethodHandler {
	return func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
	}
}

func refuse(code string) mcp.MethodHandler {
	return func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return middleware.BuildErrorResult(middleware.ClientInputError(code, "refused: "+code, "h")), nil
	}
}

// TestRefusals: a missing parameter or action carries the sentence the first
// time; any other refusal once the session was refused before, by any tool;
// the structured error is kept as the tool wrote it, and the audit label
// says which sentence was given.
func TestRefusals(t *testing.T) {
	allow(t, "analyst")
	h := newHarness(t)
	ctx := context.Background()

	first := h.text(h.run(ctx, "manage_asset", `{}`, refuse("not_found")))
	if strings.Contains(first, "action=report") || h.last.FeedbackPrompt != "" {
		t.Errorf("a session's first refusal carried the sentence: %q", first)
	}
	second := h.text(h.run(ctx, "manage_table", `{}`, refuse("no_filter")))
	if !strings.Contains(second, "report it the first time: manage_feedback") || h.last.FeedbackPrompt != LabelRefusal {
		t.Errorf("a later refusal by another tool = %q (%q)", second, h.last.FeedbackPrompt)
	}

	h.session = "dps_2"
	res, err := h.run(ctx, "manage_asset", `{"hue":"x"}`, refuse(codeInvalidArguments))
	missing := h.text(res, err)
	if !strings.Contains(missing, "does not exist here, report it") || h.last.FeedbackPrompt != LabelMissing {
		t.Errorf("an unknown parameter = %q (%q)", missing, h.last.FeedbackPrompt)
	}
	var pe *middleware.PlatformError
	ctr, _ := res.(*mcp.CallToolResult)
	if ctr == nil || !errors.As(ctr.GetError(), &pe) || strings.Contains(pe.Message, "action=report") {
		t.Errorf("the structured error was changed: %+v", pe)
	}

	h.session = "dps_3"
	h.text(h.run(ctx, "manage_asset", `{}`, func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "plain failure"}}}, nil
	}))
	if got := h.text(h.run(ctx, "manage_asset", `{}`, refuse("x"))); strings.Contains(got, "action=report") {
		t.Errorf("a refusal with no code counted as the session's first: %q", got)
	}
}

// TestNoPromptWithoutTheGate: a persona that may not post, a session-less
// call, a managed script's call and manage_feedback itself get no sentence.
func TestNoPromptWithoutTheGate(t *testing.T) {
	allow(t, "analyst")
	ctx := context.Background()
	for name, setup := range map[string]func(h *harness) context.Context{
		"persona":    func(h *harness) context.Context { h.persona = "viewer"; return ctx },
		"no session": func(h *harness) context.Context { h.session = ""; return ctx },
		"script":     func(*harness) context.Context { return mcpcontext.WithSource(ctx, mcpcontext.SourceScript) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			c := setup(h)
			for range 3 {
				if got := h.text(h.run(c, "manage_asset", `{}`, refuse(codeInvalidArguments))); strings.Contains(got, "action=report") {
					t.Errorf("got the sentence: %q", got)
				}
			}
		})
	}
	h := newHarness(t)
	h.text(h.run(ctx, "manage_asset", `{}`, refuse("x")))
	if got := h.text(h.run(ctx, "manage_feedback", `{}`, refuse("x"))); strings.Contains(got, "action=report") {
		t.Errorf("manage_feedback's own refusal got the sentence: %q", got)
	}
	SetGate(nil)
	if got := h.text(h.run(ctx, "manage_asset", `{}`, refuse(codeInvalidArguments))); strings.Contains(got, "action=report") {
		t.Errorf("no gate installed, yet a sentence: %q", got)
	}
	other := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "manage_asset"}}
	if res, _ := h.mw(refuse(codeInvalidArguments))(ctx, "tools/list", other); strings.Contains(h.text(res, nil), "action=report") {
		t.Error("a method other than tools/call was read")
	}
}

// TestUnknownTool: a call to a tool the server does not have is answered with
// the protocol error and the missing-capability sentence; any other error is
// returned as it is.
func TestUnknownTool(t *testing.T) {
	allow(t, "analyst")
	h := newHarness(t)
	ctx := context.Background()
	unknown := func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: `unknown tool "trino_explain"`}
	}
	// mark sets what the tool-call middleware sets for an unregistered tool.
	mark := func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(c context.Context, m string, r mcp.Request) (mcp.Result, error) {
			middleware.GetPlatformContext(c).ToolUnregistered = true
			return next(c, m, r)
		}
	}
	_, err := h.run(ctx, "trino_explain", `{}`, mark(unknown))
	var we *jsonrpc.Error
	if !errors.As(err, &we) || !strings.Contains(we.Message, `unknown tool "trino_explain". If the tool`) || h.last.FeedbackPrompt != LabelMissing {
		t.Errorf("err = %v (%q)", err, h.last.FeedbackPrompt)
	}
	_, err = h.run(ctx, "trino_explain", `{}`, unknown)
	if !errors.As(err, &we) || strings.Contains(we.Message, "action=report") {
		t.Errorf("an error on a registered tool gained the sentence: %v", err)
	}
	plain := errors.New("transport closed")
	if _, err := h.run(ctx, "trino_explain", `{}`, mark(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return nil, plain
	})); !errors.Is(err, plain) {
		t.Errorf("a non-protocol error = %v", err)
	}
}

// TestSimilarCalls: six calls to one tool that differ only in the item they
// act on earn one platform note naming the newest five, once per session.
func TestSimilarCalls(t *testing.T) {
	allow(t, "analyst")
	h := newHarness(t)
	ctx := context.Background()
	var got string
	for i := range DefaultThresholds.SimilarCalls {
		got = h.text(h.run(ctx, "manage_asset", fmt.Sprintf(`{"action":"get","asset_id":"a%d"}`, i), ok("{}")))
		if i < DefaultThresholds.SimilarCalls-1 && strings.Contains(got, "Platform note") {
			t.Fatalf("call %d already noted: %q", i, got)
		}
	}
	if !strings.Contains(got, "Platform note: you made 6 calls to manage_asset") || !strings.Contains(got, "kind=improvement") ||
		!strings.Contains(got, "mcp:call:ev6") || strings.Contains(got, "mcp:call:ev1,") || h.last.FeedbackPrompt != PatternPrefix+patternSimilarCalls {
		t.Errorf("note = %q (%q)", got, h.last.FeedbackPrompt)
	}
	if again := h.text(h.run(ctx, "manage_asset", `{"action":"get","asset_id":"a9"}`, ok("{}"))); strings.Contains(again, "Platform note") {
		t.Errorf("the note was given twice: %q", again)
	}
	h2 := newHarness(t)
	for i := range DefaultThresholds.SimilarCalls {
		got = h2.text(h2.run(ctx, "manage_asset", fmt.Sprintf(`{"action":"get%d"}`, i), ok("{}")))
	}
	if strings.Contains(got, "Platform note") {
		t.Errorf("calls doing different things were counted alike: %q", got)
	}
	h3 := newHarness(t)
	h3.persona = "viewer"
	for i := range DefaultThresholds.SimilarCalls {
		got = h3.text(h3.run(ctx, "manage_asset", fmt.Sprintf(`{"asset_id":"a%d"}`, i), ok("{}")))
	}
	if strings.Contains(got, "Platform note") {
		t.Errorf("a persona that may not post got a platform note: %q", got)
	}
}

// TestTruncatedResults: three results cut short, in structured content or in
// a typed tool's JSON text, earn a note.
func TestTruncatedResults(t *testing.T) {
	allow(t, "analyst")
	h := newHarness(t)
	ctx := context.Background()
	structured := func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.CallToolResult{StructuredContent: map[string]any{"truncated": true}}, nil
	}
	h.text(h.run(ctx, "trino_query", `{"sql":"a"}`, structured))
	h.text(h.run(ctx, "trino_query", `{"sql":"b"}`, ok(`{"rows":[],"truncated":true}`)))
	h.text(h.run(ctx, "trino_query", `{"sql":"c"}`, ok(`{"truncated": false}`)))
	got := h.text(h.run(ctx, "api_invoke_endpoint", `{"x":1}`, ok(`{"truncated": true}`)))
	if !strings.Contains(got, "3 results in this session were cut short") {
		t.Errorf("note = %q", got)
	}
	if truncated(&mcp.CallToolResult{}) {
		t.Error("an empty result read as truncated")
	}
}

// TestDraftCycles: six drafts and patches of one script earn a note; other
// scripts' are counted apart.
func TestDraftCycles(t *testing.T) {
	allow(t, "analyst")
	h := newHarness(t)
	ctx := context.Background()
	var got string
	cmds := []string{"run_draft", "patch", "validate", "update", "patch", "run_draft"}
	for i, c := range cmds {
		got = h.text(h.run(ctx, "manage_script", fmt.Sprintf(`{"command":%q,"name":"weekly","n":%d}`, c, i), ok("{}")))
		if i == 2 {
			h.text(h.run(ctx, "manage_script", `{"command":"patch","name":"other"}`, ok("{}")))
		}
	}
	if !strings.Contains(got, "drafted and patched the same script 6 times") {
		t.Errorf("note = %q", got)
	}
	if s, sub := fingerprint("manage_script", json.RawMessage(`{"command":"list"}`)); s == "" || sub != "" {
		t.Errorf("a list has subject %q", sub)
	}
	if s, sub := fingerprint("x", json.RawMessage(`not json`)); s == "" || sub != "" {
		t.Errorf("unparsable arguments = %q %q", s, sub)
	}
}

// TestAfterRefusal: a different tool's success just after a refusal is a
// workaround (a platform note); the same query tool's is a corrected query (a
// knowledge note, given even to a persona that may not post, and not counted
// as a platform prompt); a lookup between attempts is neither.
func TestAfterRefusal(t *testing.T) {
	allow(t, "analyst")
	ctx := context.Background()

	h := newHarness(t)
	h.text(h.run(ctx, "manage_asset", `{}`, refuse("no_bulk")))
	got := h.text(h.run(ctx, "run_script", `{}`, ok("{}")))
	if !strings.Contains(got, "manage_asset was refused and you then used run_script") || h.last.FeedbackPrompt != PatternPrefix+patternWorkaround {
		t.Errorf("workaround = %q", got)
	}

	h = newHarness(t)
	h.persona = "viewer"
	h.text(h.run(ctx, "trino_query", `{"sql":"bad"}`, refuse("query_failed")))
	got = h.text(h.run(ctx, "trino_query", `{"sql":"good"}`, ok("{}")))
	if !strings.Contains(got, "Knowledge note: this trino_query call worked") || strings.Contains(got, "platform feedback") ||
		h.last.FeedbackPrompt != LabelQueryCorrected {
		t.Errorf("corrected query for a persona that may not post = %q (%q)", got, h.last.FeedbackPrompt)
	}
	h.persona = "analyst"
	h.session = "dps_9"
	h.text(h.run(ctx, "trino_query", `{"sql":"bad"}`, refuse("query_failed")))
	if got = h.text(h.run(ctx, "trino_query", `{"sql":"good"}`, ok("{}"))); !strings.Contains(got, "that is platform feedback") {
		t.Errorf("corrected query for a persona that may post = %q", got)
	}

	h = newHarness(t)
	h.text(h.run(ctx, "manage_asset", `{}`, refuse("x")))
	if got = h.text(h.run(ctx, "search", `{}`, ok("{}"))); strings.Contains(got, "note:") {
		t.Errorf("a lookup after a refusal = %q", got)
	}
	h.text(h.run(ctx, "manage_table", `{}`, ok("{}")))
	h.text(h.run(ctx, "manage_table", `{"a":1}`, ok("{}")))
	if got = h.text(h.run(ctx, "run_script", `{}`, ok("{}"))); strings.Contains(got, "note:") {
		t.Errorf("a success long after the refusal = %q", got)
	}
}

// TestGate: a script save a gate refused carries the sentence once per
// session, only in a session, only for a persona that may post, never for a
// script's call.
func TestGate(t *testing.T) {
	allow(t, "analyst")
	if Gate(context.Background()) != "" {
		t.Error("a call with no platform context got the gate sentence")
	}
	pc := &middleware.PlatformContext{SessionID: "dps_gate", PersonaName: "analyst"}
	ctx := middleware.WithPlatformContext(context.Background(), pc)
	if got := Gate(ctx); !strings.HasPrefix(got, "If this gate makes you work around") || pc.FeedbackPrompt != LabelGate {
		t.Errorf("gate = %q (%q)", got, pc.FeedbackPrompt)
	}
	if Gate(ctx) != "" {
		t.Error("the gate sentence was given twice in a session")
	}
	viewer := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{SessionID: "dps_v", PersonaName: "viewer"})
	if Gate(viewer) != "" {
		t.Error("a persona that may not post got the gate sentence")
	}
	script := mcpcontext.WithSource(middleware.WithPlatformContext(context.Background(),
		&middleware.PlatformContext{SessionID: "dps_s", PersonaName: "analyst"}), mcpcontext.SourceScript)
	if Gate(script) != "" {
		t.Error("a script's save got the gate sentence")
	}
	Mark(context.Background(), LabelGate) // no platform context: nothing to record, no panic
}

// TestBoundedRecords: the in-memory store forgets the oldest session past
// its capacity, and a session keeps its newest calls.
func TestBoundedRecords(t *testing.T) {
	s := newSessions(2)
	for _, id := range []string{"a", "b", "c"} {
		s.with(id, func(*session) {})
	}
	if _, kept := s.by["a"]; kept || len(s.by) != 2 {
		t.Errorf("sessions = %v", s.order)
	}
	if given, _ := s.give(context.Background(), "c", "x"); !given {
		t.Error("a first prompt was not given")
	}
	if given, _ := s.give(context.Background(), "c", "x"); given {
		t.Error("a prompt was given twice")
	}
	for i := range historyLen + 5 {
		_, _ = s.record(context.Background(), "h", entry{call: call{ref: fmt.Sprint(i)}, history: true})
	}
	before, _ := s.record(context.Background(), "h", entry{counted: true})
	if len(before.calls) != historyLen-1 || before.calls[len(before.calls)-1].ref != fmt.Sprint(historyLen+4) {
		t.Errorf("the record before a call = %d calls", len(before.calls))
	}
	if after, _ := s.record(context.Background(), "h", entry{}); after.refusals != 1 || len(after.calls) != historyLen-1 {
		t.Errorf("a counted call without history: %d refusals, %d calls", after.refusals, len(after.calls))
	}
	st := &session{}
	for i := range historyLen + 5 {
		st.add(call{ref: fmt.Sprint(i)})
	}
	if len(st.calls) != historyLen || st.calls[0].ref != "5" {
		t.Errorf("history = %d from %s", len(st.calls), st.calls[0].ref)
	}
	if _, found := (&session{fired: map[string]bool{}}).detect(DefaultThresholds); found {
		t.Error("an empty session has a pattern")
	}
	if got := (finding{desc: "x"}).cited(); got != "" {
		t.Errorf("no references cited %q", got)
	}
	if name, args := nameAndArgs(nil); name != "" || args != nil {
		t.Error("a nil request has a name")
	}
	if name, _ := nameAndArgs(&mcp.ListToolsRequest{Params: &mcp.ListToolsParams{}}); name != "" {
		t.Error("a list request has a tool name")
	}
}

// TestWithSentenceOnAResultWithNoText: a refusal with no text block gets one.
func TestWithSentenceOnAResultWithNoText(t *testing.T) {
	ctr := withSentence(&mcp.CallToolResult{IsError: true}, missingSentence)
	if tc, _ := ctr.Content[0].(*mcp.TextContent); tc == nil || !strings.HasPrefix(tc.Text, "If the tool") {
		t.Errorf("content = %v", ctr.Content)
	}
}

// A message to someone who does not use this platform is refused naming what
// sends it (#3576): the refusal asks for no report however many came before,
// and using the connection it names is not called a workaround.
func TestARefusalThatNamesWhatSendsTheMailAsksForNoReport(t *testing.T) {
	allow(t, "analyst")
	h := newHarness(t)
	h.text(h.run(t.Context(), "trino_browse", `{}`, refuse(middleware.CodeNotFound)))
	for range 3 {
		got := h.text(h.run(t.Context(), "notify", `{"people":"buyer@elsewhere.org"}`, refuse(notifypeople.CodeNotAPlatformUser)))
		if strings.Contains(got, "manage_feedback") {
			t.Fatalf("the refusal asks for a report: %s", got)
		}
	}
	if got := h.text(h.run(t.Context(), "api_invoke_endpoint", `{"path":"/v1/send"}`, ok("sent"))); strings.Contains(got, "manage_feedback") {
		t.Fatalf("mailing through the connection was called a workaround: %s", got)
	}
}
