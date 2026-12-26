//go:build integration

package assetwire

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/itemuses"
	"github.com/txn2/mcp-data-platform/internal/portal/versionlimit"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// openKinds lets the reader open every item but those named closed.
func openKinds(t *testing.T, closed ...string) {
	t.Helper()
	linkfilter.InstallItems(func(_ context.Context, kind string, ids []string) (map[string]project.Item, error) {
		out := map[string]project.Item{}
		for _, id := range ids {
			out[id] = project.Item{Name: "The " + kind, Path: "/portal/" + kind + "/" + id}
		}
		for _, id := range closed {
			delete(out, id)
		}
		return out, nil
	})
	t.Cleanup(func() { linkfilter.InstallItems(nil) })
}

func kindsOf(l itemuses.List) map[string]string {
	out := map[string]string{}
	for _, it := range l.Data {
		out[it.Kind] = it.ID
	}
	return out
}

func TestRealDB_WhatUsesAFile(t *testing.T) {
	s := newFiles(t)
	seedFiles(t, s)
	const script = "11111111-1111-4111-8111-111111111111"
	s.asset(t, "a1", "bob", "[]")
	s.run(t, `INSERT INTO portal_asset_refs (asset_id, target_kind, target_id, uri, ref_token) VALUES ('a1', 'resource', 'team', 'u', 't1')`)
	s.run(t, `INSERT INTO portal_knowledge_pages (id, slug, title, body) VALUES ('k1', 'k1', 'How we open', 'See mcp:resource:team')`)
	s.run(t, `INSERT INTO portal_knowledge_pages (id, slug, title, body, deleted_at) VALUES ('k2', 'k2', 'Old', 'See mcp:resource:team', NOW())`)
	s.run(t, `INSERT INTO scripts (id, name, display_name, owner_email, version, source_code) VALUES ($1, 'open', 'Open', 'bob@example.com', 1, 'x')`, script)
	s.run(t, `INSERT INTO sites (id, name, owner_email, created_by) VALUES ('s1', 'handbook', 'bob@example.com', 'bob@example.com')`)
	s.run(t, `INSERT INTO site_media (site_id, prefix, scope, scope_id, folder, created_by) VALUES ('s1', '/media', 'persona', 'analyst', 'checklists', 'bob@example.com')`)
	openKinds(t, "a1")

	var got itemuses.Answer
	require.Equal(t, http.StatusOK, s.do(t, http.MethodGet, "/api/v1/portal/resources/team/uses", "", &got))
	assert.Nil(t, got.Uses)
	assert.Equal(t, map[string]string{"knowledge_page": "k1", "site": "handbook"}, kindsOf(got.UsedBy))
	assert.Equal(t, []int{3, 1}, []int{got.UsedBy.Total, got.UsedBy.Hidden}, "an asset the reader cannot open is a number")
	for _, it := range got.UsedBy.Data {
		assert.NotEmpty(t, it.Name)
		assert.NotEmpty(t, it.Href)
	}
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/resources/secret/uses", "", nil))
}

func TestRealDB_WhatUsesAnAsset(t *testing.T) {
	s := newSite(t)
	for id, by := range map[string]string{"a1": "ann", "a2": "ann", "a3": "bob", "hidden": "bob"} {
		s.asset(t, id, by, "[]")
	}
	s.run(t, `INSERT INTO portal_asset_links (from_asset_id, to_asset_id) VALUES ('a2', 'a1'), ('hidden', 'a1'), ('a1', 'a3')`)
	s.run(t, `INSERT INTO portal_asset_refs (asset_id, target_kind, target_id, uri, ref_token) VALUES ('a2', 'asset', 'a1', 'u', 't1')`)
	openKinds(t, "hidden")

	var got itemuses.Answer
	require.Equal(t, http.StatusOK, s.do(t, http.MethodGet, "/api/v1/portal/assets/a1/uses", "", &got))
	assert.Equal(t, map[string]string{"asset": "a2"}, kindsOf(got.UsedBy))
	assert.Equal(t, []int{2, 1}, []int{got.UsedBy.Total, got.UsedBy.Hidden})
	require.NotNil(t, got.Uses)
	assert.Equal(t, map[string]string{"asset": "a3"}, kindsOf(*got.Uses))
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/assets/hidden/uses", "", nil))
}

func TestRealDB_WhatALimitOnVersionsDeletes(t *testing.T) {
	s := newSite(t)
	s.asset(t, "a1", "ann", "[]")
	s.run(t, `INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes) SELECT 'v' || n, 'a1', n, 'k' || n, 'b', 'text/html', 1 FROM generate_series(1, 6) n`)
	s.run(t, `UPDATE portal_assets SET current_version = 6, s3_key = 'k6', published_version = 2 WHERE id = 'a1'`)
	path := "/api/v1/portal/assets/a1/versions/keep-preview"

	var kept versionlimit.Kept
	require.Equal(t, http.StatusOK, s.do(t, http.MethodGet, path+"?keep=3", "", &kept))
	assert.Equal(t, versionlimit.Kept{Keep: 3, Deletes: 3}, kept, "1, 3 and 4: the next version is 7 and 2 is published")
	s.do(t, http.MethodGet, path+"?keep=0", "", &kept)
	assert.Zero(t, kept.Deletes)
	s.do(t, http.MethodGet, path, "", &kept)
	assert.Equal(t, 100, kept.Keep)
	assert.Equal(t, http.StatusBadRequest, s.do(t, http.MethodGet, path+"?keep=-4", "", nil))
	s.as = person("bob")
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, path, "", nil))
}
