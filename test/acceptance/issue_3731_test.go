//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// Acceptance for #3731: a comment is written with buttons, has pictures and tasks
// in its text, and is up to 20,000 characters. What somebody does with the box
// runs in a browser: ui/e2e/comments.
//
// Wire forms: the body of a comment is a string in JSON on every route and tool.
// version of an edit is a number; base_version of a work item is a number.

const (
	longest3731 = 20_000
	tasks3731   = "- [ ] Count the float\n- [ ] Lock the door"
)

func TestIssue3731_ACommentIsWrittenWithTheButtonsAlone(t *testing.T) {
	w, env := pages3724(t)
	browser3724(t, keyPeer2892, "a comment is written with the buttons alone, two pictures between its steps, and reads as in the preview", env...)

	// Both pictures stand where they were pasted and are in the project's
	// Resources: the Lead opens each, and somebody outside gets neither them
	// nor the comment.
	page := strings.TrimPrefix(env[2], "COMMENTS_PAGE=")
	threads := rows(t, w.lead.got(ofPage3596("", page)), "items")
	if len(threads) != 1 {
		t.Fatalf("the item has %d comments, want 1", len(threads))
	}
	said := asList(threads[0]["events"])[0]
	body, files := asString(said["body"]), files3595(said)
	if len(files) != 2 {
		t.Fatalf("the comment has %d files, want its 2 pictures: %v", len(files), said)
	}
	first, second := strings.Index(body, asString(files[0]["resource_id"])), strings.Index(body, asString(files[1]["resource_id"]))
	between := strings.Index(body, "Then count the float.")
	if min(first, second) < 0 || between < min(first, second) || between > max(first, second) {
		t.Errorf("the pictures do not stand around the step between them: %s", body)
	}
	for _, f := range files {
		at := "/api/v1/resources/" + asString(f["resource_id"])
		if status, out := w.lead.rest(http.MethodGet, at, http.NoBody); status != http.StatusOK || out["scope_id"] != w.id {
			t.Errorf("the Lead opens a picture: %d %v", status, out)
		}
		if status, _ := w.outside.rest(http.MethodGet, at, http.NoBody); status != http.StatusNotFound && status != http.StatusForbidden {
			t.Errorf("somebody outside opens a picture: %d", status)
		}
	}
	if status, out := w.outside.rest(http.MethodGet, ofPage3596("", page), http.NoBody); status == http.StatusOK && len(rows(t, out, "items")) != 0 {
		t.Errorf("somebody outside reads the comment: %v", out)
	}
	if status, out := w.outside.rest(http.MethodGet, threads3596+"/"+asString(threads[0]["id"])+"/events", http.NoBody); status == http.StatusOK {
		t.Errorf("somebody outside reads the thread: %v", out)
	}
}

func TestIssue3731_OnlyWhoMayEditPressesATask(t *testing.T) {
	w, env := pages3724(t)
	page := strings.TrimPrefix(env[2], "COMMENTS_PAGE=")
	marker := "closing " + unique1579()
	thread := say3596(t, w.lead, page, marker+"\n\n"+tasks3731, nil)
	browser3724(t, keyPeer2892, "somebody else's task box is only read", append(env, "COMMENTS_MARKER="+marker)...)

	event := events3596(t, w.lead, thread)[0]
	at := threads3596 + "/" + thread + "/events/" + asString(event["id"])
	pressed := map[string]any{"body": marker + "\n\n" + strings.Replace(tasks3731, "[ ]", "[x]", 1)}
	if status, out := w.peer.rest(http.MethodPatch, at, jsonBody(t, pressed)); status != http.StatusForbidden {
		t.Errorf("a Member presses the Lead's task through the API: %d %v", status, out)
	}
	if status, out := w.lead.rest(http.MethodPatch, at, jsonBody(t, pressed)); !succeeded(status) {
		t.Errorf("the author presses it: %d %v", status, out)
	}
	if got := asString(events3596(t, w.lead, thread)[0]["body"]); !strings.Contains(got, "[x] Count the float") {
		t.Errorf("it did not stay: %s", got)
	}
}

// TestIssue3731_TwoPeoplePressAtOnce: of two changes of one description made
// from the same version, one is saved and the other is told; none is lost.
func TestIssue3731_TwoPeoplePressAtOnce(t *testing.T) {
	w := newWork3259(t, "Tasks")
	w.member(t, emailPeer2892, "member")
	item := w.item(t, map[string]any{"title": "Close the shop", "text": tasks3731})
	at := w.path("/work/" + url.PathEscape(asString(item["reference"])))
	version := asInt(w.get(t, w.lead, asString(item["reference"]))["version"])
	texts := []string{strings.Replace(tasks3731, "[ ] Count", "[x] Count", 1), strings.Replace(tasks3731, "[ ] Lock", "[x] Lock", 1)}
	var both sync.WaitGroup
	statuses := make([]int, 2)
	for i, c := range []*client{w.lead, w.peer} {
		both.Go(func() {
			statuses[i], _ = c.rest(http.MethodPatch, at, jsonBody(t, map[string]any{"text": texts[i], "base_version": version}))
		})
	}
	both.Wait()
	if !(succeeded(statuses[0]) && statuses[1] == http.StatusConflict) && !(succeeded(statuses[1]) && statuses[0] == http.StatusConflict) {
		t.Fatalf("two at once were answered %v, want one saved and one told", statuses)
	}
	won := 0
	if succeeded(statuses[1]) {
		won = 1
	}
	if got := asString(w.get(t, w.lead, asString(item["reference"]))["text"]); got != texts[won] {
		t.Errorf("the item says %q, want what was saved: %q", got, texts[won])
	}
}

func TestIssue3731_TwentyThousandCharacters(t *testing.T) {
	w := newWork3259(t, "Long")
	c := w.lead
	thing := w.item(t, map[string]any{"title": "Order the tills"})
	page, ref := asString(thing["id"]), asString(thing["reference"])
	asset := issue2290Asset(t, connect(t), "3731 long")
	admin := connect(t)
	// Characters and not bytes are counted.
	fits, over := strings.Repeat("é", longest3731), strings.Repeat("é", longest3731+1)
	for way, write := range map[string]func(text string) (bool, string){
		"the API": func(text string) (bool, string) {
			status, out := c.rest(http.MethodPost, threads3596, jsonBody(t, map[string]any{"target_type": "knowledge_page", "knowledge_page_id": page, "kind": "comment", "body": text, "format": "markdown"}))
			return succeeded(status), asJSON(out)
		},
		"manage_project": func(text string) (bool, string) {
			res, out, err := c.callRaw("manage_project", map[string]any{"command": "comment_add", "ref": ref, "body": text})
			return err == nil && !res.IsError, out
		},
		"manage_feedback": func(text string) (bool, string) {
			res, out, err := admin.callRaw("manage_feedback", map[string]any{"action": "create", "asset_id": asset, "kind": "comment", "body": text})
			return err == nil && !res.IsError, out
		},
	} {
		if ok, out := write(fits); !ok {
			t.Errorf("%s refused 20,000 characters: %.300s", way, out)
		}
		if ok, out := write(over); ok || !strings.Contains(out, "20000") || !strings.Contains(out, "20001") {
			t.Errorf("%s answered 20,001 characters with: %.300s", way, out)
		}
	}
	shown := rows(t, c.got(ofPage3596("", page)), "items")
	if len(shown) != 2 {
		t.Fatalf("the item has %d comments, want 2", len(shown))
	}
	for _, one := range shown {
		if got := asString(asList(one["events"])[0]["body"]); got != fits {
			t.Errorf("a long comment is shown with %d of its characters", len([]rune(got)))
		}
	}
	_, env := pages3724(t)
	browser3724(t, keyPeer2892, "20,001 characters are refused before they are sent", env...)
}

func TestIssue3731_TheKeyboardReachesEveryButton(t *testing.T) {
	_, env := pages3724(t)
	browser3724(t, keyPeer2892, "every button is reached and pressed with the keyboard and has a name", env...)
}

// TestIssue3731_AnOlderCommentReadsAsItDid: one that was written as plain text
// keeps its marks, and one in Markdown is Markdown.
func TestIssue3731_AnOlderCommentReadsAsItDid(t *testing.T) {
	w := newWork3259(t, "Older")
	page := asString(w.item(t, map[string]any{"title": "Order the tills"})["id"])
	thread := say3596(t, w.lead, page, "a * b * c and [ ] a box", map[string]any{"format": nil})
	if one := events3596(t, w.lead, thread)[0]; one["body"] != "a * b * c and [ ] a box" || one["format"] == "markdown" {
		t.Errorf("a comment without a format: %v", one)
	}
}
