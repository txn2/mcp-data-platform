//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Acceptance for #2875: renaming an application and a managed script.
//
// An application keeps its id, parts, releases, environments and description
// under the new name, makes no release, says first what moves with the name
// (its own address, which stops answering at once, and the rest), refuses a
// taken or malformed name and anyone but its owner or an administrator, is
// audited with the old name and the new, and an agent's rename of one with an
// environment that requires approval waits on a person, decided in the
// portal. A page address's sign-in is bound to the application's id, so a
// viewer cookie issued before the rename opens nothing on an application
// created later with the old name.
//
// A script keeps its id, versions, handlers (its endpoint answers at the same
// address) and output files: its next run adds a version to the asset it
// wrote rather than making a new one. A name any other script holds, whoever
// owns it, is refused, and so is a library a runnable version loads, naming
// it. The portal's routes rename as the tool does.
//
// Wire forms: manage_application update takes command, application and
// rename_to as strings, with reason a string, and with description a string
// and omitted (both are sent); manage_script update takes command, name,
// rename_to and owner_email as strings. PATCH
// /api/v1/portal/applications/{app} takes a JSON object with rename_to a
// string; GET .../{app}/rename and GET /api/v1/portal/scripts/{id}/rename take
// to in the query; PUT /api/v1/portal/scripts/{id}/name takes a JSON object
// with name a string. POST /api/v1/portal/approvals/{id}/decide takes decision
// a string. A page request is an HTTP GET naming the page address in Host,
// with and without the viewer cookie.

const key2875 = keyAdmin2604

// app2875 creates an application with dev and prod, a script part and a
// release, and removes it at the end.
func app2875(t *testing.T, admin *client, prefix string, prodForPeople bool) (name, id string) {
	t.Helper()
	name = prefix + unique1579()
	created := admin.call("manage_application", map[string]any{"command": "create", "name": name, "description": "Acceptance 2875"})
	id, _ = created["id"].(string)
	if id == "" {
		t.Fatalf("create %s carried no id: %v", name, created)
	}
	t.Cleanup(func() {
		_, _ = admin.rest(http.MethodDelete, "/api/v1/portal/applications/"+id, http.NoBody)
	})
	admin.call("manage_application", map[string]any{"command": "add_environment", "application": id, "environment": "dev"})
	if prodForPeople {
		admin.call("manage_application", map[string]any{"command": "set_environment", "application": id, "environment": "prod", "who_may_release": "people"})
	}
	api := name + "-api"
	saveEndpointScript(t, admin, api, `def handle(req):
    """Answers JSON."""
    return {"json": {"ok": "yes"}}
`, `{"params": {}, "caller": None}`)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": api}) })
	addScriptPart2517(t, admin, id, api)
	admin.call("manage_application", map[string]any{"command": "release", "application": id, "note": "acceptance 2875"})
	return name, id
}

// appState2875 is what a rename must keep: the id, the description, the
// current release, how many releases and parts, and each environment's
// release.
func appState2875(t *testing.T, admin *client, ref string) string {
	t.Helper()
	got := admin.call("manage_application", map[string]any{"command": "get", "application": ref})
	a, _ := got["application"].(map[string]any)
	if a == nil {
		t.Fatalf("get %s carried no application: %v", ref, got)
	}
	envs := []string{}
	if list, ok := a["environments"].([]any); ok {
		for _, e := range list {
			m, _ := e.(map[string]any)
			envs = append(envs, m["name"].(string)+"@"+jsonOf2875(m["release"]))
		}
	}
	parts, _ := a["parts"].([]any)
	rels := admin.call("manage_application", map[string]any{"command": "releases", "application": ref})
	return strings.Join([]string{
		jsonOf2875(a["id"]), jsonOf2875(a["description"]), jsonOf2875(a["current_release"]), jsonOf2875(len(parts)),
		strings.Join(envs, ","), jsonOf2875(len(listOf2875(rels, "releases"))),
	}, "|")
}

func jsonOf2875(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func listOf2875(m map[string]any, key string) []any {
	l, _ := m[key].([]any)
	return l
}

func TestIssue2875_AnApplicationRenameKeepsEverythingButTheName(t *testing.T) {
	admin := connect(t)
	name, id := app2875(t, admin, "acc2875-keep-", false)
	before := appState2875(t, admin, id)

	out := admin.call("manage_application", map[string]any{"command": "update", "application": name, "rename_to": name + "-x"})
	app, _ := out["application"].(map[string]any)
	if app == nil || app["id"] != id || app["name"] != name+"-x" || out["renamed_from"] != name {
		t.Fatalf("the rename answered %v", out)
	}
	if changes := listOf2875(out, "changes"); len(changes) == 0 {
		t.Errorf("the result says nothing about what moved: %v", out)
	}
	if after := appState2875(t, admin, name+"-x"); after != before {
		t.Errorf("the rename changed more than the name:\n before %s\n after  %s", before, after)
	}
	if _, text, _ := admin.callRaw("manage_application", map[string]any{"command": "get", "application": name}); !strings.Contains(text, "application not found") {
		t.Errorf("the old name still finds it: %s", text)
	}
	// An update naming no description leaves it, with or without a rename.
	admin.call("manage_application", map[string]any{"command": "update", "application": id, "rename_to": name + "-y", "description": "Renamed twice"})
	if got := appState2875(t, admin, id); !strings.Contains(got, `"Renamed twice"`) {
		t.Errorf("update with rename_to and description: %s", got)
	}
}

func TestIssue2875_ThePreviewSaysWhatMovesAndThePortalRenames(t *testing.T) {
	admin := connect(t)
	name, id := app2875(t, admin, "acc2875-portal-", true)
	status, preview := rest2559(t, key2875, http.MethodGet, "/api/v1/portal/applications/"+id+"/rename?to="+url.QueryEscape(name+"-p"), nil)
	want2559(t, "the rename preview", status, http.StatusOK, preview)
	if !strings.Contains(jsonOf2875(preview["address_now"]), name+"."+pagesDomain2517) || !strings.Contains(jsonOf2875(preview["address_after"]), name+"-p."+pagesDomain2517) {
		t.Errorf("the preview's addresses: %v", preview)
	}
	if !strings.Contains(jsonOf2875(preview["changes"]), "The old address will stop working immediately") {
		t.Errorf("the preview does not say the old address stops: %v", preview["changes"])
	}
	if preview["waits_on_person"] != false {
		t.Errorf("a person's rename in the portal waits on no one: %v", preview)
	}
	_, bad := rest2559(t, key2875, http.MethodGet, "/api/v1/portal/applications/"+id+"/rename?to=bad--name", nil)
	if !strings.Contains(jsonOf2875(bad["problem"]), "kept for site environment addresses") {
		t.Errorf("a name holding -- is not refused in the preview: %v", bad)
	}

	// A person in the portal renames an application whose prod requires
	// approval at once.
	status, got := rest2559(t, key2875, http.MethodPatch, "/api/v1/portal/applications/"+id, map[string]any{"rename_to": name + "-p"})
	want2559(t, "the portal rename", status, http.StatusOK, got)
	if got["id"] != id || got["name"] != name+"-p" || got["description"] != "Acceptance 2875" {
		t.Errorf("the portal rename answered %v", got)
	}
}

func TestIssue2875_ARefusedRenameChangesNothing(t *testing.T) {
	admin := connect(t)
	name, id := app2875(t, admin, "acc2875-refuse-", false)
	other, _ := app2875(t, admin, "acc2875-other-", false)
	for to, want := range map[string]string{
		other:        "an application named " + other + " exists",
		"Bad":        "a lowercase letter",
		name + "--x": `"--" is kept for site environment addresses`,
		name:         "already named",
	} {
		_, text, _ := admin.callRaw("manage_application", map[string]any{"command": "update", "application": id, "rename_to": to})
		if !strings.Contains(text, want) {
			t.Errorf("rename_to %q answered %q, want %q", to, text, want)
		}
	}
	owner := connectAs(t, devOwnerAPIKey)
	if _, text, _ := owner.callRaw("manage_application", map[string]any{"command": "update", "application": id, "rename_to": name + "-z"}); !strings.Contains(text, "renamed by its owner and administrators") {
		t.Errorf("someone else's rename answered %q", text)
	}
	if got := appState2875(t, admin, id); !strings.Contains(got, `"Acceptance 2875"`) {
		t.Errorf("a refused rename changed it: %s", got)
	}
	if _, text, _ := admin.callRaw("manage_application", map[string]any{"command": "get", "application": name}); strings.Contains(text, "this application does not exist") {
		t.Errorf("a refused rename moved the name: %s", text)
	}
}

func TestIssue2875_AnAgentsRenameOfAnApplicationRequiringApprovalWaitsOnAPerson(t *testing.T) {
	admin := connect(t)
	name, id := app2875(t, admin, "acc2875-wait-", true)
	_, text, _ := admin.callRaw("manage_application", map[string]any{"command": "update", "application": id, "rename_to": name + "-w", "reason": "dev and prod share it"})
	if !strings.Contains(text, "APPROVAL_REQUIRED: not done. An agent asks to rename application "+name+" to "+name+"-w.") {
		t.Fatalf("an agent's rename did not wait: %s", text)
	}
	request := requestIn2643(t, text)
	if _, still, _ := admin.callRaw("manage_application", map[string]any{"command": "get", "application": name}); strings.Contains(still, "this application does not exist") {
		t.Fatalf("a rename waiting on a person renamed it: %s", still)
	}
	if _, refused, _ := admin.callRaw("manage_approval", map[string]any{"command": "decide", "id": request, "decision": "approve"}); !strings.Contains(refused, "decided by a person in the portal") {
		t.Errorf("an agent's session decided the rename: %s", refused)
	}
	decideInPortal2643(t, request)
	out := admin.call("manage_application", map[string]any{"command": "update", "application": id, "rename_to": name + "-w"})
	if app, _ := out["application"].(map[string]any); app == nil || app["name"] != name+"-w" || app["id"] != id {
		t.Fatalf("the approved rename answered %v", out)
	}
}

func TestIssue2875_ARenameIsAuditedWithTheOldNameAndTheNew(t *testing.T) {
	admin := connect(t)
	name, id := app2875(t, admin, "acc2875-audit-", false)
	admin.call("manage_application", map[string]any{"command": "update", "application": name, "rename_to": name + "-a"})
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(250 * time.Millisecond) {
		for _, row := range admin.list("/api/v1/admin/audit/events?tool_name=manage_application&per_page=100") {
			ev, _ := row.(map[string]any)
			params, _ := ev["parameters"].(map[string]any)
			if params["renamed_from"] == name && params["rename_to"] == name+"-a" && params["application_id"] == id {
				if ev["user_email"] == "" || ev["user_email"] == nil {
					t.Errorf("the rename's audit row names nobody: %v", ev)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no audit row records the rename with its old name and its new one")
		}
	}
}

func TestIssue2875_TheOldAddressStopsAndItsCookiesOpenNothingTaken(t *testing.T) {
	app := newPageApp2517(t, "authenticated")
	cookie, _ := signIn2517(t, app, devAPIKey())
	who := onHost(t, app.host, http.MethodGet, "/_viewer", map[string]string{"Cookie": "page_viewer=" + cookie}, "")
	if who.status != http.StatusOK {
		t.Fatalf("the viewer cookie does not open its own application: %d %s", who.status, who.body)
	}
	app.admin.call("manage_application", map[string]any{"command": "update", "application": app.name, "rename_to": app.name + "-r"})
	t.Cleanup(func() {
		_, _, _ = app.admin.callRaw("manage_application", map[string]any{"command": "delete", "application": app.name + "-r"})
	})
	served := replicas(t)
	for _, rep := range served {
		pollUntil2518(t, func() (pageResponse, bool) {
			r := onHostAt2878(t, rep.base, app.host, http.MethodGet, "/_viewer", nil)
			return r, r.status == http.StatusNotFound
		})
	}
	// Someone else takes the old name.
	app.admin.call("manage_application", map[string]any{"command": "create", "name": app.name, "description": "took the old name"})
	t.Cleanup(func() {
		_, _, _ = app.admin.callRaw("manage_application", map[string]any{"command": "delete", "application": app.name})
	})
	for _, rep := range served {
		got := pollUntil2518(t, func() (pageResponse, bool) {
			r := onHostAt2878(t, rep.base, app.host, http.MethodGet, "/_viewer", map[string]string{"Cookie": "page_viewer=" + cookie})
			return r, r.status != http.StatusNotFound
		})
		if got.status == http.StatusOK {
			t.Errorf("%s: a cookie issued for the renamed application opened the one that took its name: %s", rep.name, got.body)
		}
	}
}

// script2875 saves a script writing one CSV output, owned by c, removed at the
// end.
func script2875(t *testing.T, c *client, name string) {
	t.Helper()
	c.saveScript(map[string]any{
		"command": "create", "name": name, "description": "Acceptance #2875",
		"source": "ROWS = [{\"region\": \"north\", \"units\": 41}]\n\ndef main():\n    \"\"\"Writes one CSV output.\"\"\"\n    platform.export(name = \"" + name + "-out\", rows = ROWS, format = \"csv\")\n",
	}, nil)
	t.Cleanup(func() {
		for _, n := range []string{name, name + "-r"} {
			_, _, _ = c.callRaw("manage_script", map[string]any{"command": "delete", "name": n})
		}
	})
}

func TestIssue2875_AScriptRenameKeepsItsIDAndItsOutputs(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	name := "acc2875-sc-" + unique1579()
	script2875(t, owner, name)
	id := scriptIDOf1579(t, owner, name)
	mustSucceed1579(t, owner, name, map[string]any{})
	asset := assetIDOf1579(t, owner, name+"-out")

	out := owner.call("manage_script", map[string]any{"command": "update", "name": name, "rename_to": name + "-r"})
	if out["id"] != id || out["name"] != name+"-r" || out["renamed_from"] != name {
		t.Fatalf("the rename answered %v", out)
	}
	if got := scriptIDOf1579(t, owner, name+"-r"); got != id {
		t.Errorf("the renamed script has id %s, want %s", got, id)
	}
	mustSucceed1579(t, owner, name+"-r", map[string]any{})
	if again := assetIDOf1579(t, owner, name+"-out"); again != asset {
		t.Errorf("the next run wrote asset %s, not a version of %s", again, asset)
	}
	versions := owner.call("manage_asset", map[string]any{"action": "list_versions", "asset_id": asset})
	if n := len(listOf2875(versions, "versions")); n < 2 {
		t.Errorf("the output has %d versions after the second run, want 2: %v", n, versions)
	}
}

func TestIssue2875_AnEndpointAnswersAtTheSameAddressAfterItsScriptIsRenamed(t *testing.T) {
	admin := connect(t)
	name := "acc2875-ep-" + unique1579()
	saveEndpointScript(t, admin, name, `def handle(req):
    """Answers JSON."""
    return {"json": {"ok": "renamed"}}
`, `{"params": {}, "caller": None}`)
	t.Cleanup(func() {
		for _, n := range []string{name, name + "-r"} {
			_, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": n})
		}
	})
	bindEndpoint(t, admin, name, "", map[string]any{"endpoint": name, "methods": []string{"GET"}, "path": "/", "auth_mode": "public"})
	admin.call("manage_script", map[string]any{"command": "update", "name": name, "rename_to": name + "-r"})
	r := endpointRequest(t, baseURL(), http.MethodGet, "/endpoints/"+name+"/", nil, "")
	if r.status != http.StatusOK || !strings.Contains(r.body, `"ok":"renamed"`) {
		t.Errorf("the endpoint after the rename: %d %s", r.status, r.body)
	}
}

func TestIssue2875_ANameAnyOtherScriptHoldsIsRefused(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	name := "acc2875-taken-" + unique1579()
	script2875(t, owner, name)
	script2875(t, peer, name+"-peer")
	_, text, _ := owner.callRaw("manage_script", map[string]any{"command": "update", "name": name, "rename_to": name + "-peer"})
	if !strings.Contains(text, "Another automation is named "+name+"-peer") {
		t.Errorf("a name another owner's script holds answered %q", text)
	}
	if _, text, _ := peer.callRaw("manage_script", map[string]any{"command": "update", "name": name, "owner_email": devOwnerEmail, "rename_to": name + "-z"}); !strings.Contains(text, "only a script's owner or an administrator") {
		t.Errorf("someone else renamed the script: %s", text)
	}
}

func TestIssue2875_ALibraryARunnableVersionLoadsIsNotRenamed(t *testing.T) {
	admin := connect(t)
	lib := "acc2875-lib-" + unique1579()
	issue1941CreateLibrary(t, admin, lib, issue1941Library(2))
	user := lib + "-user"
	admin.saveScript(map[string]any{"command": "create", "name": user, "source": issue1941Caller(lib, 1)}, nil)
	t.Cleanup(func() { _, _, _ = admin.callRaw("manage_script", map[string]any{"command": "delete", "name": user}) })
	_, text, _ := admin.callRaw("manage_script", map[string]any{"command": "update", "name": lib, "rename_to": lib + "-r"})
	if !strings.Contains(text, lib+" isn't renamed") || !strings.Contains(text, user) {
		t.Errorf("renaming a loaded library answered %q", text)
	}
	libID := scriptIDOf1579(t, admin, lib)
	status, preview := rest2559(t, key2875, http.MethodGet, "/api/v1/portal/scripts/"+libID+"/rename?to="+lib+"-r", nil)
	want2559(t, "the library's rename preview", status, http.StatusOK, preview)
	if !strings.Contains(jsonOf2875(preview["loaders"]), user) {
		t.Errorf("the preview names no loader: %v", preview)
	}
}

func TestIssue2875_ThePortalRenamesAScript(t *testing.T) {
	admin := connect(t)
	name := "acc2875-pt-" + unique1579()
	script2875(t, admin, name)
	id := scriptIDOf1579(t, admin, name)
	status, preview := rest2559(t, key2875, http.MethodGet, "/api/v1/portal/scripts/"+id+"/rename?to="+name+"-r", nil)
	want2559(t, "the script's rename preview", status, http.StatusOK, preview)
	if !strings.Contains(jsonOf2875(preview["changes"]), "script:"+name+"-r") {
		t.Errorf("the preview does not say the runs' new name: %v", preview)
	}
	status, got := rest2559(t, key2875, http.MethodPut, "/api/v1/portal/scripts/"+id+"/name", map[string]any{"name": name + "-r"})
	want2559(t, "the portal's script rename", status, http.StatusOK, got)
	if got["id"] != id || got["name"] != name+"-r" {
		t.Errorf("the portal rename answered %v", got)
	}
}
