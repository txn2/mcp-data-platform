//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Issue #3109: PUT /api/v1/admin/platform-feedback/{id}/status answered 204 with
// no body; it now answers 200 with the post as stored, the same document a
// following GET answers.
//
// Wire forms: the status route takes one JSON object whose status, release and
// reason are strings, one form each; the id is a path segment. The portal's
// feedback page reads the answer (its hook test asserts the list row is updated
// from it without a second read).

const issue3109Posts = "/api/v1/admin/platform-feedback/"

// issue3109Post makes one open post through the real manage_feedback tool and
// deletes it when the test ends.
func issue3109Post(t *testing.T, c *client) string {
	t.Helper()
	issue2820On(t, c)
	var ids []string
	issue2820Forget(t, &ids)
	refused, text, out := issue2820Post(t, connect(t),
		fmt.Sprintf("acc-3109 %d: read the shipped release of a post right after closing it", time.Now().UnixNano()),
		"the status route answered nothing")
	if refused {
		t.Fatalf("the post was refused: %s", text)
	}
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("the post has no id: %s", text)
	}
	ids = append(ids, id)
	return id
}

// issue3109Put sends a status change and returns the status code and answer.
func issue3109Put(c *client, id string, body map[string]any) (int, map[string]any) {
	raw, _ := json.Marshal(body)
	return c.rest(http.MethodPut, issue3109Posts+id+"/status", bytes.NewReader(raw))
}

// TestIssue3109_DoneAnswersTheStoredPost is the first criterion: done with a
// release answers 200 with that status and release, matching a following GET.
func TestIssue3109_DoneAnswersTheStoredPost(t *testing.T) {
	c := connect(t)
	id := issue3109Post(t, c)
	code, got := issue3109Put(c, id, map[string]any{"status": "done", "release": "v2.0.0"})
	if code != http.StatusOK {
		t.Fatalf("the status change answered %d: %v", code, got)
	}
	if got["status"] != "done" || got["status_release"] != "v2.0.0" || got["id"] != id {
		t.Errorf("the answer is not the stored post: %v", got)
	}
	if by, _ := got["status_changed_by"].(string); by == "" {
		t.Errorf("the answer does not say who changed the status: %v", got)
	}
	if at, _ := got["status_changed_at"].(string); at == "" {
		t.Errorf("the answer does not say when the status changed: %v", got)
	}
	status, read := c.rest(http.MethodGet, issue3109Posts+id, nil)
	if status != http.StatusOK {
		t.Fatalf("GET answered %d", status)
	}
	for _, k := range []string{"status", "status_release", "status_changed_by", "status_changed_at"} {
		if asJSON(read[k]) != asJSON(got[k]) {
			t.Errorf("%s: the PUT answered %v, a following GET reads %v", k, got[k], read[k])
		}
	}
}

// TestIssue3109_DeclinedAnswersTheReason is the second criterion.
func TestIssue3109_DeclinedAnswersTheReason(t *testing.T) {
	c := connect(t)
	id := issue3109Post(t, c)
	code, got := issue3109Put(c, id, map[string]any{"status": "declined", "reason": "Covered by trino_export's columns parameter"})
	if code != http.StatusOK || got["status"] != "declined" || got["status_reason"] != "Covered by trino_export's columns parameter" {
		t.Fatalf("declined answered %d: %v", code, got)
	}
	if _, ok := got["status_release"]; ok {
		t.Errorf("a declined post carries a release: %v", got)
	}
}

// TestIssue3109_UnknownAndInvalidAreStillRefused is the third criterion: an
// unknown id answers 404 and an invalid body 400.
func TestIssue3109_UnknownAndInvalidAreStillRefused(t *testing.T) {
	c := connect(t)
	if code, got := issue3109Put(c, "pfb_acc3109_missing", map[string]any{"status": "planned"}); code != http.StatusNotFound {
		t.Errorf("an unknown id answered %d: %v", code, got)
	}
	id := issue3109Post(t, c)
	if code, got := issue3109Put(c, id, map[string]any{"status": "shipped"}); code != http.StatusBadRequest {
		t.Errorf("an unknown status answered %d: %v", code, got)
	}
	if code, got := issue3109Put(c, id, map[string]any{"status": "done"}); code != http.StatusBadRequest {
		t.Errorf("done with no release answered %d: %v", code, got)
	}
	code, _ := c.rest(http.MethodPut, issue3109Posts+id+"/status", bytes.NewReader([]byte("{")))
	if code != http.StatusBadRequest {
		t.Errorf("a body that is not JSON answered %d", code)
	}
}
