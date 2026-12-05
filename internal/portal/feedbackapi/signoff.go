package feedbackapi

import (
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/portal/access"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Sign-off aggregation (Phase 3 / #603). "N of M approved", where M is the
// artifact owner plus its active share grantees and N the ones among them who
// left an approval event on the artifact's threads. The portal shows it once
// the item is shared with someone (M > 1): its owner alone is not a sign-off.

// signoffSummary is the response for an artifact's sign-off aggregation.
type signoffSummary struct {
	SignedOff    int `json:"signed_off"`
	Stakeholders int `json:"stakeholders"`
}

// assetSignoff handles GET /api/v1/portal/assets/{id}/signoff.
//
// @Summary      Asset sign-off summary
// @Description  Count of stakeholders who signed off (N) out of the total stakeholders (M = owner + the people the item is shared with; a share to a persona adds no one). Only a stakeholder's approval counts.
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {object}  signoffSummary
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/signoff [get]
func (h *Handler) assetSignoff(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	id := r.PathValue("id")
	asset, err := h.cfg.Assets.Get(r.Context(), id)
	if err != nil || asset == nil || asset.DeletedAt != nil {
		httpjson.WriteError(w, http.StatusNotFound, "asset not found")
		return
	}
	if !h.assetViewable(w, r, id, asset, user) {
		return
	}
	shares, err := h.cfg.Shares.ListByAsset(r.Context(), id)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load shares")
		return
	}
	h.writeSignoff(w, r, portaldomain.TargetTypeAsset, id, stakeholdersOf(asset.OwnerID, asset.OwnerEmail, shares))
}

// collectionSignoff handles GET /api/v1/portal/collections/{id}/signoff.
//
// @Summary      Collection sign-off summary
// @Description  Count of stakeholders who signed off (N) out of the total stakeholders (M = owner + the people the item is shared with; a share to a persona adds no one). Only a stakeholder's approval counts.
// @Tags         Feedback
// @Produce      json
// @Param        id  path  string  true  "Collection ID"
// @Success      200  {object}  signoffSummary
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/collections/{id}/signoff [get]
func (h *Handler) collectionSignoff(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	id := r.PathValue("id")
	coll, err := h.cfg.Collections.Get(r.Context(), id)
	if err != nil || coll == nil || coll.DeletedAt != nil {
		httpjson.WriteError(w, http.StatusNotFound, "collection not found")
		return
	}
	if coll.OwnerID != user.UserID && !h.access.IsAdmin(user) && h.access.CollectionSharePermission(r.Context(), id, user) == "" {
		httpjson.WriteError(w, http.StatusForbidden, "you do not have access to this collection")
		return
	}
	shares, err := h.cfg.Shares.ListByCollection(r.Context(), id)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load shares")
		return
	}
	h.writeSignoff(w, r, portaldomain.TargetTypeCollection, id, stakeholdersOf(coll.OwnerID, coll.OwnerEmail, shares))
}

// writeSignoff writes the N-of-M summary: M is the item's stakeholders and N
// the ones among them who left an approval. An approval from anyone else (a
// member of a persona the item is shared with, a viewer through a collection)
// is not a stakeholder's and is not counted, so the summary never reads "1 of
// 1" for an item its owner has not approved (#2908).
func (h *Handler) writeSignoff(w http.ResponseWriter, r *http.Request, targetType, id string, people []stakeholder) {
	signers, err := h.cfg.Threads.Signoffs(r.Context(), targetType, id, h.external(access.GetUser(r.Context())))
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to count sign-offs")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, signoffSummary{SignedOff: signedOff(people, signers), Stakeholders: len(people)})
}

// stakeholder is one person an item's sign-off counts: its owner, or a person
// it is shared with by id or address.
type stakeholder struct {
	id, email string
}

// signed reports whether one of the signers is this stakeholder.
func (s stakeholder) signed(signers []threads.Signer) bool {
	for _, sg := range signers {
		if (s.id != "" && sg.ID == s.id) || (s.email != "" && strings.EqualFold(sg.Email, s.email)) {
			return true
		}
	}
	return false
}

// signedOff is how many stakeholders signed off.
func signedOff(people []stakeholder, signers []threads.Signer) int {
	n := 0
	for _, p := range people {
		if p.signed(signers) {
			n++
		}
	}
	return n
}

// stakeholdersOf returns M's people: the artifact owner (always one) plus each
// distinct person holding an active share, excluding the owner themselves --
// by id OR email, since a self-share may be recorded by either (an owner who
// self-shares must not be counted twice). A share to a persona names no
// person and adds none.
func stakeholdersOf(ownerID, ownerEmail string, shares []portaldomain.Share) []stakeholder {
	ownerKey := strings.ToLower(ownerEmail)
	people := []stakeholder{{id: ownerID, email: ownerKey}}
	seen := make(map[string]struct{}, len(shares))
	for _, s := range shares {
		if !access.IsShareActive(s) {
			continue
		}
		key := s.SharedWithUserID
		if key == "" {
			key = strings.ToLower(s.SharedWithEmail)
		}
		if key == "" || key == ownerID || (ownerKey != "" && key == ownerKey) {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		people = append(people, stakeholder{id: s.SharedWithUserID, email: strings.ToLower(s.SharedWithEmail)})
	}
	return people
}
