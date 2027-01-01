//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3763: one asset whose tags are JSON null, as the first
// releases wrote them for an asset without tags, is listed with the others. The
// Assets page in the portal reads these routes. What the migration makes of such
// a row is asserted by TestMigrationsAgainstRealPostgres_TagsAreAList, and by
// test/upgrade with one from the last release.
//
// Wire forms: the list routes take everyone, f.tag and sort as query strings.

func TestIssue3763_AnAssetWithNullTagsIsListed(t *testing.T) {
	p := newPlatform3698(t)
	if _, err := p.db.ExecContext(t.Context(), `INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key, tags) VALUES ('x', 'x', 'x', 'text/csv', 'b', 'k', 'null')`); err == nil || !strings.Contains(err.Error(), "portal_assets_tags_list") {
		t.Errorf("the database takes tags that are null: %v", err)
	}
	p.exec(t, `ALTER TABLE portal_assets DROP CONSTRAINT portal_assets_tags_list`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, tags, size_bytes) VALUES
			('as_null', 'STAFF', 'staff3698@example.com', 'Quay report', 'text/csv', 'b', 'k', 'null', 1),
			('as_tags', 'STAFF', 'staff3698@example.com', 'Pier report', 'text/csv', 'b', 'k', '["weekly"]', 1)`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('co_1', 'STAFF', 'staff3698@example.com', 'Reports')`,
		`INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('se_1', 'co_1', '', 0)`,
		`INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('it_1', 'se_1', 'as_null', 0), ('it_2', 'se_1', 'as_tags', 1)`)

	for what, ask := range map[string]struct {
		who   *client
		path  string
		total float64
		holds string
	}{
		"the owner's assets":     {p.staff, "/api/v1/portal/assets/list", 2, "Quay report"},
		"everybody's assets":     {p.admin, "/api/v1/portal/assets/list?everyone=true", 2, "Quay report"},
		"the assets with a tag":  {p.staff, "/api/v1/portal/assets/list?f.tag=weekly", 1, "Pier report"},
		"the collections":        {p.staff, "/api/v1/portal/collections/list", 1, `"assets":2`},
		"everybody's collection": {p.admin, "/api/v1/portal/collections/list?everyone=true", 1, `"assets":2`},
	} {
		status, got := ask.who.rest(http.MethodGet, ask.path, http.NoBody)
		said := asJSON(got)
		if status != http.StatusOK || got["total"] != ask.total || !strings.Contains(said, ask.holds) || strings.Contains(said, `"tags":null`) {
			t.Errorf("%s: %d, total %v, want 200 and %v with %s: %.900s", what, status, got["total"], ask.total, ask.holds, said)
		}
	}
}
