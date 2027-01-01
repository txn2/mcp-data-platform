package audit

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNothingOfAChatIsKept: a record says which chat and what was done in it, and
// nothing that was written or searched for, whatever argument it was put in.
func TestNothingOfAChatIsKept(t *testing.T) {
	const said, api, chat = "we lose the client", "api_invoke_endpoint", "cht_1"
	for name, call := range map[string]struct {
		tool string
		args map[string]any
	}{
		"a message":            {chatTool, map[string]any{"command": "send", "chat": chat, "text": said, "go_on": true}},
		"to a person":          {chatTool, map[string]any{"command": "send", "person": said, "text": said, "message": chat}},
		"a search":             {chatTool, map[string]any{"command": "search", "chat": chat, "query": said}},
		"no argument there is": {chatTool, map[string]any{"command": "send", "chat": chat, "body": map[string]any{"said": said}}},
		"in capitals":          {chatTool, map[string]any{"command": "send", "chat": chat, "Text": said}},
		"why it is called":     {chatTool, map[string]any{"command": "send", "chat": chat, "purpose": "Tell them that " + said}},
		"the route":            {api, map[string]any{"method": "POST", "path": "/api/v1/portal/chats/cht_1/messages", "body": map[string]any{"text": said}}},
		"the route, as text":   {api, map[string]any{"method": "PATCH", "path": "/api/v1/portal/%63hats/cht_1/messages/m1", "body": said}},
		"the route's search":   {api, map[string]any{"method": "GET", "path": "/api/v1/portal/chats/search?chat=cht_1&q=" + said, "path_params": map[string]any{"id": chat}}},
		"a query beside it":    {api, map[string]any{"method": "GET", "path": "/api/v1/portal/chats/search", "query_params": map[string]any{"q": said}, "path_params": map[string]any{"id": chat}}},
		"by operation":         {api, map[string]any{"operation_id": "POST /api/v1/portal/chats/{id}/messages", "path_params": map[string]any{"id": chat}, "body": map[string]any{"text": said}}},
	} {
		sent, err := json.Marshal(call.args)
		require.NoError(t, err)
		kept, err := json.Marshal(SanitizeCall(call.tool, call.args))
		require.NoError(t, err)
		assert.NotContains(t, string(kept), said, name)
		assert.Contains(t, string(kept), chat, name)
		after, err := json.Marshal(call.args)
		require.NoError(t, err)
		assert.JSONEq(t, string(sent), string(after), "%s: the call itself is not changed", name)
	}
}

// TestWhyAChatToolWasCalledIsNotKept: a purpose and a refusal of manage_chat are left
// out, and those of every other tool stay.
func TestWhyAChatToolWasCalledIsNotKept(t *testing.T) {
	assert.Equal(t, notKept, SaidOf(chatTool, "Tell Dana that we lose the client"))
	assert.Empty(t, SaidOf(chatTool, ""))
	assert.Equal(t, "Monthly numbers", SaidOf("trino_query", "Monthly numbers"))
}
