//go:build integration

package acceptance

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2892 (Projects, epic #2905): a team's place for one piece
// of work. The person who makes a project leads it and gets a brief; the team
// is people and personas as Lead, Member or Viewer and covers sub-projects;
// someone on no team is told the project does not exist; a linked item is
// listed only to a reader who can open it; project knowledge pages and the
// project Resources folder are read only by the team; a field value holding a
// credential is refused and stored nowhere; a person of an external persona
// is refused every project route. The portal's routes do what the tool does.
//
// Wire forms: manage_project takes command, project, name, description,
// status, parent, email, persona, role, kind, item, other, label, query,
// page, title and body as strings and fields as a JSON object of strings
// (its schema admits only that form), sent as literal tools/call params.
// POST /api/v1/portal/projects, PATCH /api/v1/portal/projects/{id} and PUT
// /api/v1/admin/project-fields take JSON objects; POST /api/v1/resources takes
// multipart form fields scope, scope_id, path, display_name, description and a file part; GET
// /api/v1/resources takes scope and scope_id in the query.

const (
	keyOwner2892    = "acme-owner-key"  // asset.owner@example.com
	keyPeer2892     = "acme-peer-key"   // asset.peer@example.com
	keyOutsider2892 = "acme-ingest-key" // a principal whose persona allows every tool, on no team
	emailPeer2892   = "asset.peer@example.com"
	// credential2892 is a PEM private key header and body, the shape a
	// credential check refuses wherever it is written.
	credential2892 = "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC2892acceptance\n-----END PRIVATE KEY-----"
)

// project2892 creates a project as c and deletes it at the end.
func project2892(t *testing.T, c *client, name, parent string) string {
	t.Helper()
	args := map[string]any{"command": "create", "name": name + " " + unique1579(), "description": "Acceptance #2892"}
	if parent != "" {
		args["parent"] = parent
	}
	out := c.call("manage_project", args)
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("create answered no id: %v", out)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_project", map[string]any{"command": "delete", "project": id}) })
	return id
}

// refused2892 calls manage_project and returns its refusal, failing when the
// call went through.
func refused2892(t *testing.T, c *client, args map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw("manage_project", args)
	if err != nil {
		t.Fatalf("manage_project %v: %v", args["command"], err)
	}
	if !res.IsError {
		t.Fatalf("manage_project %v went through: %s", args["command"], text)
	}
	return text
}

// TestIssue2892_TheMakerLeadsAndTheBriefExists: the person who makes a
// project is its Lead, it has a brief page, and it is in their list.
func TestIssue2892_TheMakerLeadsAndTheBriefExists(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	id := project2892(t, owner, "Website", "")
	got := owner.call("manage_project", map[string]any{"command": "get", "project": id})
	if got["role"] != "lead" {
		t.Errorf("the maker's role = %v, want lead", got["role"])
	}
	brief, _ := got["brief"].(map[string]any)
	if brief["title"] != "Brief" || !strings.Contains(brief["body"].(string), "Goal") {
		t.Errorf("no brief page: %v", got["brief"])
	}
	list := owner.call("manage_project", map[string]any{"command": "list"})
	if !strings.Contains(text2892(list), id) {
		t.Errorf("the project is not in its maker's list: %v", list)
	}
}

// text2892 is a value as JSON text, for a containment check.
func text2892(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// TestIssue2892_TheTeamDecidesWhoSeesAndChanges: someone on no team is told
// the project does not exist; a Viewer reads and links nothing; a Member of
// the parent is a Member of the sub-project; the nearest project naming
// someone sets their role.
func TestIssue2892_TheTeamDecidesWhoSeesAndChanges(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	outsider := connectAs(t, keyOutsider2892)
	parent := project2892(t, owner, "Client", "")
	child := project2892(t, owner, "Client website", parent)

	text := refused2892(t, outsider, map[string]any{"command": "get", "project": child})
	if !strings.Contains(text, "that you are on the team of") {
		t.Errorf("someone on no team was told something else: %s", text)
	}

	owner.call("manage_project", map[string]any{"command": "set_member", "project": parent, "email": emailPeer2892, "role": "member"})
	got := peer.call("manage_project", map[string]any{"command": "get", "project": child})
	if got["role"] != "member" {
		t.Errorf("a Member of the parent reads the sub-project as %v, want member", got["role"])
	}

	owner.call("manage_project", map[string]any{"command": "set_member", "project": child, "email": emailPeer2892, "role": "viewer"})
	got = peer.call("manage_project", map[string]any{"command": "get", "project": child})
	if got["role"] != "viewer" {
		t.Errorf("the sub-project's own role does not win: %v", got["role"])
	}
	asset := saveAsset1787(t, peer, "text/markdown", "# Peer's notes")
	if text := refused2892(t, peer, map[string]any{"command": "link", "project": child, "kind": "asset", "item": asset}); !strings.Contains(text, "Member") {
		t.Errorf("a Viewer's link was refused with: %s", text)
	}
	owner.call("manage_project", map[string]any{"command": "remove_member", "project": parent, "email": emailPeer2892})
	owner.call("manage_project", map[string]any{"command": "remove_member", "project": child, "email": emailPeer2892})
	refused2892(t, peer, map[string]any{"command": "get", "project": child})
}

// TestIssue2892_ALinkedItemIsListedOnlyToWhoCanOpenIt: the owner links an
// asset only they can open; a Member of the team sees the project and not
// that asset, and the owner sees it with its name.
func TestIssue2892_ALinkedItemIsListedOnlyToWhoCanOpenIt(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	id := project2892(t, owner, "Research", "")
	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "member"})
	asset := saveAsset1787(t, owner, "text/markdown", "# Owner's private notes")
	owner.call("manage_project", map[string]any{"command": "link", "project": id, "kind": "asset", "item": asset})

	mine := owner.call("manage_project", map[string]any{"command": "items", "project": id, "kind": "asset"})
	if !strings.Contains(text2892(mine), asset) {
		t.Errorf("the owner does not see the asset they linked: %v", mine)
	}
	theirs := peer.call("manage_project", map[string]any{"command": "items", "project": id, "kind": "asset"})
	if strings.Contains(text2892(theirs), asset) {
		t.Errorf("a Member who cannot open the asset sees it listed: %v", theirs)
	}
	view := peer.call("manage_project", map[string]any{"command": "get", "project": id})
	if strings.Contains(text2892(view), asset) {
		t.Errorf("the project's view names an asset the reader cannot open: %v", view["items"])
	}
}

// TestIssue2892_ProjectKnowledgeIsTheTeams: a page added to a project is read
// by its team through manage_project and the portal, and by nobody else.
func TestIssue2892_ProjectKnowledgeIsTheTeams(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	outsider := connectAs(t, keyOutsider2892)
	id := project2892(t, owner, "Launch", "")
	added := owner.call("manage_project", map[string]any{"command": "add_page", "project": id, "title": "Decisions", "body": "We launch on a Tuesday."})
	page, _ := added["page_id"].(string)
	if page == "" {
		t.Fatalf("add_page answered no id: %v", added)
	}
	read := owner.call("manage_project", map[string]any{"command": "read_page", "project": id, "page": page})
	if !strings.Contains(text2892(read), "Tuesday") {
		t.Errorf("the team cannot read its page: %v", read)
	}
	if status, _ := owner.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+page, nil); status != http.StatusOK {
		t.Errorf("the team's portal read of its page: %d", status)
	}
	if status, body := outsider.rest(http.MethodGet, "/api/v1/portal/knowledge-pages/"+page, nil); status == http.StatusOK {
		t.Errorf("someone on no team read the project's page: %v", body)
	}
}

// upload2892 files a resource into a project's folder through the portal's
// upload route, returning the status and the answer.
func upload2892(t *testing.T, c *client, project string) (int, string) {
	t.Helper()
	body := new(bytes.Buffer)
	w := multipart.NewWriter(body)
	for field, value := range map[string]string{"scope": "project", "scope_id": project, "path": "general", "display_name": "plan.txt", "description": "Acceptance #2892: the project plan."} {
		_ = w.WriteField(field, value)
	}
	part, _ := w.CreateFormFile("file", "plan.txt")
	_, _ = part.Write([]byte("the project plan\n"))
	_ = w.Close()
	req, _ := http.NewRequestWithContext(c.ctx, http.MethodPost, baseURL()+"/api/v1/resources", body)
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("uploading: %v", err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// TestIssue2892_TheProjectFolderIsTheTeams: a Member uploads into the
// project's Resources, a Viewer cannot, and someone on no team lists none of
// it.
func TestIssue2892_TheProjectFolderIsTheTeams(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	peer := connectAs(t, keyPeer2892)
	outsider := connectAs(t, keyOutsider2892)
	id := project2892(t, owner, "Files", "")
	if status, body := upload2892(t, owner, id); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("the Lead's upload into the project folder: %d %s", status, body)
	}
	owner.call("manage_project", map[string]any{"command": "set_member", "project": id, "email": emailPeer2892, "role": "viewer"})
	if status, body := upload2892(t, peer, id); status < 400 {
		t.Errorf("a Viewer uploaded into the project folder: %d %s", status, body)
	}
	list := "/api/v1/resources?scope=project&scope_id=" + url.QueryEscape(id)
	_, seen := peer.rest(http.MethodGet, list, nil)
	if n, _ := seen["total"].(float64); n < 1 {
		t.Errorf("a Viewer lists nothing in the project folder: %v", seen)
	}
	_, none := outsider.rest(http.MethodGet, list, nil)
	if n, _ := none["total"].(float64); n != 0 {
		t.Errorf("someone on no team lists %v file(s) in the project folder", n)
	}
}

// TestIssue2892_AFieldRefusesACredentialAndStoresItNowhere: an administrator
// defines a field; a project sets it; a value holding a private key is
// refused naming the field, and the key is in no audit row of the call.
func TestIssue2892_AFieldRefusesACredentialAndStoresItNowhere(t *testing.T) {
	admin := connectAs(t, keyAdmin2604)
	owner := connectAs(t, keyOwner2892)
	status, field := admin.rest(http.MethodPut, "/api/v1/admin/project-fields", jsonBody(t, map[string]any{"label": "Billing code " + unique1579(), "type": "text", "visibility": "team"}))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("defining a field: %d %v", status, field)
	}
	fid, _ := field["id"].(string)
	t.Cleanup(func() { _, _ = admin.rest(http.MethodDelete, "/api/v1/admin/project-fields/"+fid, nil) })

	id := project2892(t, owner, "Billing", "")
	owner.call("manage_project", map[string]any{"command": "update", "project": id, "fields": map[string]any{fid: "NW-204"}})
	got := owner.call("manage_project", map[string]any{"command": "get", "project": id})
	if !strings.Contains(text2892(got), "NW-204") {
		t.Errorf("the field value was not kept: %v", got["fields"])
	}

	text := refused2892(t, owner, map[string]any{"command": "update", "project": id, "fields": map[string]any{fid: credential2892}})
	if !strings.Contains(text, "credential") {
		t.Errorf("the refusal does not say why: %s", text)
	}
	got = owner.call("manage_project", map[string]any{"command": "get", "project": id})
	if strings.Contains(text2892(got), "BEGIN PRIVATE KEY") {
		t.Errorf("the refused value was stored: %v", got["fields"])
	}
	raw := text2892(refusedRows2892(t, admin, owner.sessionID))
	for form, v := range map[string]string{
		"as written": "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC2892acceptance",
		"base64":     base64.StdEncoding.EncodeToString([]byte("MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC2892acceptance")),
	} {
		if strings.Contains(raw, v) {
			t.Errorf("an audit row holds the refused credential (%s)", form)
		}
	}
}

// refusedRows2892 waits for the audit row of the session's refused call,
// which the audit writer drains after the call answers, and returns every
// manage_project row of the session.
func refusedRows2892(t *testing.T, admin *client, session string) []any {
	t.Helper()
	q := "/api/v1/admin/audit/events?tool_name=manage_project&session_id=" + url.QueryEscape(session) + "&per_page=50"
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		rows := admin.list(q)
		for _, r := range rows {
			if row, _ := r.(map[string]any); row["success"] == false {
				return rows
			}
		}
	}
	t.Fatalf("no audit row of the refused update within 30s")
	return nil
}

// TestIssue2892_ThePortalRoutesDoWhatTheToolDoes: the portal lists, creates,
// reads and archives a project; someone on no team gets 404.
func TestIssue2892_ThePortalRoutesDoWhatTheToolDoes(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	outsider := connectAs(t, keyOutsider2892)
	status, created := owner.rest(http.MethodPost, "/api/v1/portal/projects", jsonBody(t, map[string]any{"name": "Portal project " + unique1579(), "description": "made in the portal"}))
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("creating in the portal: %d %v", status, created)
	}
	id, _ := created["id"].(string)
	t.Cleanup(func() { _, _ = owner.rest(http.MethodDelete, "/api/v1/portal/projects/"+id, nil) })
	if status, got := owner.rest(http.MethodGet, "/api/v1/portal/projects/"+id, nil); status != http.StatusOK || got["role"] != "lead" {
		t.Errorf("reading it: %d %v", status, got["role"])
	}
	if status, _ := owner.rest(http.MethodPatch, "/api/v1/portal/projects/"+id, jsonBody(t, map[string]any{"status": "archived"})); status != http.StatusOK {
		t.Errorf("archiving: %d", status)
	}
	_, list := owner.rest(http.MethodGet, "/api/v1/portal/projects", nil)
	if strings.Contains(text2892(list), id) {
		t.Errorf("an archived project is in the default list")
	}
	_, all := owner.rest(http.MethodGet, "/api/v1/portal/projects?status=any", nil)
	if !strings.Contains(text2892(all), id) {
		t.Errorf("an archived project is not in the list of every status")
	}
	if status, _ := outsider.rest(http.MethodGet, "/api/v1/portal/projects/"+id, nil); status != http.StatusNotFound {
		t.Errorf("someone on no team reading it: %d, want 404", status)
	}
}

// TestIssue2892_AnExternalPersonIsRefusedProjects: a person of an external
// persona, signed in through the identity provider, is refused the project
// routes.
func TestIssue2892_AnExternalPersonIsRefusedProjects(t *testing.T) {
	hc := browserSignIn(t, baseURL(), emailKCClient, passKCClient)
	res, err := hc.Get(baseURL() + "/api/v1/portal/projects") // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusNotFound {
		t.Errorf("an external person listing projects: %d", res.StatusCode)
	}
}
