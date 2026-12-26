//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Issue #3615: resources/list gives a person the same files on every replica,
// each once, and none that they cannot open.
//
// Wire forms: resources/list takes a cursor string; the files are filed with
// manage_resource create, whose parameters used here are strings.

// walk3615 is every page of resources/list, each asked of the next connection
// in turn, and how often each address was given.
func walk3615(t *testing.T, on ...*client) map[string]int {
	t.Helper()
	given, cursor := map[string]int{}, ""
	for page := 0; page == 0 || cursor != ""; page++ {
		c := on[page%len(on)]
		res, err := c.session.ListResources(c.ctx, &mcp.ListResourcesParams{Cursor: cursor})
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		for _, r := range res.Resources {
			given[r.URI]++
		}
		cursor = res.NextCursor
	}
	return given
}

// TestIssue3615_EveryReplicaGivesTheSameFiles: files filed through one replica
// in a person's own library and in a persona's are in the list of the other,
// and a list whose pages the two answer in turn holds each file once.
func TestIssue3615_EveryReplicaGivesTheSameFiles(t *testing.T) {
	base := replicas(t)
	first, second := connectAt(t, base[0].base, devOwnerAPIKey), connectAt(t, base[1].base, devOwnerAPIKey)
	admin := connect(t)
	mine := create3191(t, first, body3191("3615-mine"), nil)
	persona := create3191(t, admin, body3191("3615-persona"), map[string]any{"scope": "persona", "scope_id": personaLibrary3191})

	a, b, both := walk3615(t, first), walk3615(t, second), walk3615(t, first, second)
	for name, list := range map[string]map[string]int{"the first replica": a, "the second replica": b, "the two in turn": both} {
		for _, uri := range []string{mine.uri, persona.uri} {
			if list[uri] != 1 {
				t.Errorf("%s: %s is listed %d times, want once", name, uri, list[uri])
			}
		}
		for uri, n := range list {
			if n != 1 {
				t.Errorf("%s: %s is listed %d times", name, uri, n)
			}
			if strings.HasPrefix(uri, "listchanged:") {
				t.Errorf("%s: %s is no resource", name, uri)
			}
		}
	}
	// Other criteria file and delete beside this one, so the whole lists are
	// not compared.
	if status, out := first.rest(http.MethodDelete, "/api/v1/resources/"+mine.id, http.NoBody); !succeeded(status) {
		t.Fatalf("deleting: %d %v", status, out)
	}
	if n := walk3615(t, second)[mine.uri]; n != 0 {
		t.Error("the other replica still lists a deleted file")
	}
}

// TestIssue3615_MoreFilesThanAPage: a person with more files than one page
// holds gets each of them once from two replicas in turn.
func TestIssue3615_MoreFilesThanAPage(t *testing.T) {
	base, db := replicas(t), issue1904DB(t)
	stamp := nonce("acc3615")
	owner := issue2089Key(t, connect(t), stamp, "dp_collaborator")
	one := create3191(t, owner, body3191("3615-many"), nil)
	const files = 450
	t.Cleanup(func() { issue1904Exec(t, db, `DELETE FROM resources WHERE path = $1`, stamp) })
	issue1904Exec(t, db, `INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		SELECT gen_random_uuid(), scope, scope_id, $2, n || '.csv', 'File ' || n, '', 'text/csv', 1, $2 || n, 'mcp://user/' || scope_id || '/' || $2 || '/' || n || '.csv', uploader_sub, uploader_email
		FROM resources, generate_series(1, $3::int) n WHERE id = $1`, one.id, stamp, files)

	given := walk3615(t, connectAt(t, base[0].base, owner.apiKey), connectAt(t, base[1].base, owner.apiKey))
	count := 0
	for uri, n := range given {
		if strings.Contains(uri, "/"+stamp+"/") {
			count++
		}
		if n != 1 {
			t.Errorf("%s is listed %d times", uri, n)
		}
	}
	if count != files {
		t.Errorf("%d of the %d files are listed", count, files)
	}
}

// TestIssue3615_NoFileThatCannotBeOpened: the peer's list has none of the
// owner's files, also when it goes on from the owner's cursor, and every managed
// file in it is read.
func TestIssue3615_NoFileThatCannotBeOpened(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	f := create3191(t, owner, body3191("3615-private"), nil)
	if walk3615(t, peer)[f.uri] != 0 {
		t.Error("the peer is given the owner's file")
	}
	res, err := peer.session.ListResources(peer.ctx, &mcp.ListResourcesParams{Cursor: "managed:"})
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range res.Resources {
		if r.URI == f.uri {
			t.Error("the peer is given the owner's file by a cursor")
		}
		if i >= 20 {
			break
		}
		out := peer.call("manage_resource", map[string]any{"action": "get", "reference": r.URI})
		if out["found"] != true {
			t.Errorf("%s is listed and not opened: %s", r.URI, fmt.Sprint(out))
		}
	}
}
