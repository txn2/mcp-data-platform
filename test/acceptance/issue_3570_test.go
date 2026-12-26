//go:build integration

package acceptance

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Issue #3570: a folder moves to another library in one step or not at all.
// Everything in it goes, empty folders included, each file keeping its id and
// answering at its new address and its old one; one name taken refuses the
// whole move; a folder a site serves is moved only once the caller passes back
// the confirm value of the plan; and a person the new library does not admit is
// answered at the old address as for a file that never existed.
//
// Wire forms: manage_resource move takes folder, scope, scope_id, path and
// confirm as strings and dry_run as a boolean, one form each, sent as literal
// tools/call params. POST /api/v1/resources/folders/move, which the Resources
// page calls, takes a JSON object of scope, scope_id, from, to, to_scope,
// to_scope_id and confirm strings and a dry_run boolean.
//
// The folder menu's Move to, its library list, both themes and the phone width
// are the vitest cases of ui/src/pages/resources/browser/MoveFolderDialog.test.tsx.

const move3570 = "/api/v1/resources/folders/move"

// folder3570 files a folder of three files in two folders, with an empty
// folder beside them, and answers its path and each file's id and address by
// name.
type folder3570 struct {
	scope, scopeID, path string
	id, uri              map[string]string
}

var files3570 = map[string]string{"guide.md": "", "sizes.csv": "/data", "colors.txt": "/data"}

func newFolder3570(t *testing.T, c *client, where map[string]any) folder3570 {
	t.Helper()
	f := folder3570{path: "acceptance-3570/" + unique1579() + "/guide", id: map[string]string{}, uri: map[string]string{}}
	for name, sub := range files3570 {
		args := map[string]any{
			"action": "create", "path": f.path + sub, "filename": name, "display_name": "Acceptance 3570 " + name,
			"description": "A file of a folder that moves (#3570).", "content": "size,units\n1,10\n2,20\n", "content_type": "text/csv",
			"tags": []string{"acc-3570"},
		}
		for k, v := range where {
			args[k] = v
		}
		out := c.call("manage_resource", args)
		f.id[name], f.uri[name] = asString(out["resource_id"]), asString(out["uri"])
	}
	row := f.row(t, c, "guide.md")
	f.scope, f.scopeID = asString(row["scope"]), asString(row["scope_id"])
	status, out := c.rest(http.MethodPost, "/api/v1/resources/folders", jsonBody(t, map[string]any{"scope": f.scope, "scope_id": f.scopeID, "path": f.path + "/empty"}))
	if !succeeded(status) {
		t.Fatalf("making the empty folder: %d %v", status, out)
	}
	t.Cleanup(func() {
		admin := connect(t)
		for _, id := range f.id {
			_, _ = admin.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody)
		}
	})
	return f
}

// row is a file of the folder as the portal reads it by id.
func (f folder3570) row(t *testing.T, c *client, name string) map[string]any {
	t.Helper()
	status, row := c.rest(http.MethodGet, "/api/v1/resources/"+f.id[name], http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading %s: %d %v", name, status, row)
	}
	return row
}

// address is the folder as manage_resource takes it.
func (f folder3570) address() string {
	if f.scope == "global" {
		return "mcp://global/" + f.path + "/"
	}
	return "mcp://" + f.scope + "/" + f.scopeID + "/" + f.path + "/"
}

// movesTo is the arguments of a move of the folder.
func (f folder3570) movesTo(scope, scopeID, path string, more map[string]any) map[string]any {
	args := map[string]any{"action": "move", "folder": f.address(), "scope": scope, "path": path}
	if scopeID != "" {
		args["scope_id"] = scopeID
	}
	for k, v := range more {
		args[k] = v
	}
	return args
}

// stays fails when any file of the folder is not where it was filed.
func (f folder3570) stays(t *testing.T, c *client) {
	t.Helper()
	for name := range files3570 {
		if row := f.row(t, c, name); row["uri"] != f.uri[name] {
			t.Errorf("a refused move left %s at %v, not %s", name, row["uri"], f.uri[name])
		}
	}
}

// at3570 is what resources/read, manage_resource get and fetch answer at an
// address, with the address taken out.
func at3570(t *testing.T, c *client, uri string) (id string, answers []string) {
	t.Helper()
	res, err := c.session.ReadResource(c.ctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		answers = append(answers, err.Error())
	} else {
		answers = append(answers, res.Contents[0].Text)
	}
	got := c.call("manage_resource", map[string]any{"action": "get", "reference": uri})
	id = asString(asMap(got["resource"])["resource_id"])
	_, text, err := c.callRaw("fetch", map[string]any{"reference": uri, "purpose": "Reading a moved file at an address (acceptance 3570)."})
	if err != nil {
		t.Fatal(err)
	}
	answers = append(answers, asJSON(got), text)
	for i := range answers {
		answers[i] = strings.ReplaceAll(strings.ReplaceAll(answers[i], uri, "<address>"), url.QueryEscape(uri), "<address>")
	}
	return id, answers
}

// folders3570 is the folders a library lists beneath a path.
func folders3570(t *testing.T, c *client, scope, scopeID, path string) []string {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/resources/facets?scope="+scope+"&scope_id="+url.QueryEscape(scopeID)+"&parent="+url.QueryEscape(path), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing the folders of %s: %d %v", path, status, out)
	}
	found := []string{}
	for _, f := range asList2955(out["folders"]) {
		found = append(found, asString(f["path"]))
	}
	slices.Sort(found)
	return found
}

// TestIssue3570_AFolderMovesToEveryLibrary: from a person's library to a
// persona's, a project's and Global, over the tool and over the route the page
// calls, each file with the id, tags and versions it had, at both addresses.
func TestIssue3570_AFolderMovesToEveryLibrary(t *testing.T) {
	c := connect(t)
	project := project2892(t, c, "Brand", "")
	for name, target := range map[string]struct {
		scope, scopeID string
		page           bool
	}{
		"persona": {scope: "persona", scopeID: personaLibrary3191},
		"project": {scope: "project", scopeID: project, page: true},
		"global":  {scope: "global"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFolder3570(t, c, nil)
			c.call("manage_resource", map[string]any{"action": "replace_content", "reference": "mcp:resource:" + f.id["guide.md"], "content": "size,units\n3,30\n", "content_type": "text/csv"})
			to := f.path + "-moved"

			plan := c.call("manage_resource", f.movesTo(target.scope, target.scopeID, to, map[string]any{"dry_run": true}))
			if plan["files"] != float64(3) || plan["folders"] != float64(3) || plan["conflict_count"] != float64(0) || asInt(plan["size_bytes"]) == 0 {
				t.Errorf("the plan counts %v files, %v folders, %v taken: %v", plan["files"], plan["folders"], plan["conflict_count"], plan)
			}
			if now, after := asString(plan["readers_now"]), asString(plan["readers_after"]); !strings.Contains(now, "only you") || now == after || after == "" {
				t.Errorf("the plan says %q can read it now and %q after", now, after)
			}
			f.stays(t, c)

			moved := map[string]any{}
			if target.page {
				var status int
				status, moved = c.rest(http.MethodPost, move3570, jsonBody(t, map[string]any{
					"scope": f.scope, "scope_id": f.scopeID, "from": f.path, "to": to, "to_scope": target.scope, "to_scope_id": target.scopeID,
				}))
				if status != http.StatusOK {
					t.Fatalf("the page's move: %d %v", status, moved)
				}
			} else {
				moved = c.call("manage_resource", f.movesTo(target.scope, target.scopeID, to, nil))
			}
			if n := len(asList2955(moved["moved"])); n != 3 {
				t.Errorf("the answer lists %d moved files", n)
			}

			for file, sub := range files3570 {
				row := f.row(t, c, file)
				if row["scope"] != target.scope || row["path"] != to+sub || !strings.Contains(asJSON(row["tags"]), "acc-3570") {
					t.Errorf("%s is filed as %v", file, row)
				}
				for _, uri := range []string{f.uri[file], asString(row["uri"])} {
					if id, answers := at3570(t, c, uri); id != f.id[file] {
						t.Errorf("%s answers %q, not the file: %v", uri, id, answers)
					}
				}
			}
			if status, versions := c.rest(http.MethodGet, "/api/v1/resources/"+f.id["guide.md"]+"/versions", http.NoBody); status != http.StatusOK || strings.Count(asJSON(versions), `"version":`) < 2 {
				t.Errorf("the moved file's versions: %d %v", status, versions)
			}
			if got := folders3570(t, c, target.scope, target.scopeID, to); !slices.Equal(got, []string{to, to + "/data", to + "/empty"}) {
				t.Errorf("the target holds the folders %v", got)
			}
			if got := folders3570(t, c, f.scope, f.scopeID, f.path); len(got) != 0 {
				t.Errorf("the old folder still holds %v", got)
			}
		})
	}
}

// TestIssue3570_APageAndATableFollow: a page that refers to a moved file
// still shows it, and a table registered over one still answers queries.
func TestIssue3570_APageAndATableFollow(t *testing.T) {
	c := connect(t)
	f := newFolder3570(t, c, nil)
	ref := "mcp:resource:" + f.id["sizes.csv"]
	page := c.call("save_asset", map[string]any{
		"name": "acceptance-3570-" + unique1579(), "content_type": "text/html", "description": "Acceptance #3570: a page naming a file.",
		"content": `<!doctype html><html><body><a href="` + f.uri["sizes.csv"] + `" download>sizes</a></body></html>`, "references": []string{f.uri["sizes.csv"]},
	})
	asset := asString(page["asset_id"])
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": asset})
	})
	table := c.call("manage_table", map[string]any{
		"action": "register", "reference": ref, "connection": scratchResourceConnection, "table_name": "acc3570_" + unique1579(),
	})
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_table", map[string]any{"action": "unregister", "registration_id": table["registration_id"]})
	})
	total := func() string {
		return asJSON(c.call("trino_query", map[string]any{
			"connection": scratchResourceConnection, "sql": "SELECT count(*) AS n FROM " + asString(table["query_table"]),
			"purpose": "Acceptance #3570: the table over a file, before and after its folder moves.",
		})["rows"])
	}
	shown := func() string {
		status, content := c.restText("/api/v1/portal/assets/" + asset + "/content")
		if status != http.StatusOK || !strings.Contains(content, "/portal/refs/"+asset+"/") {
			t.Fatalf("the page's content: %d %s", status, content)
		}
		path := content[strings.Index(content, "/portal/refs/"):]
		path = path[:strings.IndexAny(path, `"'`)]
		status, body := c.restText(path)
		if status != http.StatusOK {
			t.Errorf("the page's file answers %d", status)
		}
		return body
	}
	rows, body := total(), shown()
	c.call("manage_resource", f.movesTo("persona", personaLibrary3191, f.path, nil))
	if got := total(); got != rows {
		t.Errorf("the table answered %s before the move and %s after", rows, got)
	}
	if got := shown(); got != body || !strings.Contains(got, "size,units") {
		t.Errorf("the page showed %q before the move and %q after", body, got)
	}
}

// TestIssue3570_OneNameTakenRefusesTheWholeMove: the refusal names the file,
// and nothing moves; a dry run answers the same names.
func TestIssue3570_OneNameTakenRefusesTheWholeMove(t *testing.T) {
	c := connect(t)
	f := newFolder3570(t, c, nil)
	taken := c.call("manage_resource", map[string]any{
		"action": "create", "scope": "global", "path": f.path + "/data", "filename": "colors.txt", "display_name": "The colors already there",
		"description": "In the way (#3570).", "content": "red", "content_type": "text/plain",
	})
	t.Cleanup(func() {
		_, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": taken["reference"]})
	})
	plan := c.call("manage_resource", f.movesTo("global", "", f.path, map[string]any{"dry_run": true}))
	if !strings.Contains(asJSON(plan["conflicts"]), "The colors already there") {
		t.Errorf("the plan names as taken: %v", plan["conflicts"])
	}
	if text := refusal3567(t, c, "manage_resource", f.movesTo("global", "", f.path, nil)); !strings.Contains(text, "The colors already there") || !strings.Contains(text, "nothing was moved. Move or rename what is there") {
		t.Errorf("the refusal does not name the file: %s", text)
	}
	status, out := c.rest(http.MethodPost, move3570, jsonBody(t, map[string]any{
		"scope": f.scope, "scope_id": f.scopeID, "from": f.path, "to": f.path, "to_scope": "global",
	}))
	if status != http.StatusConflict || len(asList2955(asMap(out["plan"])["conflicts"])) == 0 {
		t.Errorf("the page's refusal: %d %v", status, out)
	}
	f.stays(t, c)
}

// TestIssue3570_BothRightsAreNeeded: someone who reads the source and may not
// remove from it, and someone who may not write to the target, are refused by
// the tool and by the route, and nothing moves.
func TestIssue3570_BothRightsAreNeeded(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	admin := connect(t)
	global := newFolder3570(t, admin, map[string]any{"scope": "global"})
	mine := newFolder3570(t, owner, nil)
	project := project2892(t, owner, "Theirs", "")
	role3567(owner, project, "viewer")
	theirs := newFolder3570(t, owner, map[string]any{"scope": "project", "scope_id": project})

	for name, tc := range map[string]struct {
		who            *client
		f              folder3570
		scope, scopeID string
	}{
		"a reader of Global":          {owner, global, "user", mine.scopeID},
		"a Viewer of a project":       {peer, theirs, "user", ""},
		"a target they cannot write":  {owner, mine, "global", ""},
		"a persona they do not write": {owner, mine, "persona", "finance-executive"},
	} {
		text := refusal3567(t, tc.who, "manage_resource", tc.f.movesTo(tc.scope, tc.scopeID, tc.f.path+"-x", nil))
		if strings.Contains(text, "confirm") {
			t.Errorf("%s was refused for another reason: %s", name, text)
		}
		toID := tc.scopeID
		if toID == "" && tc.scope == "user" {
			toID = asString(newFolder3570(t, tc.who, nil).scopeID)
		}
		for _, dry := range []bool{true, false} {
			status, out := tc.who.rest(http.MethodPost, move3570, jsonBody(t, map[string]any{
				"scope": tc.f.scope, "scope_id": tc.f.scopeID, "from": tc.f.path, "to": tc.f.path + "-x", "to_scope": tc.scope, "to_scope_id": toID, "dry_run": dry,
			}))
			if status != http.StatusForbidden {
				t.Errorf("%s, dry run %v: the route answered %d %v", name, dry, status, out)
			}
		}
		tc.f.stays(t, admin)
	}
}

// TestIssue3570_ASiteServingTheFolderIsNamedFirst: the first call names the
// site and moves nothing, the confirmed one moves, and a caller who cannot open
// the site is told of one and not which.
func TestIssue3570_ASiteServingTheFolderIsNamedFirst(t *testing.T) {
	owner, peer := connectAs(t, keyOwner2604), connectAs(t, keyPeer2604)
	project := project2892(t, owner, "Site folder", "")
	role3567(owner, project, "member")
	f := newFolder3570(t, owner, map[string]any{"scope": "project", "scope_id": project})
	s := newSite2604(t, keyOwner2604, "acc3570-")
	owner.call("manage_site", map[string]any{"command": "update", "site": s.name, "media": []map[string]any{
		{"prefix": "/files/", "scope": "project", "scope_id": project, "folder": f.path + "/data"},
	}})

	args := f.movesTo("project", project, f.path+"-moved", nil)
	if text := refusal3567(t, peer, "manage_resource", args); strings.Contains(text, s.name) || !strings.Contains(text, "1 site you do not have access to") {
		t.Errorf("someone who cannot open the site is told: %s", text)
	}
	if text := refusal3567(t, owner, "manage_resource", args); !strings.Contains(text, s.name) {
		t.Errorf("the refusal does not name the site: %s", text)
	}
	f.stays(t, owner)
	args["confirm"] = "not-the-value"
	refusal3567(t, owner, "manage_resource", args)
	f.stays(t, owner)

	delete(args, "confirm")
	args["dry_run"] = true
	plan := owner.call("manage_resource", args)
	if !strings.Contains(asJSON(plan["sites"]), s.name) || asString(plan["confirm"]) == "" {
		t.Fatalf("the plan names no site: %v", plan)
	}
	delete(args, "dry_run")
	args["confirm"] = plan["confirm"]
	owner.call("manage_resource", args)
	if row := f.row(t, owner, "sizes.csv"); row["path"] != f.path+"-moved/data" {
		t.Errorf("the confirmed move left the file at %v", row["path"])
	}
	site := owner.call("manage_site", map[string]any{"command": "get", "site": s.name})
	if !strings.Contains(asJSON(site), f.path+"/data") {
		t.Errorf("the site's mount was rewritten: %v", site["media"])
	}
}

// TestIssue3570_ALostReaderIsAnsweredAsForNoFile: someone who read the folder
// in Global and is not admitted where it went is answered at its old address,
// its new one and its id as for a file that never existed.
func TestIssue3570_ALostReaderIsAnsweredAsForNoFile(t *testing.T) {
	admin, peer := connect(t), connectAs(t, devPeerAPIKey)
	f := newFolder3570(t, admin, map[string]any{"scope": "global"})
	if id, answers := at3570(t, peer, f.uri["guide.md"]); id != f.id["guide.md"] {
		t.Fatalf("before the move the peer is answered %v", answers)
	}
	admin.call("manage_resource", f.movesTo("persona", "finance-executive", f.path, nil))
	_, none := at3570(t, peer, "mcp://global/"+f.path+"/never.md")
	for _, uri := range []string{f.uri["guide.md"], "mcp://persona/finance-executive/" + f.path + "/guide.md"} {
		id, got := at3570(t, peer, uri)
		if id != "" || !slices.Equal(got, none) {
			t.Errorf("%s answers the lost reader\n%v\nand a missing file\n%v", uri, got, none)
		}
	}
	gone, body := peer.restText("/api/v1/resources/" + f.id["guide.md"])
	absent, missing := peer.restText("/api/v1/resources/res_3570_never")
	if gone != absent || body != missing {
		t.Errorf("by id: %d %s, and a missing file %d %s", gone, body, absent, missing)
	}
}

// TestIssue3570_AnOldUploadLinkStaysWithTheOldFolder: a link that replaces
// files of the folder does not reach the ones that moved away.
func TestIssue3570_AnOldUploadLinkStaysWithTheOldFolder(t *testing.T) {
	c := connect(t)
	f := newFolder3570(t, c, nil)
	link := asString(link2639(t, c, f.path+"/data", "", "text/csv", 100, map[string]any{"max_files": 5, "if_exists": "replace"})["upload_url"])
	c.call("manage_resource", f.movesTo("persona", personaLibrary3191, f.path, nil))
	before := asJSON(f.row(t, c, "sizes.csv"))
	status, out := put2639(t, link+"/sizes.csv", bytes.NewReader([]byte("late")), 4)
	if succeeded(status) {
		late := asString(out["resource_id"])
		if late == "" {
			late = asString(out["id"])
		}
		t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+late, http.NoBody) })
		if late == f.id["sizes.csv"] {
			t.Error("the old folder's link wrote to the moved file")
		}
	}
	if after := asJSON(f.row(t, c, "sizes.csv")); after != before {
		t.Errorf("the old folder's link changed the moved file:\n%s\n%s", before, after)
	}
}

// TestIssue3570_TheAuditNamesBothLibraries: one row says which folder went
// from where to where, and how many files.
func TestIssue3570_TheAuditNamesBothLibraries(t *testing.T) {
	c := connect(t)
	f := newFolder3570(t, c, nil)
	c.call("manage_resource", f.movesTo("persona", personaLibrary3191, f.path+"-kept", nil))
	db := devDB(t)
	waitFor(t, "an audit row of the folder move", func() (bool, string) {
		var from, fromID, to, toID, files, user string
		err := db.QueryRowContext(t.Context(), `SELECT parameters->>'from_scope', parameters->>'from_scope_id', parameters->>'to_scope',
			parameters->>'to_scope_id', parameters->>'files', coalesce(user_email, '') FROM audit_logs
			WHERE tool_name = 'resource_folder_move' AND parameters->>'from_path' = $1 AND parameters->>'to_path' = $2`,
			f.path, f.path+"-kept").Scan(&from, &fromID, &to, &toID, &files, &user)
		if err != nil {
			return false, err.Error()
		}
		got := strings.Join([]string{from, fromID, to, toID, files}, " ")
		return got == strings.Join([]string{"user", f.scopeID, "persona", personaLibrary3191, "3"}, " ") && user != "", got + " " + user
	})
}

// TestIssue3570_FiveThousandFiles: a folder of 5,000 files moves within one
// request, every one of them, and each old address answers.
func TestIssue3570_FiveThousandFiles(t *testing.T) {
	const files = 5000
	c := connect(t)
	f := newFolder3570(t, c, nil)
	db := devDB(t)
	prefix := "acc3570-" + unique1579() + "-"
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := devDB(t).ExecContext(ctx, `DELETE FROM resources WHERE id LIKE $1`, prefix+"%"); err != nil {
			t.Logf("removing the seeded files: %v", err)
		}
	})
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes,
		                       s3_key, uri, tags, uploader_sub, content_text, content_indexed_at)
		SELECT $1 || g, 'user', $2, $3 || '/bulk/' || (g % 12), 'file-' || g || '.bin', 'Bulk ' || g, 'Acceptance #3570',
		       'application/octet-stream', 10, 'acc3570/' || $1 || g, 'mcp://user/' || $2 || '/' || $3 || '/bulk/' || (g % 12) || '/file-' || g || '.bin',
		       ARRAY[]::text[], $2, '', now()
		  FROM generate_series(1, $4::int) g`, prefix, f.scopeID, f.path, files); err != nil {
		t.Fatalf("seeding %d files: %v", files, err)
	}
	out := c.call("manage_resource", f.movesTo("persona", personaLibrary3191, f.path, nil))
	if out["files"] != float64(files+3) {
		t.Errorf("the answer counts %v files", out["files"])
	}
	var left, there, kept int
	if err := db.QueryRowContext(t.Context(), `SELECT
		count(*) FILTER (WHERE scope = 'user'), count(*) FILTER (WHERE scope = 'persona' AND scope_id = $2),
		(SELECT count(*) FROM resource_uri_aliases WHERE resource_id LIKE $1)
		FROM resources WHERE id LIKE $1`, prefix+"%", personaLibrary3191).Scan(&left, &there, &kept); err != nil {
		t.Fatal(err)
	}
	if left != 0 || there != files || kept != files {
		t.Errorf("%d files stayed, %d moved and %d old addresses are kept, of %d", left, there, kept, files)
	}
	old := fmt.Sprintf("mcp://user/%s/%s/bulk/5/file-5.bin", f.scopeID, f.path)
	got := c.call("manage_resource", map[string]any{"action": "get", "reference": old})
	if id := asString(asMap(got["resource"])["resource_id"]); id != prefix+"5" {
		t.Errorf("an old address answers %v", got)
	}
}
