//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Issue #2505: a saved view is a named set of filters over assets (tags,
// status, author, content type, collection, dates, and the table or API an
// asset was built from) that keeps itself current. It stores the filters, not
// the assets, and is run for the person opening it under the same reach rule
// as the portal's listing (#2500): a member of a persona a view is shared with
// sees the matching assets they can open, never an asset that matches but is
// its owner's alone, and every count and board column counts only those. A
// viewer share reads and runs a view; an editor share also changes its
// filters. manage_asset's list_views and run_view return the rows the portal
// shows the same person.
//
// Wire forms: POST /api/v1/portal/views takes a JSON object (name a string,
// filters an object whose tags is an array of strings and status,
// source_connection and source_target strings, layout a string); PATCH
// /api/v1/portal/views/{id} takes the same object with every field optional;
// POST /api/v1/portal/views/{id}/shares takes {shared_with_persona,
// permission} as strings; GET /api/v1/portal/views/{id}/run takes limit and
// offset as query numbers; manage_asset's action and view_id are strings and
// limit a number.

// fixture2505 is an owner (the administrator), a persona and a member of it,
// and a tag no other test's asset carries.
type fixture2505 struct {
	owner, member *client
	persona, tag  string
	stamp         int64
}

func newFixture2505(t *testing.T) *fixture2505 {
	t.Helper()
	admin := connect(t)
	stamp := time.Now().UnixNano()
	persona := fmt.Sprintf("acc-2505-%d", stamp)
	role := persona + "_member"
	body := map[string]any{
		"name": persona, "display_name": "Acceptance 2505", "roles": []any{role}, "priority": 10,
		"allow_tools": []any{"*"}, "allow_connections": []any{"*"},
	}
	if status, out := admin.rest(http.MethodPost, "/api/v1/admin/personas", jsonBody(t, body)); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("creating persona %s: %d %v", persona, status, out)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/personas/"+persona, http.NoBody) })
	return &fixture2505{
		owner: admin, member: issue2089Key(t, admin, persona+"-member", role),
		persona: persona, tag: fmt.Sprintf("acc2505-%d", stamp), stamp: stamp,
	}
}

// asset saves an asset as the owner with the fixture's tag and status, shared
// with the persona when shared is true, and returns its id and name.
func (f *fixture2505) asset(t *testing.T, label, status string, shared bool) (id, name string) {
	t.Helper()
	name = fmt.Sprintf("acc2505 %s %d", label, f.stamp)
	id = saveAsset2502(t, f.owner, name, "text/html", "<p>"+name+"</p>", map[string]any{
		"tags": []any{f.tag}, "status": status,
	})
	if shared {
		f.sharePersona(t, id)
	}
	return id, name
}

func (f *fixture2505) sharePersona(t *testing.T, assetID string) {
	t.Helper()
	if status, out := f.owner.rest(http.MethodPost, "/api/v1/portal/assets/"+assetID+"/shares", jsonBody(t, map[string]any{
		"shared_with_persona": f.persona, "permission": "viewer",
	})); status != http.StatusCreated {
		t.Fatalf("sharing %s with the persona: %d %v", assetID, status, out)
	}
}

// view saves a view as c and returns its id.
func view2505(t *testing.T, c *client, body map[string]any) string {
	t.Helper()
	status, out := c.rest(http.MethodPost, "/api/v1/portal/views", jsonBody(t, body))
	id, _ := out["id"].(string)
	if status != http.StatusCreated || id == "" {
		t.Fatalf("saving a view: %d %v", status, out)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/portal/views/"+id, http.NoBody) })
	return id
}

func (f *fixture2505) shareView(t *testing.T, viewID, permission string) {
	t.Helper()
	if status, out := f.owner.rest(http.MethodPost, "/api/v1/portal/views/"+viewID+"/shares", jsonBody(t, map[string]any{
		"shared_with_persona": f.persona, "permission": permission,
	})); status != http.StatusCreated {
		t.Fatalf("sharing the view with the persona as %s: %d %v", permission, status, out)
	}
}

// run2505 runs a view through the portal as c: the raw body, to search for
// what must not be there, and the ids of its rows.
func run2505(t *testing.T, c *client, viewID string) (body string, ids []string, groups map[string]any) {
	t.Helper()
	status, raw := c.restText("/api/v1/portal/views/" + viewID + "/run?limit=200")
	if status != http.StatusOK {
		t.Fatalf("running the view: %d %.300s", status, raw)
	}
	var out struct {
		Data   []map[string]any `json:"data"`
		Groups map[string]any   `json:"groups"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decoding the run: %v", err)
	}
	for _, row := range out.Data {
		id, _ := row["id"].(string)
		ids = append(ids, id)
	}
	return raw, ids, out.Groups
}

func TestIssue2505_AMemberSeesOnlyTheMatchingAssetsTheyCanOpen(t *testing.T) {
	f := newFixture2505(t)
	shared, _ := f.asset(t, "shared match", "deprecated", true)
	private, privateName := f.asset(t, "private match", "deprecated", false)
	other, _ := f.asset(t, "shared other status", "published", true)

	viewID := view2505(t, f.owner, map[string]any{
		"name": "Deprecated " + f.tag, "layout": "board_status",
		"filters": map[string]any{"tags": []any{f.tag}, "status": "deprecated"},
	})
	f.shareView(t, viewID, "viewer")

	body, ids, groups := run2505(t, f.member, viewID)
	if !slices.Contains(ids, shared) {
		t.Errorf("the member's run does not list the shared matching asset: %v", ids)
	}
	if strings.Contains(body, private) || strings.Contains(body, privateName) {
		t.Errorf("the member's run names the owner's private asset that matches the filters: %.400s", body)
	}
	if slices.Contains(ids, other) {
		t.Errorf("the member's run lists an asset the status filter excludes: %v", ids)
	}
	statuses, _ := groups["statuses"].([]any)
	for _, s := range statuses {
		m, _ := s.(map[string]any)
		if m["value"] == "deprecated" && m["count"] != float64(1) {
			t.Errorf("the board counts the member cannot open: %v", m)
		}
	}

	// The owner, running the same view, sees both matching assets.
	_, ownerIDs, _ := run2505(t, f.owner, viewID)
	if !slices.Contains(ownerIDs, shared) || !slices.Contains(ownerIDs, private) {
		t.Errorf("the owner's run does not list both matching assets: %v", ownerIDs)
	}

	// Someone the view is not shared with cannot open it.
	if status, _ := connectAs(t, devPeerAPIKey).rest(http.MethodGet, "/api/v1/portal/views/"+viewID, http.NoBody); status != http.StatusNotFound {
		t.Errorf("a person the view is not shared with opening it: %d, want 404", status)
	}
}

func TestIssue2505_ANewMatchingAssetAppearsWithoutEditingTheView(t *testing.T) {
	f := newFixture2505(t)
	first, _ := f.asset(t, "first", "deprecated", true)
	viewID := view2505(t, f.owner, map[string]any{
		"name": "Live " + f.tag, "filters": map[string]any{"tags": []any{f.tag}, "status": "deprecated"},
	})
	f.shareView(t, viewID, "viewer")
	if _, ids, _ := run2505(t, f.member, viewID); !slices.Contains(ids, first) {
		t.Fatalf("the view does not list the first asset: %v", ids)
	}

	later, _ := f.asset(t, "later", "deprecated", true)
	if _, ids, _ := run2505(t, f.member, viewID); !slices.Contains(ids, later) || !slices.Contains(ids, first) {
		t.Errorf("an asset saved after the view does not appear in it: %v", ids)
	}
}

func TestIssue2505_AProvenanceFilterFindsAssetsBuiltFromTheTable(t *testing.T) {
	f := newFixture2505(t)
	// The query and the save run in one session, so the asset's provenance
	// names the table.
	f.owner.call("trino_query", map[string]any{
		"connection": scratchConnection,
		"sql":        "SELECT count(*) AS n FROM information_schema.schemata",
		"purpose":    "Acceptance 2505: an asset built from a table.",
	})
	built, _ := f.asset(t, "built from schemata", "published", false)
	// A fresh session's asset carries no query in its provenance.
	plainName := fmt.Sprintf("acc2505 plain %d", f.stamp)
	plain := saveAsset2502(t, connect(t), plainName, "text/html", "<p>plain</p>", map[string]any{"tags": []any{f.tag}})

	viewID := view2505(t, f.owner, map[string]any{
		"name": "Built from schemata " + f.tag,
		"filters": map[string]any{
			"tags": []any{f.tag}, "source_connection": scratchConnection, "source_target": "information_schema.schemata",
		},
	})
	_, ids, _ := run2505(t, f.owner, viewID)
	if !slices.Contains(ids, built) {
		t.Errorf("the provenance filter does not find the asset built from the table: %v", ids)
	}
	if slices.Contains(ids, plain) {
		t.Errorf("the provenance filter finds an asset no query built: %v", ids)
	}

	// The same filter on the asset listing.
	status, raw := f.owner.restText("/api/v1/portal/assets?tag=" + f.tag + "&source_target=schemata&limit=200")
	if status != http.StatusOK || !strings.Contains(raw, built) || strings.Contains(raw, plain) {
		t.Errorf("the listing's source filter: %d %.400s", status, raw)
	}
}

// listedShares2505 is the shares c's Views list carries on one view's row.
func listedShares2505(t *testing.T, c *client, viewID string) []map[string]any {
	t.Helper()
	status, raw := c.restText("/api/v1/portal/views")
	var out struct {
		Views []struct {
			ID     string           `json:"id"`
			Shares []map[string]any `json:"shares"`
		} `json:"views"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("listing views: %d %.300s", status, raw)
	}
	for _, v := range out.Views {
		if v.ID == viewID {
			return v.Shares
		}
	}
	t.Fatalf("the view is not listed: %.300s", raw)
	return nil
}

func TestIssue2505_AViewerCannotChangeTheFiltersAnEditorCan(t *testing.T) {
	f := newFixture2505(t)
	viewID := view2505(t, f.owner, map[string]any{
		"name": "Shared " + f.tag, "filters": map[string]any{"tags": []any{f.tag}},
	})
	f.shareView(t, viewID, "viewer")
	// The owner's Views list says who the view reaches; the member's does not.
	if shares := listedShares2505(t, f.owner, viewID); len(shares) != 1 || shares[0]["shared_with_persona"] != f.persona {
		t.Errorf("the owner's list row does not name the persona: %v", shares)
	}
	if shares := listedShares2505(t, f.member, viewID); shares != nil {
		t.Errorf("the member's list row names who else the view reaches: %v", shares)
	}
	change := map[string]any{"filters": map[string]any{"tags": []any{f.tag}, "status": "published"}}
	if status, out := f.member.rest(http.MethodPatch, "/api/v1/portal/views/"+viewID, jsonBody(t, change)); status != http.StatusForbidden {
		t.Errorf("a viewer changing the filters: %d %v, want 403", status, out)
	}
	_, read := f.owner.rest(http.MethodGet, "/api/v1/portal/views/"+viewID, http.NoBody)
	if filters, _ := read["filters"].(map[string]any); filters["status"] != nil {
		t.Errorf("a viewer's refused change was saved: %v", filters)
	}
	// A viewer cannot delete it or see its shares either.
	if status, _ := f.member.rest(http.MethodDelete, "/api/v1/portal/views/"+viewID, http.NoBody); status != http.StatusForbidden {
		t.Errorf("a viewer deleting the view: %d, want 403", status)
	}

	f.shareView(t, viewID, "editor")
	status, out := f.member.rest(http.MethodPatch, "/api/v1/portal/views/"+viewID, jsonBody(t, change))
	if status != http.StatusOK {
		t.Fatalf("an editor changing the filters: %d %v", status, out)
	}
	if filters, _ := out["filters"].(map[string]any); filters["status"] != "published" {
		t.Errorf("the editor's change is not saved: %v", out)
	}
	if status, _ := f.member.rest(http.MethodPost, "/api/v1/portal/views/"+viewID+"/shares", jsonBody(t, map[string]any{"everyone": true})); status != http.StatusForbidden {
		t.Errorf("an editor sharing the view: %d, want 403", status)
	}
}

func TestIssue2505_TheAgentRunsAViewAndGetsThePortalsRows(t *testing.T) {
	f := newFixture2505(t)
	shared, _ := f.asset(t, "agent shared", "deprecated", true)
	private, privateName := f.asset(t, "agent private", "deprecated", false)
	viewID := view2505(t, f.owner, map[string]any{
		"name": "Agent " + f.tag, "filters": map[string]any{"tags": []any{f.tag}},
	})
	f.shareView(t, viewID, "viewer")

	listed := f.member.call("manage_asset", map[string]any{"action": "list_views"})
	raw, _ := json.Marshal(listed)
	if !strings.Contains(string(raw), viewID) {
		t.Errorf("list_views does not list the view shared with the member: %.300s", raw)
	}

	_, portalIDs, _ := run2505(t, f.member, viewID)
	_, text, err := f.member.callRaw("manage_asset", map[string]any{"action": "run_view", "view_id": viewID, "limit": 200})
	if err != nil {
		t.Fatalf("run_view: %v", err)
	}
	if strings.Contains(text, private) || strings.Contains(text, privateName) {
		t.Errorf("run_view names the owner's private asset: %.400s", text)
	}
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decoding run_view: %v %.300s", err, text)
	}
	var agentIDs []string
	for _, row := range out.Data {
		id, _ := row["id"].(string)
		agentIDs = append(agentIDs, id)
	}
	if !slices.Equal(agentIDs, portalIDs) || !slices.Contains(agentIDs, shared) {
		t.Errorf("run_view returned %v, the portal shows the member %v", agentIDs, portalIDs)
	}
}
