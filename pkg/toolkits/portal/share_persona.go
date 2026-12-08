package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// A share addressed to a persona is made through the portal's own share route
// (#2906): which personas may be named, how the share is built, and how its
// members are told are the portal's, so a persona share made here and one made
// in the share dialog are the same share and tell the same people.

// An editor's share of an asset goes the same way (#2940), so what an editor
// may grant is decided in one place, and so does taking a share away, whose
// answer says what still lets the recipient in (#2947).

// portalShareRequest is the body of POST /api/v1/portal/assets/{id}/shares.
type portalShareRequest struct {
	SharedWithPersona string `json:"shared_with_persona,omitempty"`
	SharedWithEmail   string `json:"shared_with_email,omitempty"`
	Permission        string `json:"permission,omitempty"`
	AccessMode        string `json:"access_mode,omitempty"`
	ExpiresIn         string `json:"expires_in,omitempty"`
	Notify            *bool  `json:"notify,omitempty"`
}

// portalShareAnswer is what the route answers: the share, and what granting it
// did.
type portalShareAnswer struct {
	Share   portal.Share           `json:"share"`
	Outcome string                 `json:"outcome"`
	Was     portal.SharePermission `json:"was"`
}

// errPersonaAndRecipient refuses a share naming both a persona and a person.
const errPersonaAndRecipient = "a share is addressed to a person (recipient) or to a persona (persona), not both"

// sharePortal shares the asset through the portal, with a persona or with the
// person at email, as a link when there is neither.
func (t *Toolkit) sharePortal(ctx context.Context, asset *portal.Asset, email string, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	raw, err := wirejson.Marshal(portalShareRequest{
		SharedWithPersona: input.Persona, SharedWithEmail: email, Permission: input.Permission,
		AccessMode: input.AccessMode, ExpiresIn: input.ExpiresIn, Notify: input.Notify,
	})
	if err != nil {
		return toolkit.ErrorResult("encoding the share: " + err.Error()), nil, nil
	}
	var answer portalShareAnswer
	if refused := t.askPortal(ctx, portalAsk{what: "share the asset", method: http.MethodPost, path: sharesPath(asset.ID), body: raw}, &answer); refused != nil {
		return refused, nil, nil
	}
	granted := assetshare.Result{Outcome: answer.Outcome, Was: answer.Was}
	notified := wantsNotify(input) && t.notifier != nil && named(answer.Share) && granted.Tells(answer.Share)
	return t.shareAnswer(asset.ID, answer.Share, granted, notified)
}

func sharesPath(assetID string) string {
	return "/api/v1/portal/assets/" + url.PathEscape(assetID) + "/shares"
}

// portalAsk is a request of the portal, and what it is for in a refusal.
type portalAsk struct {
	what, method, path string
	body               []byte
}

// askPortal makes a request of the portal as the caller and reads its answer
// into out, or is the refusal to give the caller.
func (t *Toolkit) askPortal(ctx context.Context, ask portalAsk, out any) *mcp.CallToolResult {
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok || caller.UserID == "" {
		return toolkit.ErrorResult("sharing needs a signed-in caller")
	}
	status, answer, err := t.servePortal(ctx, caller, ask.method, ask.path, ask.body)
	if err != nil {
		return toolkit.ErrorResult("asking the portal to " + ask.what + ": " + err.Error())
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return toolkit.ErrorResult(portalRefusal(ask.what, status, answer))
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return toolkit.ErrorResult("reading the portal's answer: " + err.Error())
	}
	return nil
}

func named(s portal.Share) bool {
	return s.SharedWithEmail != "" || s.SharedWithPersona != ""
}

// wantsNotify reports whether the share should tell its recipients: unless
// notify is false, as in the portal's share dialog.
func wantsNotify(input manageAssetInput) bool {
	return input.Notify == nil || *input.Notify
}
