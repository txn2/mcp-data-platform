//go:build integration

package acceptance

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3383: publishing says what will change before it does, sends
// what is missing only, reports its step, and keeps its result until seen.
//
// Wire forms: POST .../uploads/compare and .../uploads/publish take a JSON
// object whose files are a list of {path, sha256, size}, size a number, and
// note and source strings; PUT .../uploads/{sha256} takes the file's bytes. GET
// .../sources/buckets and /folders take strings in the query.

func files3383(bodies map[string]string) (files []map[string]any, sums map[string]string) {
	sums = map[string]string{}
	for path, body := range bodies {
		sum := sha256.Sum256([]byte(body))
		name := hex.EncodeToString(sum[:])
		sums[name] = body
		files = append(files, map[string]any{"path": path, "sha256": name, "size": len(body)})
	}
	return files, sums
}

// send3383 uploads one file's bytes under the name of its content.
func send3383(t *testing.T, s *site2604, key, sum, body string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, baseURL()+s.path("/uploads/"+sum), strings.NewReader(body)) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", key)
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestIssue3383_AnUploadIsComparedContinuedAndPublished(t *testing.T) {
	s := site3378(t, "acc3383-", map[string]string{"index.html": "<h1>One</h1>", "old.html": "old", "same.css": "p{}"})
	files, sums := files3383(map[string]string{"index.html": "<h1>Two " + s.name + "</h1>", "same.css": "p{}", "new.html": "<h1>New " + s.name + "</h1>"})
	c := s.ok3378(t, s.key, http.MethodPost, "/uploads/compare", map[string]any{"files": files})
	if asInt(asMap(c["new"])["total"]) != 1 || asInt(asMap(c["changed"])["total"]) != 1 || asInt(asMap(c["missing"])["total"]) != 1 || asInt(c["same"]) != 1 || c["has_start"] != true {
		t.Errorf("what will change: %v", c["_raw"])
	}
	send, _ := c["send"].([]any)
	if len(send) != 2 {
		t.Fatalf("to send: %v", c["_raw"])
	}
	first := asString(send[0])
	if status := send3383(t, s, s.key, first, "something else"); status != http.StatusUnprocessableEntity {
		t.Errorf("a file that is not what it says: %d", status)
	}
	if status := send3383(t, s, s.key, first, sums[first]); status != http.StatusNoContent {
		t.Fatalf("sending a file: %d", status)
	}
	left, _ := s.ok3378(t, s.key, http.MethodPost, "/uploads/compare", map[string]any{"files": files})["send"].([]any)
	if len(left) != 1 {
		t.Fatalf("an upload that was cut off sends the rest only: %v", left)
	}
	if status := send3383(t, s, s.key, asString(left[0]), sums[asString(left[0])]); status != http.StatusNoContent {
		t.Fatalf("sending the rest: %d", status)
	}
	job := s.job3378(t, s.key, "/uploads/publish", map[string]any{"files": files, "note": "New look", "source": "website"})
	if job["status"] != "done" || asInt(job["release"]) != 2 {
		t.Fatalf("the publish ended %v", job["_raw"])
	}
	if text := asString(s.ok3378(t, s.key, http.MethodGet, "/file/content?path=index.html", nil)["_raw"]); !strings.Contains(text, "Two") {
		t.Errorf("dev serves %s", text)
	}
	s.no3378(t, s.key, http.StatusUnprocessableEntity, http.MethodGet, "/file/content?path=old.html", nil)
}

func TestIssue3383_ABucketAndItsFolderAreChosenFromLists(t *testing.T) {
	prefix := seed2593(t, siteTree2593("three"))
	s := newSite2604(t, keyAdmin2604, "acc3383-")
	if find3378(asList(s.ok3378(t, s.key, http.MethodGet, "/sources/connections", nil)["items"]), "name", "dev-s3") == nil {
		t.Error("the connection is not offered")
	}
	buckets, _ := s.ok3378(t, s.key, http.MethodGet, "/sources/buckets?connection=dev-s3", nil)["items"].([]any)
	if !strings.Contains(asJSON(buckets), issue2593Bucket) {
		t.Errorf("buckets: %v", buckets)
	}
	top, made, _ := strings.Cut(strings.TrimSuffix(prefix, "/"), "/")
	folders := s.ok3378(t, s.key, http.MethodGet, "/sources/folders?connection=dev-s3&bucket="+issue2593Bucket+"&prefix="+top+"/&starts="+made, nil)
	if !strings.Contains(asJSON(folders["items"]), made) {
		t.Errorf("folders: %v", folders["_raw"])
	}
	s.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodGet, "/sources/connections", nil)
	s.share(t, s.key, map[string]any{"email": emailPeer2604, "level": "view", "environments": []string{"dev"}})
	s.no3378(t, keyPeer2604, http.StatusForbidden, http.MethodGet, "/sources/connections", nil)
}

func TestIssue3383_NobodyElseSendsAFile(t *testing.T) {
	s := newSite2604(t, keyOwner2604, "acc3383-")
	files, sums := files3383(map[string]string{"index.html": "<h1>Theirs</h1>"})
	for sum, body := range sums {
		if status := send3383(t, s, keyPeer2604, sum, body); status != http.StatusNotFound {
			t.Errorf("a stranger's file: %d", status)
		}
	}
	s.no3378(t, keyPeer2604, http.StatusNotFound, http.MethodPost, "/uploads/publish", map[string]any{"files": files})
}
