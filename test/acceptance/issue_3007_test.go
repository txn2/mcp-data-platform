//go:build integration

package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3007: a site mounts a media folder before it holds any
// files, when the caller may write to that library path, and serves each file
// from the moment it is filed.
//
// Wire forms: manage_site update takes media as a list of objects whose
// prefix, scope, scope_id and folder are strings (scope_id left out for
// global); the portal route PATCH /api/v1/portal/sites/{site} takes the same
// list as media in a JSON body. manage_resource create takes scope, path,
// filename, display_name, content_type and content as strings. A request to
// the site is an HTTP GET naming its public hostname in Host.

// globalMount3007 is a Global folder no run has filed anything in.
func globalMount3007(prefix string) (map[string]any, string) {
	folder := "acc3007-" + unique1579() + "/avatars"
	return map[string]any{"prefix": prefix, "scope": "global", "folder": folder}, folder
}

// mount3007 sets a site's mounts as the holder of key, answering the refusal
// text, "" when it was accepted.
func mount3007(t *testing.T, key string, s *site2604, mounts ...map[string]any) string {
	t.Helper()
	res, text, err := connectAs(t, key).callRaw("manage_site", map[string]any{"command": "update", "site": s.name, "media": mounts})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		return text
	}
	return ""
}

// TestIssue3007_AWriterMountsAnEmptyFolderAndItServesWhenFilesArrive is the
// ticket's first two criteria: an administrator, who writes Global, mounts a
// Global folder holding nothing; the prefix answers 404 until a file is
// filed there with manage_resource, then 200 with the file, with no further
// change to the site.
func TestIssue3007_AWriterMountsAnEmptyFolderAndItServesWhenFilesArrive(t *testing.T) {
	s := mediaSite2591(t)
	m, folder := globalMount3007("/media/avatars/")
	if refusal := mount3007(t, keyAdmin2604, s, m); refusal != "" {
		t.Fatalf("an administrator mounting an empty Global folder was refused: %s", refusal)
	}
	if got := getMedia2591(t, s, "/media/avatars/a.png", nil); got.status != http.StatusNotFound || !strings.Contains(got.body, "not here") {
		t.Fatalf("before any file, the prefix answers %d %q, not the site's 404", got.status, got.body)
	}

	created := connectAs(t, keyAdmin2604).call("manage_resource", map[string]any{
		"action": "create", "scope": "global", "path": folder, "filename": "a.png",
		"display_name": "Acceptance 3007", "description": "An avatar filed into an empty mounted folder",
		"content_type": "image/png", "content": "png-bytes-3007",
	})
	if ref, _ := created["reference"].(string); ref == "" {
		t.Fatalf("manage_resource create filed nothing: %v", created)
	}
	got := pollUntil2518(t, func() (pageResponse, bool) {
		r := getMedia2591(t, s, "/media/avatars/a.png", nil)
		return r, r.status == http.StatusOK
	})
	if got.status != http.StatusOK || got.body != "png-bytes-3007" {
		t.Fatalf("after the file was filed, the prefix answers %d %q", got.status, got.body)
	}
}

// TestIssue3007_ACallerWhoCannotWriteThereIsRefused is the third criterion
// and the threat model's: someone who can read Global but not write it is
// refused an empty Global folder, by the tool and by the portal route, and
// the prefix serves nothing; the same person may mount an empty folder of
// their own library, which they write; and a library they cannot see is
// refused in the same words whether or not the folder is there, so the
// refusal says nothing about it.
func TestIssue3007_ACallerWhoCannotWriteThereIsRefused(t *testing.T) {
	s := mediaSite2591(t)
	m, _ := globalMount3007("/media/avatars/")
	if refusal := mount3007(t, keyOwner2604, s, m); !strings.Contains(refusal, "that you can read") || !strings.Contains(refusal, "cannot write there") {
		t.Errorf("a caller who cannot write Global mounting an empty Global folder: %q", refusal)
	}
	if status, got := s.rest(t, keyOwner2604, http.MethodPatch, "", map[string]any{"media": []map[string]any{m}}); status != http.StatusUnprocessableEntity {
		t.Errorf("the portal route mounting it: %d %v", status, got["_raw"])
	}
	if got := getMedia2591(t, s, "/media/avatars/a.png", nil); got.status == http.StatusOK {
		t.Error("a refused mount serves the prefix")
	}

	mine := newLibrary2591(t, keyOwner2604)
	if refusal := mount3007(t, keyOwner2604, s, mine.mount("/mine/")); refusal != "" {
		t.Errorf("mounting an empty folder of the caller's own library was refused: %s", refusal)
	}

	theirs := newLibrary2591(t, keyPeer2604)
	theirs.upload(t, keyPeer2604, "", "private.png", "image/png", []byte("theirs"))
	missing := map[string]any{"prefix": "/theirs/", "scope": "user", "scope_id": theirs.scopeID, "folder": theirs.folder + "-none"}
	there := mount3007(t, keyOwner2604, s, theirs.mount("/theirs/"))
	absent := mount3007(t, keyOwner2604, s, missing)
	if there == "" || absent == "" {
		t.Fatalf("a folder of a library the caller cannot see was mounted: %q %q", there, absent)
	}
	if strings.ReplaceAll(absent, theirs.folder+"-none", theirs.folder) != there {
		t.Errorf("the refusal differs for a folder that is there and one that is not:\n%s\n%s", there, absent)
	}
}
