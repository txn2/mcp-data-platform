//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #3730: a folder with more files than one move carries is refused with
// what works for it: the folders in it with their number of files, or, for
// files directly in it, the way by reference. A folder up to the limit moves in
// one call, through the tool and through the portal.
//
// The Move sheet, and that its limit of 500 counts only selected files, are the
// vitest cases of ui/src/pages/resources/files/moveLarge.test.tsx. The order of
// the folders, the first 20 of many, and the time a folder of 100,000 files
// takes to refuse are tests of internal/platform/foldermove.
//
// Wire forms: manage_resource move takes folder, scope, scope_id and path as
// strings and dry_run as a boolean, and references as a list of strings; list
// takes path as a string. POST /api/v1/resources/folders/move takes a JSON
// object of scope, scope_id, from and to strings, with dry_run true and left
// out.

const limit3730 = 20_000

// large3730 is a folder of the caller's own library, with files in it that
// nothing but the database knows.
type large3730 struct {
	c *client
	folder3570
	prefix string
}

func newLarge3730(t *testing.T) large3730 {
	t.Helper()
	c := connectFor(t, 20*time.Minute)
	f := large3730{c: c, prefix: "acc3730-" + unique1579() + "-"}
	f.path = "acceptance-3730/" + unique1579() + "/archive"
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": f.path, "filename": "first.txt", "display_name": "Acceptance 3730", "description": "A file of a large folder (#3730).",
		"content": "one", "content_type": "text/plain",
	})
	f.id, f.uri = map[string]string{"first.txt": asString(out["resource_id"])}, map[string]string{"first.txt": asString(out["uri"])}
	row := f.row(t, c, "first.txt")
	f.scope, f.scopeID = asString(row["scope"]), asString(row["scope_id"])
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if _, err := devDB(t).ExecContext(ctx, `DELETE FROM resources WHERE id LIKE $1`, f.prefix+"%"); err != nil {
			t.Logf("removing the seeded files: %v", err)
		}
		connect(t).rest(http.MethodDelete, "/api/v1/resources/"+f.id["first.txt"], http.NoBody)
	})
	return f
}

// fill adds n files to a folder in it, "" for the folder itself.
func (f large3730) fill(t *testing.T, sub string, n int) {
	t.Helper()
	path := strings.TrimSuffix(f.path+"/"+sub, "/")
	if _, err := devDB(t).ExecContext(t.Context(), `
		INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes,
		                       s3_key, uri, tags, uploader_sub, content_text, content_indexed_at)
		SELECT $1 || $5 || '-' || g, 'user', $2, $3, 'file-' || g || '.txt', 'Bulk ' || g, 'Acceptance #3730', 'text/plain', 10,
		       'acc3730/' || $1 || $5 || '-' || g, 'mcp://user/' || $2 || '/' || $3 || '/file-' || g || '.txt', ARRAY[]::text[], $2, '', now()
		  FROM generate_series(1, $4::int) g`, f.prefix, f.scopeID, path, n, sub); err != nil {
		t.Fatalf("adding %d files to %s: %v", n, path, err)
	}
}

// keep leaves n of the added files.
func (f large3730) keep(t *testing.T, n int) {
	t.Helper()
	if _, err := devDB(t).ExecContext(t.Context(), `DELETE FROM resources WHERE id LIKE $1 AND id NOT IN (SELECT id FROM resources WHERE id LIKE $1 ORDER BY id LIMIT $2)`,
		f.prefix+"%", n); err != nil {
		t.Fatalf("keeping %d of the files: %v", n, err)
	}
}

// in is how many of the added files are in a folder and beneath it.
func (f large3730) in(t *testing.T, path string) (n int) {
	t.Helper()
	if err := devDB(t).QueryRowContext(t.Context(), `SELECT count(*) FROM resources WHERE id LIKE $1 AND (path = $2 OR path LIKE $2 || '/%')`,
		f.prefix+"%", path).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// refused moves the folder, as a plan and in earnest, and answers the refusal.
func (f large3730) refused(t *testing.T, to string) string {
	t.Helper()
	var said string
	for _, dry := range []bool{true, false} {
		res, text, err := f.c.callRaw("manage_resource", f.movesTo(f.scope, f.scopeID, to, map[string]any{"dry_run": dry}))
		if err != nil || !res.IsError || !strings.Contains(text, "one move carries up to 20000. Nothing was moved.") {
			t.Fatalf("moving the folder (dry_run %v) answers %s (%v)", dry, text, err)
		}
		said = text
	}
	return said
}

// portal asks the route of the Resources page to move from to to.
func (f large3730) portal(t *testing.T, from, to string, more map[string]any, want int) map[string]any {
	t.Helper()
	body := map[string]any{"scope": f.scope, "scope_id": f.scopeID, "from": from, "to": to}
	for k, v := range more {
		body[k] = v
	}
	status, out := f.c.rest(http.MethodPost, move3570, jsonBody(t, body))
	if status != want {
		t.Fatalf("the portal's move of %s answers %d, want %d: %v", from, status, want, out)
	}
	return out
}

// TestIssue3730_TheFoldersInItAreNamedAndEachMoves: over the limit with three
// folders inside. The refusal names the three with their counts, to the agent
// and to the page, and each of them moves by itself.
func TestIssue3730_TheFoldersInItAreNamedAndEachMoves(t *testing.T) {
	f := newLarge3730(t)
	inside := map[string]int{"drawings": 12_000, "maps": 8_000, "photos": 1}
	for sub, n := range inside {
		f.fill(t, sub, n)
	}
	to := f.path + "-kept"
	said := f.refused(t, to)
	for _, want := range []string{
		"has 20002 files", "drawings (12000 files), maps (8000 files), photos (1 file)", "1 file is in none of them", "up to 500 in one call",
	} {
		if !strings.Contains(said, want) {
			t.Errorf("the refusal does not say %q: %s", want, said)
		}
	}

	large := asMap(f.portal(t, f.path, to, map[string]any{"dry_run": true}, http.StatusConflict)["too_large"])
	if number2588(large["files"]) != 20_002 || number2588(large["limit"]) != limit3730 || number2588(large["direct"]) != 1 || number2588(large["at_once"]) != 500 {
		t.Errorf("the page is told %v", large)
	}
	folders := asList(large["folders"])
	if len(folders) != len(inside) || large["more_folders"] != nil {
		t.Errorf("the page is told of the folders %v", large)
	}
	for _, one := range folders {
		sub := strings.TrimPrefix(asString(one["path"]), f.path+"/")
		if inside[sub] == 0 || number2588(one["files"]) != inside[sub] {
			t.Errorf("the page is told of the folder %v", one)
		}
	}

	for sub, n := range inside {
		out := f.c.call("manage_resource", map[string]any{
			"action": "move", "folder": f.address() + sub + "/", "scope": f.scope, "scope_id": f.scopeID, "path": to + "/" + sub,
		})
		if number2588(out["files"]) != n || f.in(t, to+"/"+sub) != n {
			t.Errorf("moving %s by itself answers %v; %d files are there", sub, out["files"], f.in(t, to+"/"+sub))
		}
	}
	if left := f.in(t, f.path); left != 0 {
		t.Errorf("%d files stayed", left)
	}
}

// pages3730 moves the files directly in a folder by reference, five pages at a
// time: a draft runs for a minute at most, and a page of 100 takes one second
// on a machine at rest and six on a busy one.
const pages3730 = `
def main():
    """Moves the files of a folder that is too large to move whole."""
    moved = 0
    for _ in range(5):
        page = platform.call("manage_resource", {"action": "list", "scope": %q, "scope_id": %q, "path": %q})["resources"]
        if not page:
            break
        done = platform.call("manage_resource", {
            "action": "move", "references": [f["reference"] for f in page], "scope": %q, "scope_id": %q, "path": %q,
        })
        moved += len(done["applied"])
        if not done["applied"]:
            break
    print("moved:%%d." %% moved)
`

// TestIssue3730_WithNoFolderInsideTheFilesMoveByReference: over the limit with
// every file directly in the folder. The refusal gives the way by reference,
// and a script that follows it moves every file. The script gets 1,200 of the
// files: each of its pages is the same work, and all of them take minutes.
func TestIssue3730_WithNoFolderInsideTheFilesMoveByReference(t *testing.T) {
	f := newLarge3730(t)
	f.fill(t, "", limit3730)
	to := f.path + "-kept"
	said := f.refused(t, to)
	if !strings.Contains(said, "It has no folders in it: list the folder and move the files it lists by reference, up to 500 in one call") {
		t.Errorf("the refusal does not give the way by reference: %s", said)
	}
	if large := asMap(f.portal(t, f.path, to, map[string]any{"dry_run": true}, http.StatusConflict)["too_large"]); number2588(large["direct"]) != limit3730+1 || len(asAnyList(large["folders"])) != 0 {
		t.Errorf("the page is told %v", large)
	}

	const paged = 1200
	f.keep(t, paged)
	source := fmt.Sprintf(pages3730, f.scope, f.scopeID, f.path, f.scope, f.scopeID, to)
	for run := 1; f.in(t, f.path) > 0; run++ {
		before := f.in(t, f.path)
		out := f.c.call("manage_script", map[string]any{
			"command": "run_draft", "name": "acc-3730-" + unique1579(), "source": source, "allow_writes": true,
		})
		if left := f.in(t, f.path); out["status"] != "succeeded" || left >= before {
			t.Fatalf("run %d of the script left %d of %d files: %v %v", run, left, before, out["status"], out["error"])
		}
	}
	if there := f.in(t, to); there != paged {
		t.Errorf("%d of %d files arrived", there, paged)
	}
	if out := f.c.call("manage_resource", map[string]any{"action": "list", "scope": f.scope, "scope_id": f.scopeID, "path": f.path}); number2588(out["total"]) != 0 {
		t.Errorf("the folder still lists %v files", out["total"])
	}
}

// TestIssue3730_AtTheLimitItMovesInOneCall: a folder of 20,000 files moves
// whole.
func TestIssue3730_AtTheLimitItMovesInOneCall(t *testing.T) {
	f := newLarge3730(t)
	f.fill(t, "", limit3730-1)
	to := f.path + "-kept"
	if out := f.c.call("manage_resource", f.movesTo(f.scope, f.scopeID, to, nil)); number2588(out["files"]) != limit3730 {
		t.Errorf("the answer counts %v files", out["files"])
	}
	if left, there := f.in(t, f.path), f.in(t, to); left != 0 || there != limit3730-1 {
		t.Errorf("%d files stayed and %d arrived", left, there)
	}
}

// TestIssue3730_ThePortalMovesAFolderOfMoreThan500: the plan the page asks for
// first, and the move.
func TestIssue3730_ThePortalMovesAFolderOfMoreThan500(t *testing.T) {
	f := newLarge3730(t)
	f.fill(t, "", 500)
	to := f.path + "-kept"
	for _, more := range []map[string]any{{"dry_run": true}, nil} {
		if out := f.portal(t, f.path, to, more, http.StatusOK); number2588(out["files"]) != 501 {
			t.Errorf("the portal's move with %v counts %v files", more, out["files"])
		}
	}
	if there := f.in(t, to); there != 500 {
		t.Errorf("%d of the 500 files arrived", there)
	}
}
