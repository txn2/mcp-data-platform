package portal

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// ownerCallerCtx is the asset owner's tool call as the tool-call middleware
// records it: the platform context and the caller the self-call serves as.
func ownerCallerCtx() context.Context {
	return mcpcontext.WithCaller(ownerCtx(), mcpcontext.Caller{UserID: ownerID, Email: ownerEmail, Roles: []string{"analyst"}})
}

// TestSharePersona_MadeThroughThePortalAsTheCaller (#2906): a share to a
// persona is made by the portal's share route, served as the caller, with the
// tool's fields as the route takes them, and reads back the persona.
func TestSharePersona_MadeThroughThePortalAsTheCaller(t *testing.T) {
	stub := &portalStub{status: http.StatusCreated, answer: `{"share":{"id":"sh_1","token":"tok1","shared_with_persona":"finance","permission":"editor","access_mode":"restricted"},"outcome":"created"}`}
	tk := shareToolkit(t, &recordingShareStore{}, nil)
	tk.SetSelfHandler(stub)
	tk.SetFeedbackNotifications(&recordingShareNotifier{})

	res := callManage(ownerCallerCtx(), t, tk, manageAssetInput{
		Action: actionShare, AssetID: shareAssetID, Persona: "finance", Permission: "editor",
	})
	require.False(t, res.IsError, resultText(t, res))

	assert.Equal(t, http.MethodPost, stub.method)
	assert.Equal(t, "/api/v1/portal/assets/"+shareAssetID+"/shares", stub.path)
	assert.True(t, stub.served)
	assert.Equal(t, ownerID, stub.caller.UserID)
	assert.Equal(t, map[string]any{"shared_with_persona": "finance", "permission": "editor"}, stub.body)

	out := decodeResult(t, res)
	assert.Equal(t, "finance", out["persona"])
	assert.Equal(t, "finance", out["shared_with"])
	assert.Equal(t, true, out["notified"])
	assert.Equal(t, "https://platform.example.com/portal/view/tok1", out["share_url"])
	assert.Contains(t, out["message"], "everyone in the finance persona")
	assert.Contains(t, out["message"], "Each member was told in their Inbox")
}

// TestSharePersona_NotifyFalseTellsNobody: notify false reaches the route,
// and the answer says nobody was told.
func TestSharePersona_NotifyFalseTellsNobody(t *testing.T) {
	stub := &portalStub{status: http.StatusCreated, answer: `{"share":{"id":"sh_1","token":"tok1","shared_with_persona":"finance","permission":"viewer"},"outcome":"created"}`}
	tk := shareToolkit(t, &recordingShareStore{}, nil)
	tk.SetSelfHandler(stub)
	tk.SetFeedbackNotifications(&recordingShareNotifier{})

	no := false
	res := callManage(ownerCallerCtx(), t, tk, manageAssetInput{
		Action: actionShare, AssetID: shareAssetID, Persona: "finance", Notify: &no,
	})
	require.False(t, res.IsError, resultText(t, res))
	assert.Equal(t, false, stub.body["notify"])
	out := decodeResult(t, res)
	assert.Equal(t, false, out["notified"])
	assert.NotContains(t, out["message"], "was told")
}

// TestSharePersona_Refusals: a persona and a person together, a call with no
// signed-in caller, and the portal's own refusal are reported, and only the
// last reaches the portal.
func TestSharePersona_Refusals(t *testing.T) {
	stub := &portalStub{status: http.StatusBadRequest, answer: `{"title":"Bad Request","status":400,"detail":"no persona named nobody"}`}
	tk := shareToolkit(t, &recordingShareStore{}, nil)
	tk.SetSelfHandler(stub)

	res := callManage(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionShare, AssetID: shareAssetID, Persona: "finance", Recipient: "x@example.com"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), errPersonaAndRecipient)

	res = callManage(ownerCtx(), t, tk, manageAssetInput{Action: actionShare, AssetID: shareAssetID, Persona: "finance"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "signed-in caller")
	assert.False(t, stub.served, "a refused share reached the portal")

	res = callManage(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionShare, AssetID: shareAssetID, Persona: "nobody"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "no persona named nobody (HTTP 400)")

	stub.status, stub.answer = http.StatusCreated, "not json"
	res = callManage(ownerCallerCtx(), t, tk, manageAssetInput{Action: actionShare, AssetID: shareAssetID, Persona: "finance"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "reading the portal's answer")
}

// TestShareRecipient_NotifyFalseTellsNobody (#2906): a share to a person
// made with notify false is made and announces nothing.
func TestShareRecipient_NotifyFalseTellsNobody(t *testing.T) {
	shares := &recordingShareStore{}
	tk := shareToolkit(t, shares, nil)
	notifier := &recordingShareNotifier{}
	tk.SetFeedbackNotifications(notifier)

	no := false
	res := callManage(ownerCtx(), t, tk, manageAssetInput{
		Action: actionShare, AssetID: shareAssetID, Recipient: "john@example.com", Notify: &no,
	})
	require.False(t, res.IsError, resultText(t, res))
	require.Len(t, shares.shares, 1)
	assert.Zero(t, notifier.calls, "notify false still told the recipient")
	assert.Equal(t, false, decodeResult(t, res)["notified"])
}
