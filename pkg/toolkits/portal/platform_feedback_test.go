package portal

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// fakePlatformFeedback records the post and caller it was handed and answers
// as told.
type fakePlatformFeedback struct {
	caller platformfeedback.Caller
	post   platformfeedback.Post
	res    platformfeedback.Result
	err    error
}

func (f *fakePlatformFeedback) Submit(_ context.Context, c platformfeedback.Caller, p platformfeedback.Post) (platformfeedback.Result, error) {
	f.caller, f.post = c, p
	return f.res, f.err
}

// TestReport is #2820 and #2891 through manage_feedback: action=report posts
// the fields as the caller, its session and persona; the service's refusal
// reaches the agent with its code; a deployment without the service, and a
// report carrying a body or a target, are refused.
func TestReport(t *testing.T) {
	tk := threadToolkit(t, &fakeThreadStore{}, nil)
	in := manageFeedbackInput{
		Action: fbActionReport, TryingTo: "list shared assets",
		BlockedBy: "no filter", Tool: "manage_asset", Suggestion: "add scope", Calls: []string{"mcp:call:a1"},
	}
	ctx := middleware.WithPlatformContext(
		mcpcontext.WithCaller(context.Background(), mcpcontext.Caller{UserID: "u-1"}),
		&middleware.PlatformContext{SessionID: "dps_1", PersonaName: "analyst"},
	)

	res, _, _ := tk.handleManageFeedback(ctx, nil, in)
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "not available on this deployment")

	pf := &fakePlatformFeedback{res: platformfeedback.Result{ID: "pfb_1", ReportCount: 1, Message: "Posted."}}
	tk.SetPlatformFeedback(pf)
	res, _, _ = tk.handleManageFeedback(ctx, nil, in)
	require.False(t, res.IsError, resultText(t, res))
	assert.Contains(t, resultText(t, res), `"id": "pfb_1"`)
	assert.Equal(t, platformfeedback.Caller{UserID: "u-1", Persona: "analyst", SessionID: "dps_1"}, pf.caller)
	assert.Equal(t, platformfeedback.Post{TryingTo: "list shared assets", BlockedBy: "no filter", Tool: "manage_asset", Suggestion: "add scope", Calls: []string{"mcp:call:a1"}}, pf.post)

	pf.err = &platformfeedback.RefusedError{Code: platformfeedback.CodeLimit, Msg: "this session has posted 5 times"}
	res, _, _ = tk.handleReport(ctx, in)
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "this session has posted 5 times")
	assert.Contains(t, resultText(t, res), platformfeedback.CodeLimit)

	pf.err = errors.New("database down")
	res, _, _ = tk.handleReport(ctx, in)
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "posting platform feedback")

	pf.err, pf.post = nil, platformfeedback.Post{}
	for field, mutate := range map[string]func(*manageFeedbackInput){
		"body":              func(i *manageFeedbackInput) { i.Body = "x" },
		"target_type":       func(i *manageFeedbackInput) { i.TargetType = threadTargetStandalone },
		"asset_id":          func(i *manageFeedbackInput) { i.AssetID = "a" },
		"collection_id":     func(i *manageFeedbackInput) { i.CollectionID = "c" },
		"prompt_id":         func(i *manageFeedbackInput) { i.PromptID = "p" },
		"knowledge_page_id": func(i *manageFeedbackInput) { i.KnowledgePageID = "k" },
	} {
		other := in
		mutate(&other)
		res, _, _ = tk.handleReport(ctx, other)
		assert.True(t, res.IsError, field)
		assert.Contains(t, resultText(t, res), "action=report takes no "+field, field)
		assert.Contains(t, resultText(t, res), codeReportField, field)
	}
	assert.Empty(t, pf.post, "a refused report reaches no service")

	// kind=improvement carries its fields to the service (#2885), and a
	// closed post's answer reaches the agent with its code.
	imp := manageFeedbackInput{
		Kind: platformfeedback.KindImprovement, Tool: "manage_asset",
		Observed: "twelve get calls", Proposal: "a bulk get", Benefit: "one call", BenefitKind: platformfeedback.BenefitFewerCalls,
	}
	res, _, _ = tk.handleReport(ctx, imp)
	require.False(t, res.IsError, resultText(t, res))
	assert.Equal(t, platformfeedback.Post{
		Kind: platformfeedback.KindImprovement, Tool: "manage_asset",
		Observed: "twelve get calls", Proposal: "a bulk get", Benefit: "one call", BenefitKind: platformfeedback.BenefitFewerCalls,
	}, pf.post)
	pf.err = &platformfeedback.RefusedError{Code: platformfeedback.CodeShipped, Msg: "marked shipped in v1.172.0"}
	res, _, _ = tk.handleReport(ctx, imp)
	assert.Contains(t, resultText(t, res), "marked shipped in v1.172.0")
}

// TestCreateRefusesReportFields: a create carrying a field only a report
// takes is refused naming action=report, before any thread is opened or any
// post is made (#2891).
func TestCreateRefusesReportFields(t *testing.T) {
	store := &fakeThreadStore{}
	tk := threadToolkit(t, store, nil)
	pf := &fakePlatformFeedback{}
	tk.SetPlatformFeedback(pf)
	ctx := mcpcontext.WithCaller(context.Background(), mcpcontext.Caller{UserID: "u-1"})
	for field, mutate := range map[string]func(*manageFeedbackInput){
		"trying_to":    func(i *manageFeedbackInput) { i.TryingTo = "x" },
		"blocked_by":   func(i *manageFeedbackInput) { i.BlockedBy = "x" },
		"suggestion":   func(i *manageFeedbackInput) { i.Suggestion = "x" },
		"calls":        func(i *manageFeedbackInput) { i.Calls = []string{"mcp:call:a"} },
		"observed":     func(i *manageFeedbackInput) { i.Observed = "x" },
		"proposal":     func(i *manageFeedbackInput) { i.Proposal = "x" },
		"benefit":      func(i *manageFeedbackInput) { i.Benefit = "x" },
		"benefit_kind": func(i *manageFeedbackInput) { i.BenefitKind = "possible" },
		"tool":         func(i *manageFeedbackInput) { i.Tool = "x" },
	} {
		in := manageFeedbackInput{Action: fbActionCreate, TargetType: threadTargetStandalone, Body: "Platform gap"}
		mutate(&in)
		res, _, _ := tk.handleManageFeedback(ctx, nil, in)
		assert.True(t, res.IsError, field)
		text := resultText(t, res)
		assert.Contains(t, text, "which takes no "+field, field)
		assert.Contains(t, text, "action=report", field)
	}
	assert.Empty(t, pf.post, "no post is made")
	assert.Equal(t, "", reportField(manageFeedbackInput{Body: "x", Kind: "comment"}))
	assert.Equal(t, "", threadField(manageFeedbackInput{Kind: "blocked", TryingTo: "x"}))
}

// TestThreadKindsRefusePlatformKinds: blocked and improvement are kinds of a
// report, never of a thread (#2885, #2891).
func TestThreadKindsRefusePlatformKinds(t *testing.T) {
	for _, kind := range []string{platformfeedback.KindBlocked, platformfeedback.KindImprovement} {
		_, errText := createPayload(manageFeedbackInput{TargetType: threadTargetStandalone, Kind: kind, Body: "x"})
		assert.Contains(t, errText, "is for action=report", kind)
	}
}
