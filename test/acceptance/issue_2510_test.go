//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Issue #2510: a published version readers see while editors continue. An
// asset at version 5 whose version 3 is published: a viewer-share recipient,
// a persona-share member and an anonymous share-link viewer each read version
// 3 from every content route (the content route, the version route, the
// signed content URL, the share link's content, manage_asset get_content) and
// are refused version 5 by number; the owner reads version 5 and is told it is
// newer than the published one; Publish latest serves version 5 to readers;
// Stop pinning serves the newest to everyone. Publishing marks an asset with
// no status Published, never overrides Deprecated, and Stop pinning leaves the
// status alone. An asset in a released application keeps its release's
// version and cannot be published. manage_asset publish_version and unpublish
// are called through the MCP client.
//
// Wire forms: manage_asset publish_version takes asset_id as a string and
// version as a JSON number, and is also sent with version omitted (the
// newest); unpublish takes asset_id as a string. The portal's PUT
// published-version takes a JSON object {"version": <number>}, and Publish
// latest and Stop pinning take no body. version is an integer in the schema,
// so no string form is admitted.

const issue2510Path = "/api/v1/portal/assets/"

// fiveVersions saves a markdown asset and writes it four more times, each
// version's body naming its number.
func fiveVersions(t *testing.T, c *client) string {
	t.Helper()
	saved := c.call("save_asset", map[string]any{
		"name": fmt.Sprintf("acc-2510 %s", unique1579()), "content_type": "text/markdown",
		"content": "# Report\n\nversion-1\n", "description": "Acceptance #2510.",
	})
	assetID, _ := saved["asset_id"].(string)
	if assetID == "" {
		t.Fatalf("save_asset: %v", saved)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": assetID}) })
	for n := 2; n <= 5; n++ {
		c.call("manage_asset", map[string]any{
			"action": "update", "asset_id": assetID, "content": fmt.Sprintf("# Report\n\nversion-%d\n", n),
		})
	}
	_, a := c.rest(http.MethodGet, issue2510Path+assetID, http.NoBody)
	if number(t, a, "current_version") != 5 {
		t.Fatalf("the asset is at version %v, want 5", a["current_version"])
	}
	return assetID
}

// issue2510Readers are the three kinds of reader the ticket names.
type issue2510Readers struct {
	viewer, member issue2241Member
	linkPath       string // the share link's path, opened with no session
}

func newIssue2510Readers(t *testing.T, owner *client, assetID string) issue2510Readers {
	t.Helper()
	r := issue2510Readers{
		viewer: newIssue2241Member(t, owner, "2510-viewer", nil),
		member: newIssue2241Member(t, owner, "2510-member", nil),
	}
	shareAs(t, owner, assetID, r.viewer, "viewer")
	if status, out := owner.rest(http.MethodPost, issue2510Path+assetID+"/shares", jsonBody(t, map[string]any{
		"shared_with_persona": r.member.persona, "permission": "viewer", "notify": false,
	})); status != http.StatusCreated {
		t.Fatalf("sharing with the persona: %d %v", status, out)
	}
	link := owner.call("manage_asset", map[string]any{
		"action": "share", "asset_id": assetID, "access_mode": "public", "expires_in": "1h",
	})
	url, _ := link["share_url"].(string)
	r.linkPath = viewPath(t, url)
	return r
}

// readsVersion asserts every content route a signed-in reader uses answers
// version want and refuses version refused by number.
func readsVersion(t *testing.T, base, assetID, key string, want, refused int) {
	t.Helper()
	marker := fmt.Sprintf("version-%d", want)
	p := issue2510Path + assetID
	if status, body := rawGet(t, base, p+"/content", key); status != http.StatusOK || !strings.Contains(string(body), marker) {
		t.Errorf("content: %d %.80s, want %s", status, body, marker)
	}
	if status, body := rawGet(t, base, fmt.Sprintf("%s/versions/%d/content", p, want), key); status != http.StatusOK || !strings.Contains(string(body), marker) {
		t.Errorf("version %d by number: %d %.80s", want, status, body)
	}
	if refused > 0 {
		for _, path := range []string{
			fmt.Sprintf("%s/versions/%d/content", p, refused),
			fmt.Sprintf("%s/content-url?version=%d&ttl=60", p, refused),
		} {
			if status, body := rawGet(t, base, path, key); status != http.StatusForbidden {
				t.Errorf("%s: %d, want 403 (%.120s)", path, status, body)
			}
		}
	}
	status, raw := rawGet(t, base, p+"/content-url?ttl=60", key)
	var minted struct {
		Path    string `json:"path"`
		Version int    `json:"version"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &minted) != nil || minted.Version != want {
		t.Fatalf("minting a content URL: %d %.200s, want version %d", status, raw, want)
	}
	if status, body := rawGet(t, base, minted.Path, ""); status != http.StatusOK || !strings.Contains(string(body), marker) {
		t.Errorf("the signed content URL: %d %.80s", status, body)
	}
}

// linkReads asserts the share link's content is version want.
func linkReads(t *testing.T, base, linkPath string, want int) {
	t.Helper()
	if status, body := rawGet(t, base, linkPath+"/content", ""); status != http.StatusOK || !strings.Contains(string(body), fmt.Sprintf("version-%d", want)) {
		t.Errorf("the share link's content: %d %.80s, want version-%d", status, body, want)
	}
}

// mcpReads asserts manage_asset get_content answers version want.
func mcpReads(t *testing.T, c *client, assetID string, want int) {
	t.Helper()
	got := c.call("manage_asset", map[string]any{"action": "get_content", "asset_id": assetID})
	if content, _ := got["content"].(string); !strings.Contains(content, fmt.Sprintf("version-%d", want)) {
		t.Errorf("get_content: %.120s, want version-%d", content, want)
	}
}

// TestIssue2510_ReadersSeeThePublishedVersionEditorsTheNewest is the ticket's
// first acceptance sentence, and its Publish latest and Stop pinning.
func TestIssue2510_ReadersSeeThePublishedVersionEditorsTheNewest(t *testing.T) {
	owner := connect(t)
	assetID := fiveVersions(t, owner)
	r := newIssue2510Readers(t, owner, assetID)

	pub := owner.call("manage_asset", map[string]any{"action": "publish_version", "asset_id": assetID, "version": 3})
	if number(t, pub, "published_version") != 3 || pub["newer_than_published"] != true {
		t.Fatalf("publish_version 3: %v", pub)
	}

	for name, key := range map[string]string{"a viewer share": r.viewer.key, "a persona share": r.member.key} {
		t.Run(name, func(t *testing.T) { readsVersion(t, owner.base, assetID, key, 3, 5) })
	}
	mcpReads(t, r.viewer.client, assetID, 3)
	mcpReads(t, r.member.client, assetID, 3)
	linkReads(t, owner.base, r.linkPath, 3)

	readsVersion(t, owner.base, assetID, owner.apiKey, 5, 0)
	mcpReads(t, owner, assetID, 5)
	got := owner.call("manage_asset", map[string]any{"action": "get", "asset_id": assetID})
	if got["newer_than_published"] != true || number(t, got, "published_version") != 3 {
		t.Errorf("the owner's get does not say version 5 is newer than the published 3: %v", got)
	}

	// Publish latest, through the portal route the Publish latest button calls.
	if status, out := owner.rest(http.MethodPost, issue2510Path+assetID+"/published-version/latest", http.NoBody); status != http.StatusOK || number(t, out, "published_version") != 5 {
		t.Fatalf("Publish latest: %d %v", status, out)
	}
	readsVersion(t, owner.base, assetID, r.viewer.key, 5, 0)
	linkReads(t, owner.base, r.linkPath, 5)

	// The portal's PUT, then Stop pinning through manage_asset unpublish.
	if status, out := owner.rest(http.MethodPut, issue2510Path+assetID+"/published-version", jsonBody(t, map[string]any{"version": 2})); status != http.StatusOK {
		t.Fatalf("PUT published-version: %d %v", status, out)
	}
	readsVersion(t, owner.base, assetID, r.member.key, 2, 5)
	un := owner.call("manage_asset", map[string]any{"action": "unpublish", "asset_id": assetID})
	if number(t, un, "published_version") != 0 {
		t.Fatalf("unpublish: %v", un)
	}
	readsVersion(t, owner.base, assetID, r.viewer.key, 5, 0)

	// manage_asset publish_version with no version publishes the newest.
	latest := owner.call("manage_asset", map[string]any{"action": "publish_version", "asset_id": assetID})
	if number(t, latest, "published_version") != 5 {
		t.Errorf("publish_version with no version: %v", latest)
	}
}

// TestIssue2510_OnlyTheOwnerAndEditorsPublish: a viewer is refused through
// both surfaces; an editor publishes.
func TestIssue2510_OnlyTheOwnerAndEditorsPublish(t *testing.T) {
	owner := connect(t)
	assetID := fiveVersions(t, owner)
	r := newIssue2510Readers(t, owner, assetID)
	if status, _ := r.viewer.client.rest(http.MethodPut, issue2510Path+assetID+"/published-version", jsonBody(t, map[string]any{"version": 3})); status != http.StatusForbidden {
		t.Errorf("a viewer's PUT: %d, want 403", status)
	}
	if _, text, _ := r.viewer.client.callRaw("manage_asset", map[string]any{"action": "publish_version", "asset_id": assetID}); !strings.Contains(text, "only the owner, an administrator or an editor") {
		t.Errorf("a viewer's publish_version: %.200s", text)
	}
	editor := newIssue2241Member(t, owner, "2510-editor", nil)
	shareAs(t, owner, assetID, editor, "editor")
	pub := editor.client.call("manage_asset", map[string]any{"action": "publish_version", "asset_id": assetID, "version": 4})
	if number(t, pub, "published_version") != 4 {
		t.Errorf("an editor's publish_version: %v", pub)
	}
	mcpReads(t, editor.client, assetID, 5)
	readsVersion(t, owner.base, assetID, r.viewer.key, 4, 5)
}

// TestIssue2510_PublishingMarksTheAssetPublished: an asset with no status
// reads Published after a publish; Stop pinning leaves it; a Deprecated asset
// stays Deprecated.
func TestIssue2510_PublishingMarksTheAssetPublished(t *testing.T) {
	owner := connect(t)
	assetID := fiveVersions(t, owner)
	statusOf := func() string {
		_, a := owner.rest(http.MethodGet, issue2510Path+assetID, http.NoBody)
		st, _ := a["status"].(map[string]any)
		v, _ := st["value"].(string)
		return v
	}
	if got := statusOf(); got != "" {
		t.Fatalf("a new asset has status %q", got)
	}
	owner.call("manage_asset", map[string]any{"action": "publish_version", "asset_id": assetID, "version": 3})
	if got := statusOf(); got != "published" {
		t.Errorf("after a publish the status is %q, want published", got)
	}
	owner.call("manage_asset", map[string]any{"action": "unpublish", "asset_id": assetID})
	if got := statusOf(); got != "published" {
		t.Errorf("Stop pinning changed the status to %q", got)
	}
	owner.call("manage_asset", map[string]any{"action": "update", "asset_id": assetID, "status": "deprecated", "status_note": "replaced"})
	owner.call("manage_asset", map[string]any{"action": "publish_version", "asset_id": assetID})
	if got := statusOf(); got != "deprecated" {
		t.Errorf("publishing a deprecated asset changed its status to %q", got)
	}
	status, raw := rawGet(t, owner.base, issue2510Path+assetID+"/status/history", owner.apiKey)
	if status != http.StatusOK || !strings.Contains(string(raw), `"kind":"published"`) {
		t.Errorf("the asset's history does not record the publish: %d %.300s", status, raw)
	}
}

// TestIssue2510_AReleasedAssetKeepsItsReleaseVersion: an asset in a released
// application is served its release's version, and publishing it is refused.
func TestIssue2510_AReleasedAssetKeepsItsReleaseVersion(t *testing.T) {
	s := newShop2411(t)
	s.admin.call("manage_asset", map[string]any{"action": "update", "asset_id": s.asset, "content": "<h1>v2</h1>"})
	_, text, _ := s.admin.callRaw("manage_asset", map[string]any{"action": "publish_version", "asset_id": s.asset, "version": 2})
	if !strings.Contains(text, "released application") {
		t.Errorf("publishing a released asset: %.200s", text)
	}
	if status, _ := s.admin.rest(http.MethodPost, issue2510Path+s.asset+"/published-version/latest", http.NoBody); status != http.StatusConflict {
		t.Errorf("Publish latest on a released asset: %d, want 409", status)
	}
	if got := s.assetContent(t); !strings.Contains(got, "v1") {
		t.Errorf("the released asset served %q, want its release's version", got)
	}
}

// TestIssue2510_AReadersRecordIsThePublishedVersion: with version 3 of five
// published, a viewer's portal get and listing row, and their manage_asset get
// and list, describe version 3 and say nothing of a pin; the owner's describe
// version 5.
func TestIssue2510_AReadersRecordIsThePublishedVersion(t *testing.T) {
	owner := connect(t)
	assetID := fiveVersions(t, owner)
	r := newIssue2510Readers(t, owner, assetID)
	owner.call("manage_asset", map[string]any{"action": "publish_version", "asset_id": assetID, "version": 3})

	record := func(who string, got map[string]any, want int) {
		t.Helper()
		if number(t, got, "current_version") != float64(want) {
			t.Errorf("%s: current_version %v, want %d", who, got["current_version"], want)
		}
		if v, _ := got["published_version"].(float64); want == 3 && (v != 0 || got["newer_than_published"] != nil) {
			t.Errorf("%s: a reader is told about the pin: %v", who, got)
		}
	}
	row := func(rows []any) map[string]any {
		for _, item := range rows {
			if m, _ := item.(map[string]any); m["id"] == assetID {
				return m
			}
		}
		t.Fatalf("the asset is not listed: %v", rows)
		return nil
	}

	status, raw := rawGet(t, owner.base, issue2510Path+assetID, r.viewer.key)
	var got map[string]any
	if status != http.StatusOK || json.Unmarshal(raw, &got) != nil {
		t.Fatalf("the viewer's portal get: %d %.200s", status, raw)
	}
	record("the viewer's portal get", got, 3)
	status, raw = rawGet(t, owner.base, "/api/v1/portal/assets?scope=shared&limit=100", r.viewer.key)
	var page struct {
		Data []any `json:"data"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &page) != nil {
		t.Fatalf("the viewer's listing: %d %.200s", status, raw)
	}
	record("the viewer's listing row", row(page.Data), 3)

	record("the viewer's manage_asset get", r.viewer.client.call("manage_asset", map[string]any{"action": "get", "asset_id": assetID}), 3)
	listed := r.viewer.client.call("manage_asset", map[string]any{"action": "list", "scope": "shared", "limit": 100})
	rows, _ := listed["assets"].([]any)
	record("the viewer's manage_asset list row", row(rows), 3)

	record("the owner's manage_asset get", owner.call("manage_asset", map[string]any{"action": "get", "asset_id": assetID}), 5)
}
