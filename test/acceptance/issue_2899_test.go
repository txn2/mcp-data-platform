//go:build integration

package acceptance

// Acceptance for #2899: a persona's people write its folder in Resources when
// the persona's own Resources level is "Own and persona folders", and moving a
// file there follows the same rule as uploading there.
//
// Each criterion makes personas through the admin API (org2882's
// connections and personas), and people as keys holding a persona's role or
// as Keycloak people with a persona assigned in Admin > Users.
//
// Wire forms: the admin REST bodies are JSON objects: a persona with name,
// display_name, roles, allow_tools, allow_connections and portal (an object
// naming resources); an API key with name, roles and expires_in; personas
// with personas, an array of strings. An upload is multipart/form-data with
// scope, scope_id, path, display_name and description fields and a file
// part; a move is a JSON object with scope and scope_id strings. /portal/me
// and the resource list take no body.

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// folders2899 makes, on o, a persona at each Resources level that writes or
// does not write its folder, returning their names and roles.
func folders2899(o *org2882) (writes, writesRole, reads, readsRole string) {
	o.t.Helper()
	writes, writesRole = "acc2899-team-"+o.stamp, "dp_acc2899_team_"+o.stamp
	reads, readsRole = "acc2899-viewers-"+o.stamp, "dp_acc2899_viewers_"+o.stamp
	// The team persona outranks the viewers', so a person holding both
	// resolves to it and is a member of both folders.
	for _, p := range []struct {
		name, role, level string
		priority          int
	}{{writes, writesRole, "persona", 30}, {reads, readsRole, "shared", 5}} {
		o.persona(p.name, map[string]any{
			"roles": []string{p.role}, "priority": p.priority, "allow_tools": []string{"*"}, "allow_connections": []string{o.crm},
			"portal": map[string]any{"resources": p.level},
		})
	}
	return writes, writesRole, reads, readsRole
}

// writeFolders2899 is the persona folders /portal/me says c writes.
func writeFolders2899(t *testing.T, c *client) []string {
	t.Helper()
	status, me := c.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("/portal/me: status %d %v", status, me)
	}
	raw, ok := me["write_persona_folders"].([]any)
	if !ok {
		t.Fatalf("/portal/me carries no write_persona_folders list: %v", me["write_persona_folders"])
	}
	out := []string{}
	for _, v := range raw {
		out = append(out, v.(string))
	}
	return out
}

// own2899 uploads a file into c's own library and returns its id.
func own2899(t *testing.T, c *client) string {
	t.Helper()
	status, me := c.rest(http.MethodGet, "/api/v1/portal/me", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("/portal/me: status %d", status)
	}
	status, created := upload1866(t, c, "user", me["user_id"].(string))
	id, _ := created["id"].(string)
	if status != http.StatusCreated || id == "" {
		t.Fatalf("an upload into the person's own library: status %d, %v", status, created)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	return id
}

func moveTo2899(t *testing.T, c *client, id, persona string) int {
	t.Helper()
	status, _ := c.rest(http.MethodPatch, "/api/v1/resources/"+id,
		jsonBody(t, map[string]any{"scope": "persona", "scope_id": persona}))
	return status
}

// A person holding a persona at "Own and persona folders" uploads into its
// folder and moves their own file there; /portal/me names the folder. A
// persona they do not hold refuses both.
func TestIssue2899_APersonasPeopleWriteItsFolder(t *testing.T) {
	o := newOrg2882(t)
	writes, writesRole, reads, _ := folders2899(o)
	member := o.holding(o.key("member", writesRole), writes)

	if got := writeFolders2899(t, member); !slices.Equal(got, []string{writes}) {
		t.Errorf("/portal/me write_persona_folders = %v; want [%s]", got, writes)
	}
	status, created := upload1866(t, member, "persona", writes)
	if id, _ := created["id"].(string); id != "" {
		t.Cleanup(func() { _, _ = member.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	}
	if status != http.StatusCreated {
		t.Errorf("an upload into the member's persona folder: status %d, %v; want 201", status, created)
	}
	id := own2899(t, member)
	if status := moveTo2899(t, member, id, writes); status != http.StatusOK {
		t.Errorf("moving the member's own file into their persona folder: status %d; want 200", status)
	}
	status, row := member.rest(http.MethodGet, "/api/v1/resources/"+id, http.NoBody)
	if status != http.StatusOK || row["scope"] != "persona" || row["scope_id"] != writes {
		t.Errorf("after the move the file is in %v/%v; want persona/%s", row["scope"], row["scope_id"], writes)
	}

	if status, _ := upload1866(t, member, "persona", reads); status != http.StatusForbidden {
		t.Errorf("an upload into a persona the member does not hold: status %d; want 403", status)
	}
	other := own2899(t, member)
	if status := moveTo2899(t, member, other, reads); status != http.StatusForbidden {
		t.Errorf("a move into a persona the member does not hold: status %d; want 403", status)
	}
}

// A persona at "Read shared" keeps its folder read only to its people: its
// people upload nothing there and /portal/me names no folder, a person who
// writes their own folder through another persona is refused the move into
// it as the upload is refused, and the folder still lists what an
// administrator put there.
func TestIssue2899_AReadOnlyFolderRefusesTheUploadAndTheMoveAlike(t *testing.T) {
	o := newOrg2882(t)
	writes, writesRole, reads, readsRole := folders2899(o)
	viewer := o.holding(o.key("viewer", readsRole), reads)

	if got := writeFolders2899(t, viewer); len(got) != 0 {
		t.Errorf("/portal/me write_persona_folders = %v; want []", got)
	}
	if status, _ := upload1866(t, viewer, "persona", reads); status != http.StatusForbidden {
		t.Errorf("an upload into a read-only persona folder: status %d; want 403", status)
	}

	both := o.holding(o.key("both", writesRole, readsRole), writes)
	if got := writeFolders2899(t, both); !slices.Equal(got, []string{writes}) {
		t.Errorf("/portal/me write_persona_folders for a person of both = %v; want [%s] alone", got, writes)
	}
	if status, _ := upload1866(t, both, "persona", reads); status != http.StatusForbidden {
		t.Errorf("an upload into the read-only folder by a person of both: status %d; want 403", status)
	}
	id := own2899(t, both)
	if status := moveTo2899(t, both, id, reads); status != http.StatusForbidden {
		t.Errorf("a move into the read-only folder by a person of both: status %d; want 403, the upload's answer", status)
	}

	status, placed := upload1866(t, o.admin, "persona", reads)
	placedID, _ := placed["id"].(string)
	if status != http.StatusCreated || placedID == "" {
		t.Fatalf("an administrator's upload into the folder: status %d, %v", status, placed)
	}
	t.Cleanup(func() { _, _ = o.admin.rest(http.MethodDelete, "/api/v1/resources/"+placedID, http.NoBody) })
	if !lists2899(t, viewer, reads, placedID) {
		t.Errorf("the viewer's listing of %s does not hold the administrator's file %s", reads, placedID)
	}
}

// A Keycloak person whose persona an administrator assigned in Admin > Users
// is one of its people: the folder lists for them and takes their upload.
func TestIssue2899_AnAssignedPersonWritesTheAssignedPersonasFolder(t *testing.T) {
	o := newOrg2882(t)
	writes, _, _, _ := folders2899(o)
	p := o.kcPerson2269("assigned", true)
	s := signIn2290(t, p.email)
	o.assign2269(p, writes)
	awaitPersona2269(t, s, writes)
	c := connectAs(t, s.idToken)

	if got := writeFolders2899(t, c); !slices.Equal(got, []string{writes}) {
		t.Errorf("/portal/me write_persona_folders = %v; want [%s]", got, writes)
	}
	status, created := upload1866(t, c, "persona", writes)
	id, _ := created["id"].(string)
	if status != http.StatusCreated || id == "" {
		t.Fatalf("the assigned person's upload into the persona folder: status %d, %v; want 201", status, created)
	}
	t.Cleanup(func() { _, _ = o.admin.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	if !lists2899(t, c, writes, id) {
		t.Errorf("the assigned person's listing of %s does not hold their upload %s", writes, id)
	}
}

// lists2899 reports whether c's listing of persona's folder holds id.
func lists2899(t *testing.T, c *client, persona, id string) bool {
	t.Helper()
	status, list := c.rest(http.MethodGet, "/api/v1/resources?scope=persona&scope_id="+url.QueryEscape(persona)+"&limit=200", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing %s: status %d %v", persona, status, list)
	}
	rows, _ := list["resources"].([]any)
	for _, r := range rows {
		if m, _ := r.(map[string]any); m["id"] == id {
			return true
		}
	}
	return false
}
