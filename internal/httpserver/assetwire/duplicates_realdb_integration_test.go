//go:build integration

package assetwire

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/assetbulk"
	"github.com/txn2/mcp-data-platform/internal/portal/duplicates"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// embed gives an asset a vector that points along one axis.
func (s *site) embed(t *testing.T, axis int, ids ...string) {
	t.Helper()
	v := strings.Split(strings.TrimSuffix(strings.Repeat("0,", 768), ","), ",")
	v[axis] = "1"
	for _, id := range ids {
		s.run(t, `UPDATE portal_assets SET embedding = $2::vector, embedding_model = 'm' WHERE id = $1`, id, "["+strings.Join(v, ",")+"]")
	}
}

func TestRealDB_PossibleDuplicates(t *testing.T) {
	s := newSite(t)
	for id, by := range map[string]string{"a1": "ann", "a2": "ann", "a3": "ann", "c1": "ann", "c2": "ann", "new": "ann", "b1": "bob", "b2": "bob"} {
		s.asset(t, id, by, "[]")
	}
	s.embed(t, 0, "a1", "a2", "a3", "b1", "b2")
	s.embed(t, 1, "c1", "c2")
	s.run(t, `INSERT INTO portal_asset_verifications (asset_id, verified_by, verified_at, verified_version) VALUES ('a1', 'kim@example.com', NOW(), 1)`)

	var all, one library.Copies
	require.Equal(t, http.StatusOK, s.do(t, http.MethodGet, "/api/v1/portal/duplicates/list", "", &all))
	require.Len(t, all.Groups, 2)
	assert.Equal(t, []int{2, 5, 0, 6, 5}, []int{all.Total, all.Members, all.Dismissed, all.Assets, all.Compared}, "new is not indexed, bob's are not hers")
	s.do(t, http.MethodGet, "/api/v1/portal/duplicates/list?per_page=1&page=2", "", &one)
	require.Len(t, one.Groups, 1)
	assert.Equal(t, all.Groups[1].Digest, one.Groups[0].Digest)

	require.Equal(t, http.StatusNoContent, s.do(t, http.MethodPost, "/api/v1/portal/duplicates/dismissals", `{"digest":"`+one.Groups[0].Digest+`"}`, nil))
	s.do(t, http.MethodGet, "/api/v1/portal/duplicates/list", "", &all)
	assert.Equal(t, []int{1, 1}, []int{all.Total, all.Dismissed})
	s.do(t, http.MethodGet, "/api/v1/portal/duplicates/list?dismissed=true", "", &all)
	require.Len(t, all.Groups, 1)
	assert.Equal(t, one.Groups[0].Digest, all.Groups[0].Digest)
	assert.Equal(t, http.StatusForbidden, s.do(t, http.MethodGet, "/api/v1/portal/duplicates/list?everyone=true", "", nil))
	assert.Equal(t, http.StatusBadRequest, s.do(t, http.MethodGet, "/api/v1/portal/duplicates/list?page=0", "", nil))
	s.as = person("boss")
	s.do(t, http.MethodGet, "/api/v1/portal/duplicates/list?everyone=true", "", &all)
	assert.Equal(t, []int{3, 8}, []int{all.Total, all.Assets})
}

func TestRealDB_WhatMovingCopiesMeans(t *testing.T) {
	s := newSite(t)
	for id, by := range map[string]string{"a1": "ann", "a2": "ann", "a3": "ann", "b1": "bob"} {
		s.asset(t, id, by, "[]")
	}
	s.share(t, "a1-kim", "asset_id", "a1", "shared_with_email", "kim@example.com")
	s.share(t, "a2-kim", "asset_id", "a2", "shared_with_email", "kim@example.com")
	s.share(t, "a2-bob", "asset_id", "a2", "shared_with_email", "bob@example.com")
	s.share(t, "a3-bob", "asset_id", "a3", "shared_with_email", "bob@example.com")
	s.run(t, `INSERT INTO portal_asset_links (from_asset_id, to_asset_id) VALUES ('b1', 'a2'), ('b1', 'a3'), ('a2', 'a3')`)
	var got duplicates.Effect
	require.Equal(t, http.StatusOK, s.do(t, http.MethodGet, "/api/v1/portal/duplicates/effect?keep=a1&id=a2&id=a3", "", &got))
	assert.Equal(t, duplicates.Effect{People: 1, Links: 1}, got, "bob loses them; b1 links to both, and a2 goes itself")
	for path, want := range map[string]int{"keep=b1&id=a1": 404, "keep=a1&id=b1": 404, "keep=a1&id=a1": 400, "keep=a1": 400} {
		assert.Equal(t, want, s.do(t, http.MethodGet, "/api/v1/portal/duplicates/effect?"+path, "", nil), path)
	}
}

func TestRealDB_AnOutdatedAssetNamesAnother(t *testing.T) {
	s := newSite(t)
	for id, by := range map[string]string{"a1": "ann", "a2": "ann", "a3": "ann", "b1": "bob"} {
		s.asset(t, id, by, "[]")
	}
	var done assetbulk.Result
	require.Equal(t, http.StatusOK, s.do(t, http.MethodPost, "/api/v1/portal/assets/bulk", `{"action":"set_status","asset_ids":["a2","a3"],"status":"deprecated","replaced_by":"a1"}`, &done))
	assert.Len(t, done.Applied, 2, done.Skipped)
	var a portaldomain.Asset
	s.do(t, http.MethodGet, "/api/v1/portal/assets/a2", "", &a)
	require.NotNil(t, a.Status)
	assert.Equal(t, "a1", a.Status.ReplacedBy)
	// A program that sets the note alone keeps it; the asset itself and one
	// the caller cannot open are refused the same way.
	require.Equal(t, http.StatusOK, s.do(t, http.MethodPut, "/api/v1/portal/assets/a2/status", `{"status":"deprecated","note":"See the new one"}`, &a))
	assert.Equal(t, "a1", a.Status.ReplacedBy)
	for _, id := range []string{"a2", "b1", "nothing"} {
		assert.Equal(t, http.StatusBadRequest, s.do(t, http.MethodPut, "/api/v1/portal/assets/a2/status", `{"status":"deprecated","replaced_by":"`+id+`"}`, nil), id)
	}
	require.NotNil(t, done.Undo)
	require.Less(t, s.do(t, http.MethodPost, "/api/v1/portal/undo/"+done.Undo.ID, "", nil), 300)
	assert.Equal(t, "1", s.one(t, `SELECT COUNT(*) FROM portal_asset_status`), "a2 was changed since")
}
