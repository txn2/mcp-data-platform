//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3637: a file can be at the top level of a library, wherever a
// file can be in a folder. It is uploaded, created, copied, moved, extracted,
// linked to and restored there, its address has no empty part, and the rights
// there are those of the library: a person with rights on one folder has none.
//
// The upload window itself is held to its criteria by the browser suite
// resource-upload, against this same server.
//
// Wire forms: POST /api/v1/resources is multipart/form-data with string fields
// and the file last; path is left out, empty or "/". PATCH takes a JSON object
// whose path is a string, "" for the top level. The bulk route takes a JSON
// object of strings and a list of ids. manage_resource takes strings, sent as
// literal tools/call params: path is left out or "/", and filenames is a list.

// post3637 uploads a file as the portal does, path only when it is not nil.
func post3637(t *testing.T, c *client, scope, scopeID string, path *string, name, body string) (int, map[string]any) {
	t.Helper()
	form := new(bytes.Buffer)
	w := multipart.NewWriter(form)
	fields := map[string]string{"scope": scope, "scope_id": scopeID, "display_name": name, "description": "Acceptance #3637."}
	if path != nil {
		fields["path"] = *path
	}
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	part, _ := w.CreateFormFile("file", name)
	_, _ = part.Write([]byte(body))
	_ = w.Close()
	req, _ := http.NewRequestWithContext(c.ctx, http.MethodPost, c.base+"/api/v1/resources", form)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("uploading: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	if id := asString(out["id"]); id != "" {
		t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	}
	return res.StatusCode, out
}

// project3637 is an empty project and the address its library starts with.
func project3637(t *testing.T, c *client) (id, address string) {
	t.Helper()
	id = project2892(t, c, "Top level 3637 "+unique1579(), "")
	return id, "mcp://project/" + id + "/"
}

// opens3637 reads the file at an address by the tool and by the portal's
// content route.
func opens3637(t *testing.T, c *client, id, uri, body string) {
	t.Helper()
	if got := c.call("manage_resource", map[string]any{"action": "get", "reference": uri}); got["found"] != true || asString(asMap(got["resource"])["resource_id"]) != id && asString(got["resource_id"]) != id {
		t.Errorf("nothing is found at %s: %s", uri, asJSON(got))
	}
	if status, said := c.restText("/api/v1/resources/" + id + "/content"); status != http.StatusOK || said != body {
		t.Errorf("%s opens with %d and %q", uri, status, said)
	}
}

// top3637 is the ids at the top level of a project's library.
func top3637(t *testing.T, c *client, project string) string {
	t.Helper()
	return ids3349(t, c.got(files3349+"/list?per_page=200&direct=true&sort=name&library="+url.QueryEscape("project:"+project)))
}

func TestIssue3637_FilesAreUploadedToTheTopLevel(t *testing.T) {
	c := connect(t)
	project, address := project3637(t, c)
	empty, slash := "", "/"
	ids := map[string]string{}
	for name, path := range map[string]*string{"left-out.txt": nil, "empty.txt": &empty, "slash.txt": &slash} {
		status, out := post3637(t, c, "project", project, path, name, name)
		if status != http.StatusCreated || out["path"] != "" || out["uri"] != address+name {
			t.Fatalf("%s: %d %s", name, status, asJSON(out))
		}
		ids[name] = asString(out["id"])
		opens3637(t, c, ids[name], address+name, name)
	}
	if got := strings.Fields(top3637(t, c, project)); len(got) != 3 {
		t.Errorf("the top level lists %v", got)
	}
	if folders := asList(c.got(files3349 + "/folders?library=" + url.QueryEscape("project:"+project))["items"]); len(folders) != 0 {
		t.Errorf("a folder was made: %v", folders)
	}
	// Two files of one name are handled as they are in a folder.
	inFolder := "one"
	post3637(t, c, "project", project, &inFolder, "empty.txt", "in a folder")
	again, _ := post3637(t, c, "project", project, &inFolder, "empty.txt", "again")
	if top, out := post3637(t, c, "project", project, nil, "empty.txt", "again"); top != again || top < http.StatusBadRequest {
		t.Errorf("a second empty.txt answers %d at the top level and %d in a folder: %v", top, again, out)
	}
}

func TestIssue3637_AFileMovesToTheTopLevelAndBack(t *testing.T) {
	c := connect(t)
	project, address := project3637(t, c)
	folder := "plans/2026"
	_, out := post3637(t, c, "project", project, &folder, "route.txt", "the route")
	id := asString(out["id"])
	byTool := func(path string) {
		c.call("manage_resource", map[string]any{"action": "move", "reference": "mcp:resource:" + id, "path": path})
	}
	byPortal := func(path string) {
		change3349(t, c, http.MethodPatch, "/api/v1/resources/"+id, map[string]any{"path": path}, http.StatusOK)
	}
	inBulk := func(path string) {
		done := change3349(t, c, http.MethodPost, files3349+"/bulk", map[string]any{
			"ids": []string{id}, "action": "move", "args": map[string]any{"library": "project:" + project, "path": path},
		}, http.StatusOK)
		if applied, _ := done["applied"].([]any); len(applied) != 1 {
			t.Fatalf("the portal's move to %q: %s", path, asJSON(done))
		}
	}
	for i, step := range []struct {
		name string
		move func(string)
		to   string
		uri  string
	}{
		{"the tool, up", byTool, "/", "route.txt"},
		{"the tool, back", byTool, folder, folder + "/route.txt"},
		{"the details page, up", byPortal, "", "route.txt"},
		{"the details page, back", byPortal, folder, folder + "/route.txt"},
		{"several at once, up", inBulk, "", "route.txt"},
		{"several at once, back", inBulk, folder, folder + "/route.txt"},
	} {
		step.move(step.to)
		_, row := c.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody)
		if row["uri"] != address+step.uri || row["path"] != strings.Trim(step.to, "/") {
			t.Fatalf("%s: the file is at %v", step.name, row["uri"])
		}
		opens3637(t, c, id, address+step.uri, "the route")
		if at := top3637(t, c, project); (at == id) != (i%2 == 0) {
			t.Errorf("%s: the top level lists %q", step.name, at)
		}
	}
	// A move that names only a library keeps the folder.
	c.call("manage_resource", map[string]any{"action": "move", "reference": "mcp:resource:" + id, "scope": "project", "scope_id": project})
	if _, row := c.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody); row["path"] != folder {
		t.Errorf("a move naming only the library left the folder: %v", row["path"])
	}
}

func TestIssue3637_TheToolReachesTheTopLevel(t *testing.T) {
	c := connect(t)
	project, address := project3637(t, c)
	at := func(more map[string]any) map[string]any {
		args := map[string]any{"scope": "project", "scope_id": project}
		for k, v := range more {
			args[k] = v
		}
		return args
	}
	made := c.call("manage_resource", at(map[string]any{
		"action": "create", "filename": "report.txt", "display_name": "Report", "description": "Acceptance #3637.", "content": "one", "content_type": "text/plain",
	}))
	id := asString(made["resource_id"])
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	if made["uri"] != address+"report.txt" || made["path"] != "" {
		t.Fatalf("a create without path: %s", asJSON(made))
	}
	opens3637(t, c, id, address+"report.txt", "one")
	if got := c.call("manage_resource", at(map[string]any{"action": "get", "filename": "report.txt"})); got["found"] != true {
		t.Errorf("the file is not found by its name at the top level: %s", asJSON(got))
	}

	// A create that replaces finds the same file.
	c.call("manage_resource", at(map[string]any{
		"action": "create", "filename": "report.txt", "display_name": "Report", "description": "Acceptance #3637.", "content": "two", "content_type": "text/plain", "if_exists": "replace",
	}))
	opens3637(t, c, id, address+"report.txt", "two")

	// Copies, by one reference and by filenames of the top level.
	copied := c.call("manage_resource", at(map[string]any{"action": "copy", "reference": "mcp:resource:" + id, "filename": "copy.txt"}))
	if copied["uri"] != address+"copy.txt" {
		t.Errorf("a copy without path: %s", asJSON(copied))
	}
	many := c.call("manage_resource", at(map[string]any{"action": "copy", "folder": address, "filenames": []string{"report.txt", "copy.txt"}, "path": "kept"}))
	if len(asList(many["applied"])) != 2 {
		t.Errorf("the files of the top level named by filename: %s", asJSON(many))
	}

	// An archive unpacks there when it is said, and is refused when it is not.
	zipped := issue1879Store(t, c, "top-"+unique1579()+".zip", issue1879Zip(t, issue1879Entry{name: "a.txt", body: "a"}, issue1879Entry{name: "in/b.txt", body: "b"}))
	out := asJSON(c.call("manage_resource", at(map[string]any{"action": "extract", "reference": zipped, "path": "/"})))
	if !strings.Contains(out, address+"a.txt") || !strings.Contains(out, address+"in/b.txt") {
		t.Errorf("the archive unpacked to the top level: %s", out)
	}
	if res, text, _ := c.callRaw("manage_resource", at(map[string]any{"action": "extract", "reference": zipped})); !res.IsError || !strings.Contains(text, "top level") {
		t.Errorf("an extract that names no place says: %s", text)
	}

	// A folder needs a name.
	for _, args := range []map[string]any{
		{"action": "update", "path": "/", "description": "The top."},
		{"action": "move", "folder": "/", "path": "elsewhere"},
	} {
		if res, text, _ := c.callRaw("manage_resource", at(args)); !res.IsError {
			t.Errorf("a folder without a name is taken: %s", text)
		}
	}
	if status, _ := c.rest(http.MethodPost, "/api/v1/resources/folders", jsonBody(t, at(map[string]any{"path": ""}))); status != http.StatusBadRequest {
		t.Errorf("making a folder without a name answers %d", status)
	}
}

func TestIssue3637_AnUploadLinkTrashAndZipReachTheTopLevel(t *testing.T) {
	c := connect(t)
	project, address := project3637(t, c)
	link := c.call("manage_resource", map[string]any{
		"action": "upload_link", "scope": "project", "scope_id": project, "filename": "sent.txt", "content_type": "text/plain", "size_bytes": 100,
	})
	status, put := put2639(t, asString(link["upload_url"]), strings.NewReader("sent"), 4)
	id := strings.TrimPrefix(asString(put["reference"]), "mcp:resource:")
	if status != http.StatusCreated || put["uri"] != address+"sent.txt" {
		t.Fatalf("the PUT to the link answers %d %s", status, asJSON(put))
	}
	opens3637(t, c, id, address+"sent.txt", "sent")

	if status, _ := c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody); status >= http.StatusMultipleChoices {
		t.Fatalf("deleting answers %d", status)
	}
	change3349(t, c, http.MethodPost, "/api/v1/portal/trash/resource/"+id+"/restore", map[string]any{}, http.StatusOK)
	opens3637(t, c, id, address+"sent.txt", "sent")
	if at := top3637(t, c, project); at != id {
		t.Errorf("after a restore the top level lists %q", at)
	}

	sub := "deep/er"
	post3637(t, c, "project", project, &sub, "low.txt", "low")
	zip := c.call("manage_resource", map[string]any{"action": "download_link", "scope": "project", "scope_id": project, "folder": "/"})
	entries := []string{}
	for _, f := range asList(zip["files"]) {
		entries = append(entries, asString(asMap(f)["entry"]))
	}
	if said := strings.Join(entries, " "); !strings.Contains(said, "deep/er/low.txt") || !strings.Contains(" "+said+" ", " sent.txt ") {
		t.Errorf("the zip of the library holds %q", said)
	}
}

// A file at the top level that is not indexed belongs to no folder, so the
// lists of folders have no folder without a name.
func TestIssue3637_NoFolderWithoutANameIsMade(t *testing.T) {
	c := connect(t)
	project, _ := project3637(t, c)
	out := c.call("manage_resource", map[string]any{
		"action": "create", "scope": "project", "scope_id": project, "filename": "rows.txt", "display_name": "Rows", "description": "Acceptance #3637.",
		"content": "rows", "content_type": "text/plain", "index": "none",
	})
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+asString(out["resource_id"]), http.NoBody) })
	if got := folders3570(t, c, "project", project, ""); len(got) != 0 {
		t.Errorf("the API lists the folders %q", got)
	}
	if got := asList(c.got(files3349 + "/folders?library=" + url.QueryEscape("project:"+project))["items"]); len(got) != 0 {
		t.Errorf("the portal lists the folders %v", got)
	}
}

func TestIssue3637_RightsOnOneFolderAreNoneAtTheTopLevel(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, devOwnerAPIKey)
	root := "g3637-" + unique1568()
	folder2684(t, admin, root)
	grant2684(t, admin, root, devOwnerEmail, "")
	slash := "/"
	for _, path := range []*string{nil, &slash} {
		if status, out := post3637(t, owner, "global", "", path, "x.txt", "x"); status != http.StatusForbidden {
			t.Errorf("an upload to the top level of Global answers %d %v", status, out)
		}
	}
	res, text, _ := owner.callRaw("manage_resource", map[string]any{
		"action": "create", "scope": "global", "filename": "x.txt", "display_name": "x", "description": "Acceptance #3637.", "content": "x", "content_type": "text/plain",
	})
	if !res.IsError || !strings.Contains(text, root) {
		t.Errorf("a create at the top level of Global is not refused with the folder they can write: %s", text)
	}
	status, out := post3637(t, owner, "global", "", &root, "mine-"+unique1579()+".txt", "x")
	if status != http.StatusCreated {
		t.Fatalf("an upload to the granted folder answers %d %v", status, out)
	}
	id := asString(out["id"])
	if status, _ := owner.rest(http.MethodPatch, "/api/v1/resources/"+id, jsonBody(t, map[string]any{"path": ""})); status != http.StatusForbidden {
		t.Errorf("a move out of the granted folder to the top level answers %d", status)
	}
	if res, text, _ := owner.callRaw("manage_resource", map[string]any{"action": "move", "reference": "mcp:resource:" + id, "path": "/"}); !res.IsError {
		t.Errorf("the tool's move to the top level of Global is taken: %s", text)
	}
	if res, text, _ := owner.callRaw("manage_resource", map[string]any{
		"action": "upload_link", "scope": "global", "filename": "x.txt", "content_type": "text/plain", "size_bytes": 10,
	}); !res.IsError {
		t.Errorf("an upload link to the top level of Global is issued: %s", text)
	}
}

// A site takes a whole library by publishing its top level.
func TestIssue3637_ASitePublishedFromALibraryServesItsTopLevel(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3637-")
	owner := connectAs(t, keyOwner2604)
	project, _ := project3637(t, owner)
	deep := "guides"
	post3637(t, owner, "project", project, nil, "index.html", "<h1>the top level</h1>")
	post3637(t, owner, "project", project, &deep, "start.html", "<h1>in a folder</h1>")
	owner.call("manage_site", map[string]any{"command": "publish", "site": s.name, "scope": "project", "scope_id": project, "folder": "/", "note": "the library"})
	s.setEnv(t, keyOwner2604, "stage", map[string]any{})
	agentsMayPromote2643(t, s.name, "stage")
	promote2602(t, s, "stage", 1)
	host := s.publicDomain(t, "stage")
	settled2619(t, host, nil, func(r pageResponse) bool {
		return r.status == http.StatusOK && strings.Contains(r.body, "the top level")
	})
	if r := onHost(t, host, http.MethodGet, "/guides/start.html", nil, ""); r.status != http.StatusOK || !strings.Contains(r.body, "in a folder") {
		t.Errorf("a page in a folder answers %d %.200s", r.status, r.body)
	}
}

// uploads3637 runs one case of the browser suite as the person key belongs to.
func uploads3637(t *testing.T, grep, key string, extra ...string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("finding the repository: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "npx", "playwright", "test", "--config", "e2e/resource-upload/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "UPLOAD_BASE_URL="+baseURL(), "UPLOAD_API_KEY="+key), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// inPortal3637 runs a browser case in an empty project and returns the
// addresses of the files that are in it afterwards.
func inPortal3637(t *testing.T, grep string) string {
	t.Helper()
	c := connect(t)
	project, address := project3637(t, c)
	name := asString(c.call("manage_project", map[string]any{"command": "get", "project": project})["name"])
	uploads3637(t, grep, c.apiKey, "UPLOAD_PROJECT="+project, "UPLOAD_NAME="+name)
	uris := []string{}
	for _, f := range c.got("/api/v1/resources?limit=200&scope=project&scope_id=" + project)["resources"].([]any) {
		uris = append(uris, strings.TrimPrefix(asString(asMap(f)["uri"]), address))
	}
	slices.Sort(uris)
	return strings.Join(uris, " ")
}

func TestIssue3637_ThePortalUploadsToThePlaceThatIsOpen(t *testing.T) {
	if got := inPortal3637(t, "files go to the place that is open and are"); got != "contracts/lease.txt contracts/terms.txt floor-plan.txt shelf-order.txt" {
		t.Errorf("the library holds %s", got)
	}
}

func TestIssue3637_DroppedFilesGoWhereTheyAreLetGo(t *testing.T) {
	if got := inPortal3637(t, "dropped files go to the place"); got != "one.txt photos/four.txt photos/three.txt two.txt" {
		t.Errorf("the library holds %s", got)
	}
}

func TestIssue3637_ThePortalMovesAFileToTheTopLevelAndBack(t *testing.T) {
	if got := inPortal3637(t, "a file moves from a folder"); got != "plans/route.txt" {
		t.Errorf("the library holds %s", got)
	}
}

func TestIssue3637_AnotherPlaceIsChosenAmongThoseThatExist(t *testing.T) {
	if got := inPortal3637(t, "another place is chosen"); got != "drafts/letter.txt" {
		t.Errorf("the library holds %s", got)
	}
}

func TestIssue3637_APersonWithRightsOnOneFolderIsOfferedThatFolder(t *testing.T) {
	admin := connect(t)
	root := "g3637-" + unique1568()
	folder2684(t, admin, root)
	grant2684(t, admin, root, devOwnerEmail, "")
	uploads3637(t, "who may add to one folder", devOwnerAPIKey, "UPLOAD_FOLDER="+root)
}
