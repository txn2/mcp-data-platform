package search

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// failingFetcher owns every reference and fails reading it with the text a
// PostgreSQL store returns.
type failingFetcher struct{}

func (failingFetcher) Name() string           { return "failing" }
func (failingFetcher) Scope() knowledge.Scope { return knowledge.ScopeShared }
func (failingFetcher) Search(context.Context, knowledge.Query) ([]knowledge.Hit, error) {
	return nil, nil
}

func (failingFetcher) Fetch(context.Context, string, knowledge.Caller) (*knowledge.Document, bool, error) {
	return nil, true, errors.New(`getting script x: pq: invalid input syntax for type uuid: "x" (22P02) SELECT id FROM scripts`)
}

// TestFetch_ProviderErrorTextNeverReachesTheResult is #2383's second
// criterion: when a provider fails, the caller gets a fixed message and none
// of the store's error text.
func TestFetch_ProviderErrorTextNeverReachesTheResult(t *testing.T) {
	tk := New("default", knowledge.NewRouter(nil, nil, failingFetcher{}))
	res, _, err := tk.handleFetch(ctxFor(userAID, userAEmail), &mcp.CallToolRequest{}, fetchInput{Reference: "mcp:script:x"})
	if err != nil {
		t.Fatalf("transport error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("a provider failure should be a tool error, got %+v", res.Content)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("unexpected content %T", res.Content[0])
	}
	text := tc.Text
	if !strings.Contains(text, fetchFailedMessage) {
		t.Errorf("result text = %q, want the fixed message", text)
	}
	for _, leaked := range []string{"pq:", "uuid", "22P02", "SELECT", "scripts"} {
		if strings.Contains(text, leaked) {
			t.Errorf("result text %q carries store error text %q", text, leaked)
		}
	}
}

// sheetFetcher refuses every reference with a sentence naming the sheet the
// fetch asked for, which it reads from the request.
type sheetFetcher struct{ failingFetcher }

func (sheetFetcher) Fetch(context.Context, string, knowledge.Caller) (*knowledge.Document, bool, error) {
	return nil, true, &knowledge.RefusedError{Msg: `this workbook has no sheet "Q5"; its sheets are "Q1", "Q2"`}
}

// A sheet the workbook does not have is answered with the reader's own
// sentence, and a row without a sheet is refused before any read (#2952).
func TestFetch_SheetArgumentsAreAnsweredInTheCallersTerms(t *testing.T) {
	tk := New("default", knowledge.NewRouter(nil, nil, sheetFetcher{}))
	ctx := ctxFor(userAID, userAEmail)

	res, _, err := tk.handleFetch(ctx, &mcp.CallToolRequest{}, fetchInput{Reference: "mcp:resource:x", Sheet: "Q5"})
	if err != nil || !res.IsError {
		t.Fatalf("want a tool error, got %+v %v", res, err)
	}
	if text := resultText(res); !strings.Contains(text, `its sheets are \"Q1\", \"Q2\"`) {
		t.Errorf("result text = %q", text)
	}

	for _, in := range []fetchInput{{Reference: "mcp:resource:x", Row: 4}, {Reference: "mcp:resource:x", Sheet: "Q1", Row: -1}} {
		res, _, _ = tk.handleFetch(ctx, &mcp.CallToolRequest{}, in)
		if text := resultText(res); !res.IsError || !strings.Contains(text, "give sheet with it") {
			t.Errorf("%+v: result = %q", in, text)
		}
	}
}

// resultText is a tool result's first text block, empty when it has none.
func resultText(res *mcp.CallToolResult) string {
	if res == nil || len(res.Content) == 0 {
		return ""
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}
