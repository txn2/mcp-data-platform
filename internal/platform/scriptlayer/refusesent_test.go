package scriptlayer

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// TestRefuseSent_TheRunFirst holds that a call a run may never make is refused
// for that, and not for an argument the caller could drop.
func TestRefuseSent_TheRunFirst(t *testing.T) {
	h, _ := handlerHandle(t, "default")
	sent := func(raw string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: []byte(raw)}}
	}
	disable := sent(`{"command":"handler_disable","name":"a","handler":"h"}`)
	ctx := adminCtx()

	res := h.refuseSent(ctx, disable, manageScriptInput{Command: "handler_disable"})
	require.NotNil(t, res)
	assert.Contains(t, resultText(res), "handler_disable does not take name")

	middleware.GetPlatformContext(ctx).Source = middleware.SourceScript
	res = h.refuseSent(ctx, disable, manageScriptInput{Command: "handler_disable"})
	require.NotNil(t, res)
	assert.Contains(t, resultText(res), "cannot be called from inside a script run")

	assert.Nil(t, h.refuseSent(ctx, sent(`{"command":"get","name":"a"}`), manageScriptInput{Command: "get"}))
	assert.Nil(t, h.refuseSent(ctx, sent(`{"command":"nothing","name":"a"}`), manageScriptInput{Command: "nothing"}), "an unknown command is the dispatch's to refuse")
}
