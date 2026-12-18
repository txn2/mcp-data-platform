//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3161: manage_asset get_content, locate, outline and stats
// act on the version asked for. The owner and an editor read any version the
// asset keeps, and a version it no longer keeps is refused naming the ones it
// does; a viewer asking for a version newer than the one they are served is
// refused naming that one, through every one of the four actions, with the
// same words as for a version that never existed, so nothing of the newer one
// is told. The portal's version history reads the same text.
//
// Wire forms: manage_asset get_content, locate, outline and stats take
// asset_id and find as JSON strings and version as a JSON number, and are also
// sent with version left out; version is an integer in the schema, so no
// string form is admitted. The portal's GET
// /api/v1/portal/assets/{id}/versions/{n}/content takes the number in the path.

// read3161 is one of the four actions on an asset at a version, 0 for none.
func read3161(action, assetID string, version int) map[string]any {
	args := map[string]any{"action": action, "asset_id": assetID}
	if version != 0 {
		args["version"] = version
	}
	if action == "locate" {
		args["find"] = "version-"
	}
	return args
}

var actions3161 = []string{"get_content", "locate", "outline", "stats"}

// TestIssue3161_AnOlderVersionIsRead: every action answers version 2 of an
// asset at version 5, for the owner and for an editor, and the newest with no
// version; the portal's version history reads the same text.
func TestIssue3161_AnOlderVersionIsRead(t *testing.T) {
	owner := connect(t)
	id := fiveVersions(t, owner)
	editor := newIssue2241Member(t, owner, "3161-editor", nil)
	shareAs(t, owner, id, editor, "editor")

	for who, c := range map[string]*client{"the owner": owner, "an editor": editor.client} {
		for _, action := range actions3161 {
			got := c.call("manage_asset", read3161(action, id, 2))
			if number(t, got, "version") != 2 {
				t.Errorf("%s: %s of version 2 says version %v", who, action, got["version"])
			}
			if newest := c.call("manage_asset", read3161(action, id, 0)); number(t, newest, "version") != 5 {
				t.Errorf("%s: %s with no version says version %v, want 5", who, action, newest["version"])
			}
		}
		body := asString(c.call("manage_asset", read3161("get_content", id, 2))["content"])
		if !strings.Contains(body, "version-2") || strings.Contains(body, "version-5") {
			t.Errorf("%s: get_content of version 2 is %q", who, body)
		}
		found := fmt.Sprint(c.call("manage_asset", read3161("locate", id, 2)))
		if !strings.Contains(found, "version-2") || strings.Contains(found, "version-5") {
			t.Errorf("%s: locate in version 2 found %s", who, found)
		}
	}
	status, raw := rawGet(t, baseURL(), issue2510Path+id+"/versions/2/content", devAPIKey())
	if status != http.StatusOK || !strings.Contains(string(raw), "version-2") {
		t.Errorf("the portal's version 2: %d %.80s", status, raw)
	}
}

// TestIssue3161_AnOutlineIsOfItsVersion: the outline and size of an older
// version are that version's own, not the newest one's under its number.
func TestIssue3161_AnOutlineIsOfItsVersion(t *testing.T) {
	owner := connect(t)
	id := fiveVersions(t, owner)
	owner.call("manage_asset", map[string]any{
		"action": "update", "asset_id": id, "content": "# Report\n\nversion-6\n\n## Added in six\n\n" + strings.Repeat("more text\n", 50),
	})
	if text := fmt.Sprint(owner.call("manage_asset", read3161("outline", id, 2))); strings.Contains(text, "Added in six") {
		t.Errorf("the outline of version 2 holds a section of version 6: %s", text)
	}
	if text := fmt.Sprint(owner.call("manage_asset", read3161("outline", id, 6))); !strings.Contains(text, "Added in six") {
		t.Errorf("the outline of version 6: %s", text)
	}
	old, now := owner.call("manage_asset", read3161("stats", id, 2)), owner.call("manage_asset", read3161("stats", id, 0))
	if number(t, old, "size_bytes") == number(t, now, "size_bytes") {
		t.Errorf("version 2 and version 6 have the same stats: %v", old)
	}
}

// TestIssue3161_AVersionNoLongerKeptNamesTheKeptOnes: past the asset's
// retention an action is refused naming the versions there are.
func TestIssue3161_AVersionNoLongerKeptNamesTheKeptOnes(t *testing.T) {
	owner := connect(t)
	id := fiveVersions(t, owner)
	owner.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "max_versions": 3})
	owner.call("manage_asset", map[string]any{"action": "update", "asset_id": id, "content": "# Report\n\nversion-6\n"})
	for _, action := range actions3161 {
		for _, gone := range []int{1, 99} {
			res, text, err := owner.callRaw("manage_asset", read3161(action, id, gone))
			want := fmt.Sprintf("does not keep version %d; it keeps versions 4 to 6", gone)
			if err != nil || !res.IsError || !strings.Contains(text, want) {
				t.Errorf("%s of version %d: %v %s; want %q", action, gone, err, firstRunes(text, 300), want)
			}
		}
	}
}

// TestIssue3161_AViewerIsToldOnlyTheVersionTheyAreServed: with version 3
// published, a viewer reads it by number, and every action on another version
// is refused naming version 3. Version 5, which exists, and version 99, which
// does not, are refused with the same words, and neither answer holds text of
// a newer version.
func TestIssue3161_AViewerIsToldOnlyTheVersionTheyAreServed(t *testing.T) {
	owner := connect(t)
	id := fiveVersions(t, owner)
	viewer := newIssue2241Member(t, owner, "3161-viewer", nil)
	shareAs(t, owner, id, viewer, "viewer")
	owner.call("manage_asset", map[string]any{"action": "publish_version", "asset_id": id, "version": 3})

	for _, action := range actions3161 {
		for _, version := range []int{0, 3} {
			if got := viewer.client.call("manage_asset", read3161(action, id, version)); number(t, got, "version") != 3 || strings.Contains(fmt.Sprint(got), "version-5") {
				t.Errorf("%s of version %d as the viewer: %v", action, version, got)
			}
		}
		refusals := map[int]string{}
		for _, version := range []int{4, 5, 99} {
			res, text, err := viewer.client.callRaw("manage_asset", read3161(action, id, version))
			if err != nil || !res.IsError || !strings.Contains(text, "you are served version 3") {
				t.Errorf("%s of version %d as the viewer: %v %s", action, version, err, firstRunes(text, 300))
			}
			for _, never := range []string{"version-4", "version-5", "version 4", "version 5"} {
				if strings.Contains(text, never) {
					t.Errorf("%s of version %d tells the viewer %q: %s", action, version, never, text)
				}
			}
			refusals[version] = fmt.Sprint(handlerError(res)["code"], handlerError(res)["message"])
		}
		if refusals[5] != refusals[99] || refusals[4] != refusals[99] {
			t.Errorf("%s: a viewer can tell a version that exists from one that does not:\n%s\n%s", action, refusals[5], refusals[99])
		}
	}
	status, raw := rawGet(t, baseURL(), issue2510Path+id+"/versions/5/content", viewer.key)
	if status != http.StatusForbidden || strings.Contains(string(raw), "version-5") {
		t.Errorf("the portal's version 5 as the viewer: %d %.120s", status, raw)
	}
}
