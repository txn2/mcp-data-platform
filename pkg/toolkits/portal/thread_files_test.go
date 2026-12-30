package portal

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// create and reply send the files a comment comes with to the portal as they
// were named, with or without text (#3595).
func TestAMessageCarriesItsFiles(t *testing.T) {
	refs := []string{"mcp:resource:r1", "r2"}
	for _, body := range []string{"", "The plan"} {
		for _, in := range []manageFeedbackInput{
			{Action: fbActionCreate, KnowledgePageID: "kp_1", Body: body, Attachments: refs},
			{Action: fbActionReply, ThreadID: "thr_1", Body: body, Attachments: refs},
		} {
			stub := &portalStub{status: http.StatusCreated, answer: `{"id":"x","files":[{"resource_id":"r1","name":"plan.pdf"}]}`}
			res, _, err := createToolkit(t, stub).handleManageFeedback(callerCtx(), nil, in)
			require.NoError(t, err)
			require.False(t, res.IsError, "%v", decodeResult(t, res))
			assert.Equal(t, []any{"mcp:resource:r1", "r2"}, stub.body["attachments"])
			assert.Equal(t, "markdown", stub.body["format"])
			assert.Equal(t, body, stub.body["body"])
		}
	}
	for want, in := range map[string]manageFeedbackInput{
		"attach a file with action=reply":    {Action: fbActionEdit, ThreadID: "t", EventID: "e", Body: "x", Attachments: refs},
		"body is required for the reply":     {Action: fbActionReply, ThreadID: "t"},
		"action=report takes no attachments": {Action: fbActionReport, TryingTo: "x", BlockedBy: "y", Attachments: refs},
	} {
		res, _, _ := createToolkit(t, &portalStub{status: http.StatusOK, answer: `{}`}).handleManageFeedback(callerCtx(), nil, in)
		require.True(t, res.IsError)
		raw, err := json.Marshal(res.Content)
		require.NoError(t, err)
		assert.Contains(t, string(raw), want)
	}
}
