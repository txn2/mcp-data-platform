package feedbackapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

func TestStakeholders(t *testing.T) {
	// owner(1) + distinct active grantees (g1, g2); duplicate, revoked and a
	// persona share (no person) excluded.
	shares := []portaldomain.Share{
		{SharedWithUserID: "g1"},
		{SharedWithUserID: "g2"},
		{SharedWithUserID: "g1"},
		{SharedWithUserID: "g3", Revoked: true},
		{SharedWithEmail: ""},
		{SharedWithPersona: "analyst"},
	}
	assert.Len(t, stakeholdersOf("owner1", "owner1@x", shares), 3)
	assert.Len(t, stakeholdersOf("owner1", "owner1@x", nil), 1) // owner only
	// An owner who self-shares is not double-counted (by id or by email).
	assert.Len(t, stakeholdersOf("owner1", "owner1@x", []portaldomain.Share{{SharedWithUserID: "owner1"}}), 1)
	assert.Len(t, stakeholdersOf("uuid-owner", "owner@x", []portaldomain.Share{{SharedWithEmail: "Owner@X"}}), 1)
}

func TestSignedOff_CountsOnlyStakeholders(t *testing.T) {
	people := stakeholdersOf("u1", "owner@x", []portaldomain.Share{{SharedWithUserID: "g1"}, {SharedWithEmail: "Lee@X"}})
	signers := []threads.Signer{
		{ID: "g1", Email: "g1@x"},            // a grantee by id
		{ID: "other-id", Email: "lee@x"},     // a grantee by address
		{ID: "member", Email: "member@x"},    // a persona member: not a stakeholder
		{ID: "viewer", Email: "inherited@x"}, // a collection viewer: not a stakeholder
	}
	assert.Equal(t, 2, signedOff(people, signers))
	assert.Equal(t, 0, signedOff(people, nil))
}

func TestAssetSignoff(t *testing.T) {
	store := &mockThreadStore{signers: []threads.Signer{{ID: "g1"}, {ID: "g2"}}}
	assets := &mockAssetStore{getAsset: &portaldomain.Asset{ID: "asset_1", OwnerID: "u1"}}
	shares := &mockShareStore{listByAsset: []portaldomain.Share{{SharedWithUserID: "g1"}, {SharedWithUserID: "g2"}}}
	h := newThreadHandlerFull(store, assets, shares, nil, nil, &access.User{UserID: "u1", Email: "u1@example.com"})

	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/assets/asset_1/signoff", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var resp signoffSummary
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, 2, resp.SignedOff)
	assert.Equal(t, 3, resp.Stakeholders) // owner + g1 + g2
}

func TestAssetSignoffCountsOnlyStakeholders(t *testing.T) {
	// Approvers who are not stakeholders (a persona member, a
	// collection-inherited viewer) are not counted: an item shared with
	// nobody but approved by others reads 0 of 1, never 1 of 1.
	store := &mockThreadStore{signers: []threads.Signer{{ID: "m1"}, {ID: "m2"}, {ID: "m3"}}}
	assets := &mockAssetStore{getAsset: &portaldomain.Asset{ID: "asset_1", OwnerID: "u1"}}
	h := newThreadHandlerFull(store, assets, &mockShareStore{}, nil, nil, &access.User{UserID: "u1"})
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/assets/asset_1/signoff", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var resp signoffSummary
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, 1, resp.Stakeholders)
	assert.Equal(t, 0, resp.SignedOff)
}

func TestAssetSignoffNotFound(t *testing.T) {
	assets := &mockAssetStore{getErr: assert.AnError}
	h := newThreadHandlerFull(&mockThreadStore{}, assets, &mockShareStore{}, nil, nil, &access.User{UserID: "u1"})
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/assets/nope/signoff", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestAssetSignoffViewDenied(t *testing.T) {
	assets := &mockAssetStore{getAsset: &portaldomain.Asset{ID: "asset_1", OwnerID: "other"}}
	h := newThreadHandlerFull(&mockThreadStore{}, assets, &mockShareStore{}, nil, nil, &access.User{UserID: "u1", Email: "u1@example.com"})
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/assets/asset_1/signoff", nil)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestAssetSignoffUnauthorized(t *testing.T) {
	h := newThreadHandlerFull(&mockThreadStore{}, &mockAssetStore{}, &mockShareStore{}, nil, nil, nil)
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/assets/asset_1/signoff", nil)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestCollectionSignoff(t *testing.T) {
	store := &mockThreadStore{signers: []threads.Signer{{ID: "u1"}}}
	colls := &mockCollectionStore{getResult: &portaldomain.Collection{ID: "col_1", OwnerID: "u1"}}
	h := newThreadHandlerFull(store, &mockAssetStore{}, &mockShareStore{}, colls, nil, &access.User{UserID: "u1", Email: "u1@example.com"})

	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/collections/col_1/signoff", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var resp signoffSummary
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, 1, resp.SignedOff)
	assert.Equal(t, 1, resp.Stakeholders) // owner only (no collection shares)
}

func TestAssetSignoffCountError(t *testing.T) {
	store := &mockThreadStore{signoffErr: assert.AnError}
	assets := &mockAssetStore{getAsset: &portaldomain.Asset{ID: "asset_1", OwnerID: "u1"}}
	h := newThreadHandlerFull(store, assets, &mockShareStore{}, nil, nil, &access.User{UserID: "u1"})
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/assets/asset_1/signoff", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestCollectionSignoffNotFound(t *testing.T) {
	colls := &mockCollectionStore{getErr: assert.AnError}
	h := newThreadHandlerFull(&mockThreadStore{}, &mockAssetStore{}, &mockShareStore{}, colls, nil, &access.User{UserID: "u1"})
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/collections/nope/signoff", nil)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestCollectionSignoffAdmin(t *testing.T) {
	store := &mockThreadStore{}
	colls := &mockCollectionStore{getResult: &portaldomain.Collection{ID: "col_1", OwnerID: "other"}}
	h := newThreadHandlerFull(store, &mockAssetStore{}, &mockShareStore{}, colls, nil, &access.User{UserID: "admin1", Roles: []string{"admin"}})
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/collections/col_1/signoff", nil)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestCollectionSignoffShareError(t *testing.T) {
	colls := &mockCollectionStore{getResult: &portaldomain.Collection{ID: "col_1", OwnerID: "u1"}}
	shares := &mockShareStore{listByCollE: assert.AnError}
	h := newThreadHandlerFull(&mockThreadStore{}, &mockAssetStore{}, shares, colls, nil, &access.User{UserID: "u1"})
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/collections/col_1/signoff", nil)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestCollectionSignoffDenied(t *testing.T) {
	colls := &mockCollectionStore{getResult: &portaldomain.Collection{ID: "col_1", OwnerID: "other"}}
	h := newThreadHandlerFull(&mockThreadStore{}, &mockAssetStore{}, &mockShareStore{}, colls, nil, &access.User{UserID: "u1"})
	w := doThreadReq(t, h, http.MethodGet, "/api/v1/portal/collections/col_1/signoff", nil)
	assert.Equal(t, http.StatusForbidden, w.Code)
}
