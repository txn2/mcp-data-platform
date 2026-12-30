//go:build integration

package acceptance

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3595: files in a discussion, kept in the project's Resources.
// A person attaches them in the box of the discussion (the button, a drop, a
// pasted picture), whose three ways are one upload; an agent names files with
// manage_feedback.
//
// Wire forms: the upload is the multipart form of POST /api/v1/resources with
// the field discussion, a page's id, before the file. attachments is a JSON
// array of strings, each an id or a reference (mcp:resource:<id>), and is sent
// as both, on the portal's routes and on manage_feedback, on create and reply.

// attach3595 uploads a file into the discussion of a page and gives the status
// and the resource.
func attach3595(t *testing.T, c *client, page, name string, content []byte, fields map[string]string) (int, map[string]any) {
	t.Helper()
	body := new(bytes.Buffer)
	form := multipart.NewWriter(body)
	sent := map[string]string{"discussion": page}
	for k, v := range fields {
		sent[k] = v
	}
	for k, v := range sent {
		if err := form.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(c.ctx, http.MethodPost, c.base+"/api/v1/resources", body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close
	raw, _ := io.ReadAll(res.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

// attached3595 is the id of a file somebody attached.
func attached3595(t *testing.T, c *client, page, name string, content []byte) string {
	t.Helper()
	status, out := attach3595(t, c, page, name, content, nil)
	if status != http.StatusCreated {
		t.Fatalf("attaching %s: %d %v", name, status, out)
	}
	return asString(out["id"])
}

// page3595 makes a page of the project, whose discussion is the topic a project
// has besides its epics and work items.
func (w *work3259) page3595(t *testing.T, title string) map[string]any {
	t.Helper()
	id := asString(w.do(t, "add_page", map[string]any{"title": title, "body": "x"})["page_id"])
	if id == "" {
		t.Fatal("add_page answered no page")
	}
	return map[string]any{"id": id}
}

func files3595(event map[string]any) []map[string]any { return asList(event["files"]) }

// TestIssue3595_EachWayOfAttachingWorks: on a page, an epic and a work item, by
// an upload, from Resources and by an agent, and the file is in the folder of
// that discussion or stays where it was.
func TestIssue3595_EachWayOfAttachingWorks(t *testing.T) {
	w := newWork3259(t, "Attaching")
	w.member(t, emailPeer2892, "member")
	things := w.things3596(t, "Order the tills")
	title := nonce("floor plan ")
	things["a page"] = w.page3595(t, title)
	for what, thing := range things {
		page := asString(thing["id"])
		folder := "discussions/" + strings.ToLower(asString(thing["reference"]))
		if what == "a page" {
			folder = "discussions/" + strings.ReplaceAll(title, " ", "-")
		}
		up := attached3595(t, w.peer, page, "Plan A.pdf", []byte(pdf3032))
		thread := say3596(t, w.peer, page, "", map[string]any{"attachments": []string{up}})
		first := files3595(events3596(t, w.lead, thread)[0])
		if len(first) != 1 || first[0]["resource_id"] != up || first[0]["name"] != "Plan A.pdf" || first[0]["mime_type"] != "application/pdf" {
			t.Fatalf("%s: the comment's file: %v", what, first)
		}
		if got := w.lead.got("/api/v1/resources/" + up); got["path"] != folder || got["scope"] != "project" || got["scope_id"] != w.id {
			t.Errorf("%s: the file is at %v of %v, want %s", what, got["path"], got["scope_id"], folder)
		}
		mine, _ := createResource1568(t, w.lead, "costs-"+unique1568()+".csv", "text/csv", "a,b\n1,2\n")
		w.lead.call("manage_feedback", map[string]any{"action": "reply", "thread_id": thread, "body": "Costs", "attachments": []any{up, "mcp:resource:" + mine}})
		replied := files3595(events3596(t, w.peer, thread)[1])
		if len(replied) != 2 || replied[0]["resource_id"] != up || replied[1]["resource_id"] == mine {
			t.Fatalf("%s: a file of the project is attached as it is, another is copied: %v", what, replied)
		}
		w.lead.call("manage_feedback", map[string]any{"action": "create", "knowledge_page_id": page, "attachments": []any{"mcp:resource:" + up}})
		listed := rows(t, w.peer.got(ofPage3596("/files", page)), "files")
		if len(listed) != 2 {
			t.Errorf("%s: Files holds %v", what, listed)
		}
	}
}

// TestIssue3595_APersonOffTheTeamGetsNothing: by the file's id, its content,
// its reference, the discussion or search.
func TestIssue3595_APersonOffTheTeamGetsNothing(t *testing.T) {
	w := newWork3259(t, "Private files")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	name := nonce("secretplan") + ".txt"
	id := attached3595(t, w.lead, page, name, []byte("the agreed price"))
	thread := say3596(t, w.lead, page, "See the plan", map[string]any{"attachments": []string{id}})
	for _, path := range []string{"/api/v1/resources/" + id, "/api/v1/resources/" + id + "/content", ofPage3596("", page), ofPage3596("/files", page), threads3596 + "/" + thread + "/events"} {
		if status, out := w.outside.rest(http.MethodGet, path, http.NoBody); status != http.StatusNotFound || strings.Contains(asJSON(out), name) {
			t.Errorf("%s: %d %v", path, status, out)
		}
	}
	if _, text, _ := w.outside.callRaw("fetch", map[string]any{"id": "mcp:resource:" + id}); strings.Contains(text, "agreed price") || strings.Contains(text, name) {
		t.Errorf("fetching its reference: %s", text)
	}
	if out := asJSON(w.outside.call("search", map[string]any{"intent": name, "purpose": "Acceptance #3595: what somebody off the team finds."})); strings.Contains(strings.ReplaceAll(out, `"`+name+`"`, ""), id) {
		t.Errorf("search found it: %s", out)
	}
	if status, _ := attach3595(t, w.outside, page, "x.txt", []byte("x"), nil); status != http.StatusNotFound {
		t.Errorf("attaching a file there: %d", status)
	}
	status, out := w.outside.rest(http.MethodPost, threads3596, jsonBody(t, map[string]any{"target_type": "standalone", "kind": "comment", "body": "x", "attachments": []string{id}}))
	if status != http.StatusBadRequest || strings.Contains(asJSON(out), name) {
		t.Errorf("attaching it elsewhere: %d %v", status, out)
	}
}

// TestIssue3595_AFileTheScannerRefusesIsNotKept: neither in the library nor in
// the comment, and the person is told why.
func TestIssue3595_AFileTheScannerRefusesIsNotKept(t *testing.T) {
	w := newWork3259(t, "Scanned files")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	status, out := attach3595(t, w.lead, page, "eicar.txt", []byte(eicarHead3032+eicarTail3032), nil)
	if status != http.StatusUnprocessableEntity || !strings.Contains(asJSON(out), signature3032) {
		t.Errorf("attaching an infected file: %d %v", status, out)
	}
	got := w.lead.got("/api/v1/resources?scope=project&scope_id=" + w.id)
	if strings.Contains(asJSON(got), "eicar") {
		t.Errorf("the library holds it: %v", got)
	}
}

// TestIssue3595_ANewVersionIsScannedToo: a clean file is not replaced by an
// infected one, in the portal or by an agent, and stays as it was.
func TestIssue3595_ANewVersionIsScannedToo(t *testing.T) {
	w := newWork3259(t, "Scanned versions")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	id := attached3595(t, w.lead, page, "plan.txt", []byte("the plan"))
	infected := eicarHead3032 + eicarTail3032
	path := "/api/v1/resources/" + id + "/content"
	status, said := send1631(t, w.lead, http.MethodPost, path, func(form *multipart.Writer) error {
		part, err := form.CreateFormFile("file", "plan.txt")
		if err == nil {
			_, err = io.WriteString(part, infected)
		}
		if err == nil {
			err = form.Close()
		}
		return err
	})
	if status != http.StatusUnprocessableEntity || !strings.Contains(asJSON(said), signature3032) {
		t.Errorf("replacing it with an infected file: %d %v", status, said)
	}
	if _, said, _ := w.lead.callRaw("manage_resource", map[string]any{"action": "replace_content", "reference": "mcp:resource:" + id, "content": infected}); !strings.Contains(said, signature3032) {
		t.Errorf("an agent replacing it: %s", said)
	}
	if status, _, now := w.lead.restGet(path, nil); status != http.StatusOK || now != "the plan" {
		t.Errorf("the file now: %d %q", status, now)
	}
}

// TestIssue3595_AMoveAnArchiveAndARestoreKeepTheFiles.
func TestIssue3595_AMoveAnArchiveAndARestoreKeepTheFiles(t *testing.T) {
	w := newWork3259(t, "Moving files")
	thing := w.item(t, map[string]any{"title": "Order the tills", "state": "backlog"})
	page, ref := asString(thing["id"]), asString(thing["reference"])
	id := attached3595(t, w.lead, page, "plan.txt", []byte("x"))
	say3596(t, w.lead, page, "The plan", map[string]any{"attachments": []string{id}})
	kept := func(when string) {
		t.Helper()
		if got := rows(t, w.lead.got(ofPage3596("/files", page)), "files"); len(got) != 1 || got[0]["resource_id"] != id {
			t.Errorf("%s: %v", when, got)
		}
	}
	w.do(t, "work_update", map[string]any{"ref": ref, "epic": asString(w.do(t, "epic_create", map[string]any{"title": "Phase two"})["reference"])})
	kept("after a move")
	status, out := w.lead.rest(http.MethodPost, w.path("/work-archive"), jsonBody(t, map[string]any{"refs": []string{ref}}))
	if status != http.StatusOK {
		t.Fatalf("archiving: %d %v", status, out)
	}
	kept("in the archive")
	if status, _ := attach3595(t, w.lead, page, "late.txt", []byte("x"), nil); status != http.StatusConflict {
		t.Errorf("attaching a file to an archived item: %d", status)
	}
	if status, out := takenBack3317(t, w.lead, out); status != http.StatusOK {
		t.Fatalf("restoring: %d %v", status, out)
	}
	kept("after a restore")
}

// TestIssue3595_AViewerAttachesAndWritesNowhereElse: into that discussion's
// folder alone, and changes and deletes only what they attached.
func TestIssue3595_AViewerAttachesAndWritesNowhereElse(t *testing.T) {
	w := newWork3259(t, "Viewer files")
	w.member(t, emailPeer2892, "viewer")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	mine := attached3595(t, w.peer, page, "mine.txt", []byte("x"))
	theirs := attached3595(t, w.lead, page, "theirs.txt", []byte("x"))
	say3596(t, w.peer, page, "", map[string]any{"attachments": []string{mine}})
	for name, value := range map[string]string{"path": "contracts", "scope": "project", "scope_id": w.id} {
		if status, out := attach3595(t, w.peer, page, "b.txt", []byte("x"), map[string]string{name: value}); status != http.StatusBadRequest {
			t.Errorf("naming the %s: %d %v", name, status, out)
		}
	}
	if status, out := attach3595(t, w.peer, "", "b.txt", []byte("x"), map[string]string{
		"scope": "project", "scope_id": w.id, "path": "discussions/x", "display_name": "b", "description": "b",
	}); status != http.StatusForbidden {
		t.Errorf("an upload into the library: %d %v", status, out)
	}
	change := func(id string, body map[string]any) int {
		status, _ := w.peer.rest(http.MethodPatch, "/api/v1/resources/"+id, jsonBody(t, body))
		return status
	}
	if got := change(mine, map[string]any{"description": "The order"}); got != http.StatusOK {
		t.Errorf("describing their own: %d", got)
	}
	if got := change(mine, map[string]any{"path": "contracts"}); got != http.StatusForbidden {
		t.Errorf("moving their own out: %d", got)
	}
	if got := change(theirs, map[string]any{"description": "x"}); got != http.StatusForbidden {
		t.Errorf("describing another person's: %d", got)
	}
	if status, _ := w.peer.rest(http.MethodDelete, "/api/v1/resources/"+theirs, http.NoBody); status != http.StatusForbidden {
		t.Errorf("deleting another person's: %d", status)
	}
	if status, _ := w.peer.rest(http.MethodDelete, "/api/v1/resources/"+mine, http.NoBody); status != http.StatusNoContent {
		t.Errorf("deleting their own: %d", status)
	}
	said := asJSON(w.lead.got(ofPage3596("", page)))
	if !strings.Contains(said, `"unavailable":"deleted"`) || !strings.Contains(said, "mine.txt") {
		t.Errorf("the comment does not say its file was deleted: %s", said)
	}
}
