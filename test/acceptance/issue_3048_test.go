//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3048: a project's knowledge is read inside the project. A
// reference in a page opens in the Knowledge tab's reading area, as it does on
// the Overview, with the trail of pages opened and a way back; a reference
// reads as its item's name; pages sit under the page they were placed in; and
// the knowledge pages linked to the project are listed beside its own. What a
// reader cannot open has no name and no id, in the answers and on the page.
//
// Wire forms: manage_project's command, project, title, body, page, kind,
// item, email and role are strings (page absent, and naming the page a new
// one sits under); POST /api/v1/portal/projects/{id}/knowledge takes a JSON
// object with title and body as strings and parent_page_id as a string, absent
// and present; PUT /api/v1/portal/knowledge-pages/{id} takes title, body and
// change_summary as strings and tags as an array; POST
// /api/v1/portal/knowledge-pages/refs/resolve takes urns as an array of
// strings.

const pages3048 = "/api/v1/portal/knowledge-pages/"

// world3048 is the project ui/e2e/project-pages/knowledge.spec.ts reads as
// KNOWLEDGE: led by the owner, with the peer on the team.
type world3048 struct {
	Project         string `json:"project"`
	ProjectName     string `json:"projectName"`
	Positioning     string `json:"positioning"`
	Audience        string `json:"audience"`
	Asset           string `json:"asset"`
	AssetName       string `json:"assetName"`
	ResourceName    string `json:"resourceName"`
	Site            string `json:"site"`
	LinkedName      string `json:"linkedName"`
	ClosedPage      string `json:"closedPage"`
	ClosedPageName  string `json:"closedPageName"`
	ClosedAsset     string `json:"closedAsset"`
	ClosedAssetName string `json:"closedAssetName"`

	linked, resource string
}

// add3048 adds a page to a project through manage_project, under another of
// its pages when parent is set.
func add3048(t *testing.T, c *client, project, title, body, parent string) string {
	t.Helper()
	args := map[string]any{"command": "add_page", "project": project, "title": title, "body": body}
	if parent != "" {
		args["page"] = parent
	}
	id := asString(c.call("manage_project", args)["page_id"])
	if id == "" {
		t.Fatalf("add_page answered no id for %s", title)
	}
	return id
}

// assetName3048 is an asset's name.
func assetName3048(t *testing.T, c *client, id string) string {
	t.Helper()
	status, asset := c.rest(http.MethodGet, "/api/v1/portal/assets/"+id, http.NoBody)
	name := asString(asset["name"])
	if status != http.StatusOK || name == "" {
		t.Fatalf("reading asset %s: %d %v", id, status, asset)
	}
	return name
}

// newWorld3048 makes the project, with the peer on its team as role.
func newWorld3048(t *testing.T, role string) *world3048 {
	t.Helper()
	admin, owner, peer := connect(t), connectAs(t, keyOwner2892), connectAs(t, keyPeer2892)
	stamp := unique1579()
	w := &world3048{LinkedName: "House style " + stamp, ClosedPageName: "Private findings " + stamp, ResourceName: "acc-3048 plan " + stamp}

	// What the peer can open.
	w.Asset = asset3002(t, peer, "open")
	w.AssetName = assetName3048(t, peer, w.Asset)
	w.resource = asString(peer.call("manage_resource", map[string]any{
		"action": "create", "filename": "plan-" + stamp + ".txt", "display_name": w.ResourceName, "path": "acc-3048",
		"description": "Acceptance #3048", "content": "the plan", "content_type": "text/plain", "tags": []any{"acc-3048"},
	})["resource_id"])
	if w.resource == "" {
		t.Fatal("manage_resource create answered no resource_id")
	}
	t.Cleanup(func() { peer.rest(http.MethodDelete, "/api/v1/resources/"+w.resource, http.NoBody) })
	w.Site = newSite2604(t, keyPeer2604, "acc3048-").name
	status, linked := admin.rest(http.MethodPost, strings.TrimSuffix(pages3048, "/"), jsonBody(t, map[string]any{
		"title": w.LinkedName, "body": "Write plainly.", "force_new": true,
	}))
	if w.linked = asString(linked["id"]); w.linked == "" {
		t.Fatalf("saving the page to link: %d %v", status, linked)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, pages3048+w.linked, http.NoBody) })

	// What only the owner can: a page of another project, and their asset.
	other := project2892(t, owner, "Closed", "")
	w.ClosedPage = add3048(t, owner, other, w.ClosedPageName, "Not for the team.", "")
	w.ClosedAsset = asset3002(t, owner, "closed")
	w.ClosedAssetName = assetName3048(t, owner, w.ClosedAsset)

	w.Project = project2892(t, owner, "Website", "")
	for _, id := range []string{w.linked, w.ClosedPage} {
		owner.call("manage_project", map[string]any{"command": "link", "project": w.Project, "kind": "knowledge_page", "item": id})
	}
	w.Positioning = add3048(t, owner, w.Project, "Positioning", "Who it is for.", "")
	w.Audience = add3048(t, owner, w.Project, "Audience notes", "What people told us.", w.Positioning)
	write3048(t, owner, w.Positioning, "Positioning", "Who it is for, from mcp:knowledge_page:"+w.Audience+". It runs on [the site](/portal/sites/"+w.Site+").")

	view := owner.call("manage_project", map[string]any{"command": "get", "project": w.Project})
	w.ProjectName = asString(view["name"])
	brief, _ := view["brief"].(map[string]any)
	write3048(t, owner, asString(brief["id"]), "About the launch", strings.Join([]string{
		"Start with mcp:knowledge_page:" + w.Positioning + " and [how we talk](/portal/knowledge/pages/" + w.Positioning + ").",
		"The mockup is mcp:asset:" + w.Asset + " and the plan is mcp:resource:" + w.resource + ".",
		"The research is mcp:knowledge_page:" + w.ClosedPage + " and mcp:asset:" + w.ClosedAsset + ".",
		"Booking is run by [the vendor](https://example.com/booking).",
	}, "\n\n"))
	owner.call("manage_project", map[string]any{"command": "set_member", "project": w.Project, "email": emailPeer2892, "role": role})
	return w
}

// write3048 saves a page's title and body through the editor's route.
func write3048(t *testing.T, c *client, id, title, body string) {
	t.Helper()
	status, got := c.rest(http.MethodPut, pages3048+id, jsonBody(t, map[string]any{
		"title": title, "body": body, "tags": []string{}, "change_summary": "Acceptance #3048.",
	}))
	if status != http.StatusOK {
		t.Fatalf("writing %s: %d %v", title, status, got)
	}
}

// noneOf3048 fails when an answer carries what the reader cannot open. ids is
// false for an answer that repeats the request, or a body the author wrote.
func (w *world3048) noneOf3048(t *testing.T, where string, answer any, ids bool) {
	t.Helper()
	closed := []string{w.ClosedPageName, w.ClosedAssetName}
	if ids {
		closed = append(closed, w.ClosedPage, w.ClosedAsset)
	}
	text := text2892(answer)
	for _, v := range closed {
		if strings.Contains(text, v) {
			t.Errorf("%s carries %q, which the reader cannot open: %s", where, v, text)
		}
	}
}

// TestIssue3048_AMemberReadsTheProjectsKnowledgeInside: every reading case,
// in the browser, as a Member of the team.
func TestIssue3048_AMemberReadsTheProjectsKnowledgeInside(t *testing.T) {
	w := newWorld3048(t, "member")
	for _, grep := range []string{
		"references open two deep in the reading area",
		"an asset, a resource and a portal address open in place",
		"home is the page the reader started from",
		"the brief on the Overview opens the same way",
		"references read as names",
		"on a phone the list folds away",
		// These two change the pages, so they run last.
		"the list nests pages, lists linked ones",
		"a Member edits a page reached through a link",
	} {
		projectBrowser3047(t, grep, keyPeer2892, "KNOWLEDGE", w)
	}
}

// TestIssue3048_AViewerIsNotOfferedEdit: a Viewer reads the same pages and is
// offered neither Edit nor New page, and the route refuses their save.
func TestIssue3048_AViewerIsNotOfferedEdit(t *testing.T) {
	w := newWorld3048(t, "viewer")
	projectBrowser3047(t, "a Viewer is not offered Edit", keyPeer2892, "KNOWLEDGE", w)
	peer := connectAs(t, keyPeer2892)
	if status, got := peer.rest(http.MethodPost, "/api/v1/portal/projects/"+w.Project+"/knowledge",
		jsonBody(t, map[string]any{"title": "Refused", "body": "", "parent_page_id": w.Positioning})); status/100 == 2 {
		t.Errorf("a Viewer added a page: %d %v", status, got)
	}
}

// TestIssue3048_WhatTheReaderCannotOpenHasNoNameOrID: the linked page a
// reader can open is in the project's read and the one they cannot is not;
// references to what they cannot open resolve to no name; and its address
// answers as one that does not exist.
func TestIssue3048_WhatTheReaderCannotOpenHasNoNameOrID(t *testing.T) {
	w := newWorld3048(t, "member")
	peer := connectAs(t, keyPeer2892)
	base := "/api/v1/portal/projects/" + w.Project

	status, view := peer.rest(http.MethodGet, base, http.NoBody)
	items, _ := view["items"].(map[string]any)
	if status != http.StatusOK || !strings.Contains(text2892(items["knowledge_page"]), w.LinkedName) {
		t.Errorf("the linked page the reader can open is not listed: %d %v", status, items)
	}
	w.noneOf3048(t, "the project's linked items", items, true)
	status, list := peer.rest(http.MethodGet, base+"/knowledge", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing the project's pages: %d %v", status, list)
	}
	w.noneOf3048(t, "the project's pages", list, true)
	tool := peer.call("manage_project", map[string]any{"command": "knowledge", "project": w.Project})
	w.noneOf3048(t, "manage_project knowledge", tool, true)

	status, refs := peer.rest(http.MethodPost, pages3048+"refs/resolve", jsonBody(t, map[string]any{"urns": []string{
		"mcp:knowledge_page:" + w.ClosedPage, "mcp:asset:" + w.ClosedAsset,
		"mcp:knowledge_page:" + w.Positioning, "mcp:asset:" + w.Asset, "mcp:resource:" + w.resource,
	}}))
	if status != http.StatusOK {
		t.Fatalf("resolving the brief's references: %d %v", status, refs)
	}
	w.noneOf3048(t, "the resolved references", refs, false)
	for _, name := range []string{"Positioning", w.AssetName, w.ResourceName} {
		if !strings.Contains(text2892(refs), name) {
			t.Errorf("the references do not name %q: %v", name, refs)
		}
	}

	for _, path := range []string{base + "/knowledge/" + w.ClosedPage, pages3048 + w.ClosedPage, "/api/v1/portal/assets/" + w.ClosedAsset} {
		status, got := peer.rest(http.MethodGet, path, http.NoBody)
		if status/100 == 2 {
			t.Errorf("%s opened for someone who cannot open it: %v", path, got)
		}
		w.noneOf3048(t, path, got, false)
	}
}

// TestIssue3048_APageSitsUnderAnother: a page placed under another is listed
// with it, through the portal and manage_project; a page is placed only under
// one of the project's own, and another project's page and one that does not
// exist are refused in the same words, with nothing made.
func TestIssue3048_APageSitsUnderAnother(t *testing.T) {
	w := newWorld3048(t, "member")
	peer := connectAs(t, keyPeer2892)
	route := "/api/v1/portal/projects/" + w.Project + "/knowledge"
	status, made := peer.rest(http.MethodPost, route, jsonBody(t, map[string]any{"title": "Competitors", "body": "", "parent_page_id": w.Positioning}))
	if status != http.StatusCreated {
		t.Fatalf("adding a page under another: %d %v", status, made)
	}
	parents := parents3048(t, peer, route)
	for _, id := range []string{w.Audience, asString(made["id"])} {
		if parents[id] != w.Positioning {
			t.Errorf("page %s is listed under %q, want %s", id, parents[id], w.Positioning)
		}
	}
	if parent, ok := parents[w.Positioning]; !ok || parent != "" {
		t.Errorf("the top page is listed under %q", parent)
	}

	var said []string
	for _, parent := range []string{w.ClosedPage, w.linked, "kp_does_not_exist"} {
		status, got := peer.rest(http.MethodPost, route, jsonBody(t, map[string]any{"title": "Misplaced", "body": "", "parent_page_id": parent}))
		if status != http.StatusBadRequest || strings.Contains(text2892(got), parent) {
			t.Errorf("placing a page under %s: %d %v", parent, status, got)
		}
		said = append(said, text2892(got))
		tool := refused2892(t, peer, map[string]any{"command": "add_page", "project": w.Project, "title": "Misplaced", "body": "x", "page": parent})
		if !strings.Contains(tool, "one of the project's own pages") || strings.Contains(tool, parent) {
			t.Errorf("manage_project's refusal of %s: %s", parent, tool)
		}
	}
	if len(slices.Compact(said)) != 1 {
		t.Errorf("the refusals tell a closed page from one that does not exist: %v", said)
	}
	if after := parents3048(t, peer, route); len(after) != len(parents) {
		t.Errorf("a refused page was made: %d pages, was %d", len(after), len(parents))
	}
}

// parents3048 is the page each of the project's pages sits under, "" for none.
func parents3048(t *testing.T, c *client, route string) map[string]string {
	t.Helper()
	status, list := c.rest(http.MethodGet, route, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("listing the project's pages: %d %v", status, list)
	}
	out := map[string]string{}
	rows, _ := list["pages"].([]any)
	for _, raw := range rows {
		p, _ := raw.(map[string]any)
		out[asString(p["id"])] = asString(p["parent_page_id"])
	}
	return out
}

// TestIssue3048_EveryPageIsListed: a project of more pages than one read of
// the store answers lists every one, the brief first.
func TestIssue3048_EveryPageIsListed(t *testing.T) {
	owner := connectAs(t, keyOwner2892)
	project := project2892(t, owner, "Long", "")
	const added = 23
	want := []string{}
	for i := range added {
		want = append(want, add3048(t, owner, project, fmt.Sprintf("Page %02d", i), "One of many.", ""))
	}
	status, list := owner.rest(http.MethodGet, "/api/v1/portal/projects/"+project+"/knowledge", http.NoBody)
	rows, _ := list["pages"].([]any)
	if status != http.StatusOK || len(rows) != added+1 {
		t.Fatalf("the project lists %d pages, want its brief and the %d added: %d", len(rows), added, status)
	}
	if first, _ := rows[0].(map[string]any); first["title"] != "About "+asString(owner.call("manage_project", map[string]any{"command": "get", "project": project})["name"]) {
		t.Errorf("the brief is not first: %v", first["title"])
	}
	for _, id := range want {
		if !strings.Contains(text2892(rows), id) {
			t.Errorf("page %s is not listed", id)
		}
	}
}
