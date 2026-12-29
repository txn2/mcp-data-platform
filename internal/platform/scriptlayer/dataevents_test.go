package scriptlayer

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
)

// oneFile keeps the data event handlers of jane's locations.csv.
type oneFile struct {
	scripthandler.DataEvents
	added []scriptevents.DataHandler
}

func (*oneFile) StoredFile(_ context.Context, ref string) (scriptevents.StoredFile, bool, error) {
	return scriptevents.StoredFile{Kind: "resource", ID: "r1", Name: "locations.csv", Owner: "jane@example.com"}, ref == "mcp:resource:r1", nil
}

func (f *oneFile) DataHandlers(context.Context, string) ([]scriptevents.DataHandler, error) {
	return f.added, nil
}

func (f *oneFile) AddDataHandler(_ context.Context, h *scriptevents.DataHandler, _ string, enabled *bool) (scriptevents.DataHandler, bool, error) {
	got := *h
	got.ID, got.File, got.Enabled = "de_1", "locations.csv", enabled == nil || *enabled
	f.added = append(f.added, got)
	return got, true, nil
}

// #2439: handler_set kind=data, as a client sends it, runs a script for each
// new version of a file, with who approves one.
func TestDataHandler_IsSetByTheTool(t *testing.T) {
	h, _ := scheduleHandle(t)
	files := &oneFile{}
	h.handlers.Data = files
	send := func(args string) manageScriptInput {
		var in manageScriptInput
		require.NoError(t, json.Unmarshal([]byte(args), &in))
		return in
	}

	res := call(t, h, authorCtx(), send(`{"command":"handler_set","name":"daily","kind":"data","file":"mcp:resource:r1","approvers":["dana@example.com"]}`))
	require.False(t, res.IsError, resultText(res))
	got := resultFields(t, res)
	assert.Equal(t, "locations.csv", got["file_name"])
	assert.Equal(t, []any{"dana@example.com"}, got["approvers"])
	require.Len(t, files.added, 1)

	res = call(t, h, authorCtx(), send(`{"command":"handler_set","name":"daily","kind":"data","file":"mcp:resource:none"}`))
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), "only the owner of mcp:resource:none or an administrator")
}
