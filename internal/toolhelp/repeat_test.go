package toolhelp

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestRepeatMiddlewarePassesThrough: the layer the chain installs is the
// feedback prompts' (internal/feedbackprompt), and with no gate installed a
// result passes as the tool wrote it.
func TestRepeatMiddlewarePassesThrough(t *testing.T) {
	want := &mcp.CallToolResult{IsError: true}
	mw := RepeatMiddleware(func(context.Context) string { return "s1" }, nil)
	got, err := mw(func(context.Context, string, mcp.Request) (mcp.Result, error) { return want, nil })(
		context.Background(), "tools/call", &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "manage_asset"}})
	if err != nil || got != want {
		t.Errorf("got %v, %v", got, err)
	}
}
