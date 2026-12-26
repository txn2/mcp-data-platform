//go:build integration

package acceptance

import "testing"

// Issue #3616: an item whose name holds the exact words asked for is on the
// first page right after it is saved, also with 1,000 items waiting to be
// indexed. It needs an embedder, so it runs in the embeddings environment.
//
// Wire forms: search takes intent as a string and sources as an array of
// strings; neither admits a second form.

// TestIssue3616_AFileIsFoundByItsNameWhileOthersWait: 1,000 files whose text
// holds the words wait for the embedder. A file saved now is the first result
// of search, and so is an asset saved now among the assets.
func TestIssue3616_AFileIsFoundByItsNameWhileOthersWait(t *testing.T) {
	c, db := connectAs(t, devOwnerAPIKey), issue1904DB(t)
	word := nonce("heron")
	seed := create3191(t, c, body3191("3616"), nil)
	path := nonce("acc3616")
	t.Cleanup(func() { issue1904Exec(t, db, `DELETE FROM resources WHERE path = $1`, path) })
	issue1904Exec(t, db, `INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		SELECT gen_random_uuid(), scope, scope_id, $2, n || '.csv', 'Another ' || n, $3 || ' counts are mentioned here.', 'text/csv', 1, $2 || n, 'mcp://user/' || scope_id || '/' || $2 || '/' || n || '.csv', uploader_sub, uploader_email
		FROM resources, generate_series(1, 1000) n WHERE id = $1`, seed.id, path, word)

	name := word + " counts in the north"
	made := c.call("manage_resource", map[string]any{
		"action": "create", "path": "acceptance", "display_name": name, "description": "Acceptance #3616.", "filename": path + ".csv",
		"content_type": "text/csv", "content": "a,b\n1,2\n",
	})
	reference := asString(made["reference"])
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": reference})
	})
	if got := issue2230First(t, c, word+" counts", "resources"); got != reference {
		t.Errorf("the first file is %s, want the one saved now, %s", got, reference)
	}

	asset := save2507(t, c, word+" counts of the week")
	if got := issue2230First(t, c, word+" counts", "assets"); got != "mcp:asset:"+asset {
		t.Errorf("the first asset is %s, want the one saved now, %s", got, asset)
	}
}
