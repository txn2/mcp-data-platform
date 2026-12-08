//go:build integration

package acceptance

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Acceptance for #2945: an upload link files a name the way create does.
//
// Wire forms: manage_resource upload_link takes action, path, content_type and
// if_exists as JSON strings and size_bytes and max_files as JSON numbers; each
// file is a PUT to <link>/<name>, the name URL-encoded.

func TestIssue2945_ALinkFilesNamesNormalized(t *testing.T) {
	c := connect(t)
	link := func() string {
		t.Helper()
		out := c.call("manage_resource", map[string]any{
			"action": "upload_link", "path": "acc-2945/" + unique1579(), "content_type": "image/jpeg", "size_bytes": 4096,
			"display_name": "Acceptance 2945", "description": "Acceptance #2945.", "max_files": 9,
		})
		u, _ := out["upload_url"].(string)
		return u
	}
	jpeg := append([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), bytes.Repeat([]byte{1}, 64)...)
	put := func(at, name string) (int, map[string]any) {
		t.Helper()
		status, out := put2639(t, at+"/"+url.PathEscape(name), bytes.NewReader(jpeg), int64(len(jpeg)))
		if id, _ := out["resource_id"].(string); id != "" {
			t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
		}
		return status, out
	}
	at := link()
	for name, want := range map[string]string{"Team-Photo.JPG": "team-photo.jpg", "spring gala 1.jpg": "spring-gala-1.jpg", "Crew_2026.jpg": "crew_2026.jpg"} {
		if status, out := put(at, name); status != http.StatusCreated || out["filename"] != want {
			t.Errorf("%s: %d %v, want %s", name, status, out["_raw"], want)
		}
	}
	for name, want := range map[string]string{"RUN.EXE": ".exe", "???.jpg": "", "..": "", "a/b.jpg": "plain file name", `a\b.jpg`: "plain file name", "a\x01.jpg": "plain file name"} {
		status, out := put(at, name)
		if status == http.StatusCreated && name != "???.jpg" || !strings.Contains(asString(out["_raw"]), want) && status != http.StatusCreated {
			t.Errorf("%q: %d %v", name, status, out["_raw"])
		}
	}

	at = link()
	status, first := put(at, "Photo.jpg")
	if status != http.StatusCreated {
		t.Fatalf("Photo.jpg: %d %v", status, first["_raw"])
	}
	id, _ := first["resource_id"].(string)
	was := digest2944(t, c, id)
	jpeg = append(jpeg, 9)
	if status, out := put(at, "photo.jpg"); status == http.StatusCreated {
		t.Errorf("a second name that normalizes alike was filed: %v", out["_raw"])
	}
	if now := digest2944(t, c, id); now != was {
		t.Errorf("the first file changed")
	}
	for _, tool := range c.tools() {
		if tool.Name == "manage_resource" && !strings.Contains(strings.ToLower(asJSON(tool)), "lowercase") && !strings.Contains(asJSON(tool), "normalized") {
			t.Errorf("manage_resource does not say names are normalized")
		}
	}
}
