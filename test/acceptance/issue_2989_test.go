//go:build integration

package acceptance

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #2989: a project's files live in Resources like any file.
// The project's folder is a library the Resources page reads by its scope
// (listing and folder tree); a file in another library is linked to the
// project as kind resource without being copied, listed only to a teammate
// who can open it; a file's details ask which projects hold it.
//
// Wire forms: manage_project takes command, project, email, role, kind and
// item as strings, one form each, sent as literal tools/call params. POST
// /api/v1/resources takes multipart form fields scope, scope_id, path,
// display_name, description and a file part; GET /api/v1/resources and GET
// /api/v1/resources/facets take scope, scope_id and parent in the query; GET
// /api/v1/portal/item-projects takes kind and item in the query.

func TestIssue2989_TheProjectFolderIsALibraryInResources(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	id := project2892(t, owner, "Website files", "")
	if status, body := upload2892(t, owner, id); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("uploading into the project folder: %d %s", status, body)
	}
	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "viewer"})
	lib := "scope=project&scope_id=" + url.QueryEscape(id)
	// What Resources > Projects > the project reads: its files and its folder tree.
	for _, c := range []*client{owner, peer} {
		_, list := c.rest(http.MethodGet, "/api/v1/resources?"+lib, nil)
		if !strings.Contains(text2892(list), "plan.txt") {
			t.Errorf("%s lists no plan.txt in the project folder: %v", c.apiKey, list)
		}
		status, facets := c.rest(http.MethodGet, "/api/v1/resources/facets?"+lib+"&parent=", nil)
		if status != http.StatusOK || !strings.Contains(text2892(facets), "general") {
			t.Errorf("%s reads no general folder in the project's tree: %d %v", c.apiKey, status, facets)
		}
	}
	// A Viewer reads it and adds nothing; a Member adds.
	if status, _ := upload2892(t, peer, id); status < 400 {
		t.Errorf("a Viewer uploaded into the project folder: %d", status)
	}
	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "member"})
	if status, body := upload2989(t, peer, id); status != http.StatusCreated && status != http.StatusOK {
		t.Errorf("a Member's upload into the project folder: %d %s", status, body)
	}
}

func TestIssue2989_AFileFromAnotherLibraryIsLinkedNotCopied(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	id := project2892(t, owner, "Research files", "")
	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "member"})
	ref, _ := file2962(t, owner, "acc-2989-"+unique1579(), "competitors.csv", "name,share\nacme,12\n", "text/csv")
	file := strings.TrimPrefix(ref, "mcp:resource:")
	owner.call("manage_project", map[string]any{"command": "link", "project": id, "kind": "resource", "item": file})

	mine := owner.call("manage_project", map[string]any{"command": "items", "project": id, "kind": "resource"})
	if !strings.Contains(text2892(mine), file) || !strings.Contains(text2892(mine), "competitors.csv") {
		t.Errorf("the owner does not see the linked file: %v", mine)
	}
	// Nothing was copied into the project's folder.
	_, folder := owner.rest(http.MethodGet, "/api/v1/resources?scope=project&scope_id="+url.QueryEscape(id), nil)
	if strings.Contains(text2892(folder), "competitors.csv") {
		t.Errorf("linking copied the file into the project folder: %v", folder)
	}
	// A teammate who cannot open the file does not see it.
	if theirs := peer.call("manage_project", map[string]any{"command": "items", "project": id, "kind": "resource"}); strings.Contains(text2892(theirs), file) {
		t.Errorf("a teammate who cannot open the file sees it: %v", theirs)
	}
	// The file's details ask which projects hold it.
	status, of := owner.rest(http.MethodGet, "/api/v1/portal/item-projects?kind=resource&item="+url.QueryEscape(file), nil)
	if status != http.StatusOK || !strings.Contains(text2892(of), id) {
		t.Errorf("the file's projects: %d %v", status, of)
	}
	// A file the linker cannot open is not linked.
	theirFile, _ := file2962(t, peer, "acc-2989-"+unique1579(), "peer.csv", "a\n1\n", "text/csv")
	if text := refused2892(t, owner, map[string]any{"command": "link", "project": id, "kind": "resource", "item": strings.TrimPrefix(theirFile, "mcp:resource:")}); text == "" {
		t.Errorf("linked a file the linker cannot open")
	}
}

// upload2989 uploads a file of its own name into the project's folder, so a
// second upload beside upload2892's plan.txt is not the same file.
func upload2989(t *testing.T, c *client, project string) (int, string) {
	t.Helper()
	body := new(bytes.Buffer)
	w := multipart.NewWriter(body)
	for field, value := range map[string]string{"scope": "project", "scope_id": project, "path": "general", "display_name": "notes.txt", "description": "Acceptance #2989: a Member's notes."} {
		_ = w.WriteField(field, value)
	}
	part, _ := w.CreateFormFile("file", "notes.txt")
	_, _ = part.Write([]byte("a Member's notes\n"))
	_ = w.Close()
	req, _ := http.NewRequestWithContext(c.ctx, http.MethodPost, baseURL()+"/api/v1/resources", body)
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatalf("uploading: %v", err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}
