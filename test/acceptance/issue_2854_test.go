//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #2854: manage_resource upload_link takes if_exists
// "replace", and a PUT to such a link at an address already holding a file
// records that file's next version, keeping its reference; a link issued
// without it, or with "fail", still refuses a PUT to a taken address.
//
// Wire forms: manage_resource takes action, path, filename, content_type and
// if_exists as strings (if_exists "replace", "fail" and absent) and size_bytes
// as a JSON number, the one form its schema admits for each, sent as literal
// tools/call params; each PUT carries the file as its raw body with a
// Content-Length; fetch takes reference and purpose as strings.

// issue2854Purpose is the sentence the purpose gate requires of fetch.
const issue2854Purpose = "The acceptance suite is checking which bytes an upload link left in a file."

// issue2854Link issues a link for folder/filename with ifExists ("" sends
// none) and returns its upload URL.
func issue2854Link(t *testing.T, c *client, folder, ifExists string) string {
	t.Helper()
	params := map[string]any{
		"action": "upload_link", "path": folder, "filename": "card.txt",
		"content_type": "text/plain", "size_bytes": 1000,
	}
	if ifExists != "" {
		params["if_exists"] = ifExists
	}
	out := c.call("manage_resource", params)
	link, _ := out["upload_url"].(string)
	if link == "" {
		t.Fatalf("upload_link if_exists=%q: %v", ifExists, out)
	}
	return link
}

// TestIssue2854_AReplaceLinkRecordsTheNextVersion: a link issued with
// if_exists "replace" for an address holding a file files the PUT as that
// file's next version, under the same reference, and fetch reads the new
// bytes.
func TestIssue2854_AReplaceLinkRecordsTheNextVersion(t *testing.T) {
	c := connect(t)
	folder := "acc-2854/" + unique1579()
	first := []byte("version one\n")
	status, got := put2639(t, issue2854Link(t, c, folder, ""), bytes.NewReader(first), int64(len(first)))
	if status != http.StatusCreated {
		t.Fatalf("the first PUT answered %d: %v", status, got["_raw"])
	}
	ref, _ := got["reference"].(string)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })

	second := []byte("version two\n")
	status, got = put2639(t, issue2854Link(t, c, folder, "replace"), bytes.NewReader(second), int64(len(second)))
	if status != http.StatusCreated {
		t.Fatalf("the PUT to a replace link answered %d: %v", status, got["_raw"])
	}
	if got["reference"] != ref {
		t.Fatalf("the replacement was filed as %v, not as the next version of %s", got["reference"], ref)
	}
	read := c.call("fetch", map[string]any{"reference": ref, "purpose": issue2854Purpose})
	raw, _ := json.Marshal(read)
	if !strings.Contains(string(raw), "version two") || strings.Contains(string(raw), "version one") {
		t.Errorf("fetch does not read the replaced bytes: %s", raw)
	}
}

// TestIssue2854_ALinkWithoutReplaceNeverOverwrites: a link issued with no
// if_exists, or with "fail", refuses a PUT to an address holding a file, and
// the file keeps its bytes.
func TestIssue2854_ALinkWithoutReplaceNeverOverwrites(t *testing.T) {
	c := connect(t)
	folder := "acc-2854/" + unique1579()
	first := []byte("the original\n")
	status, got := put2639(t, issue2854Link(t, c, folder, ""), bytes.NewReader(first), int64(len(first)))
	if status != http.StatusCreated {
		t.Fatalf("the first PUT answered %d: %v", status, got["_raw"])
	}
	ref, _ := got["reference"].(string)
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_resource", map[string]any{"action": "delete", "reference": ref}) })

	for _, ifExists := range []string{"", "fail"} {
		again := []byte("an overwrite\n")
		status, got := put2639(t, issue2854Link(t, c, folder, ifExists), bytes.NewReader(again), int64(len(again)))
		if status != http.StatusUnprocessableEntity {
			t.Errorf("a PUT to a taken address through a link with if_exists=%q answered %d: %v", ifExists, status, got["_raw"])
		}
	}
	read := c.call("fetch", map[string]any{"reference": ref, "purpose": issue2854Purpose})
	if raw, _ := json.Marshal(read); !strings.Contains(string(raw), "the original") {
		t.Errorf("the file lost its bytes: %s", raw)
	}
}
