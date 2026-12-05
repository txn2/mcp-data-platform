package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// A share addressed to a persona is made through the portal's own share route
// (#2906): which personas may be named, how the share is built, and how its
// members are told are the portal's, so a persona share made here and one made
// in the share dialog are the same share and tell the same people.

// personaShareRequest is the body of POST /api/v1/portal/assets/{id}/shares
// for a persona.
type personaShareRequest struct {
	SharedWithPersona string `json:"shared_with_persona"`
	Permission        string `json:"permission,omitempty"`
	AccessMode        string `json:"access_mode,omitempty"`
	ExpiresIn         string `json:"expires_in,omitempty"`
	Notify            *bool  `json:"notify,omitempty"`
}

// personaShareAnswer is what the route answers: the share and its link.
type personaShareAnswer struct {
	portal.Share
	ShareURL string `json:"share_url"`
}

// errPersonaAndRecipient refuses a share naming both a persona and a person.
const errPersonaAndRecipient = "a share is addressed to a person (recipient) or to a persona (persona), not both"

// handlePersonaShare shares the asset with a persona through the portal.
func (t *Toolkit) handlePersonaShare(ctx context.Context, asset *portal.Asset, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.Recipient != "" {
		return toolkit.ErrorResult(errPersonaAndRecipient), nil, nil
	}
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok || caller.UserID == "" {
		return toolkit.ErrorResult("sharing with a persona needs a signed-in caller"), nil, nil
	}
	raw, err := wirejson.Marshal(personaShareRequest{
		SharedWithPersona: input.Persona, Permission: input.Permission,
		AccessMode: input.AccessMode, ExpiresIn: input.ExpiresIn, Notify: input.Notify,
	})
	if err != nil {
		return toolkit.ErrorResult("encoding the share: " + err.Error()), nil, nil
	}
	path := "/api/v1/portal/assets/" + url.PathEscape(asset.ID) + "/shares"
	status, body, err := t.servePortal(ctx, caller, http.MethodPost, path, raw)
	if err != nil {
		return toolkit.ErrorResult("sharing the asset: " + err.Error()), nil, nil
	}
	if status != http.StatusCreated {
		return toolkit.ErrorResult(portalRefusal("share the asset", status, body)), nil, nil
	}
	var answer personaShareAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return toolkit.ErrorResult("reading the share: " + err.Error()), nil, nil
	}
	share := answer.Share
	notified := wantsNotify(input) && t.notifier != nil
	return toolkit.JSONResultTyped(shareOutput{
		ShareID:    share.ID,
		AssetID:    asset.ID,
		ShareURL:   t.shareURL(share.Token),
		SharedWith: share.SharedWithPersona,
		Persona:    share.SharedWithPersona,
		Permission: string(share.Permission),
		AccessMode: string(share.AccessMode),
		ExpiresAt:  share.ExpiresAt,
		Notified:   notified,
		Message:    shareMessage(share, notified),
	})
}

// wantsNotify reports whether the share should tell its recipients: unless
// notify is false, as in the portal's share dialog.
func wantsNotify(input manageAssetInput) bool {
	return input.Notify == nil || *input.Notify
}
