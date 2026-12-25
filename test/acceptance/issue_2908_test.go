//go:build integration

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// #2908: one set of thread rules for the portal and agents. manage_feedback
// list, get, reply, resolve, request_validation and respond_validation are the
// portal's own routes served as the caller, as create, edit and delete
// already were; a status change tells the thread's author and participants
// when its undo window closes; the owner asks the author to validate from
// the thread; an asset's sign-off shows where its threads are listed; Recent
// lists knowledge-page threads; and the people on the General feedback list
// change a General thread's status.
//
// The browser cases are ui/e2e/thread-lifecycle, signed in with the key of
// the person each case names.
//
// Wire forms: manage_feedback list with target_type asset, collection,
// prompt, knowledge_page and standalone as JSON strings, each but standalone
// with its asset_id, collection_id, prompt_id or knowledge_page_id as a JSON
// string; get, reply, resolve, request_validation, respond_validation, edit
// and delete with thread_id, event_id, body and validation_result as JSON
// strings; create with asset_id, knowledge_page_id, prompt_id and body as
// JSON strings. Every call is sent as literal tools/call params.

const (
	devAnalystKey   = "acme-analyst-key"
	devAnalystEmail = "rachel.thompson@example.com"
	devEngineerKey  = "acme-engineer-key"
)

// threadBrowser2908 runs one case of ui/e2e/thread-lifecycle as the person
// key names.
func threadBrowser2908(t *testing.T, grep, key string, extra ...string) {
	t.Helper()
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/thread-lifecycle/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "THREAD_BASE_URL="+baseURL(), "THREAD_API_KEY="+key), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// share2908 shares an asset with one address and returns the share's id.
func share2908(t *testing.T, owner *client, assetID, email, permission string) string {
	t.Helper()
	status, out := owner.rest(http.MethodPost, "/api/v1/portal/assets/"+assetID+"/shares", jsonBody(t, map[string]any{
		"shared_with_email": email, "permission": permission,
	}))
	share, _ := out["share"].(map[string]any)
	id, _ := share["id"].(string)
	if (status != http.StatusCreated && status != http.StatusOK) || id == "" {
		t.Fatalf("sharing %s with %s: %d %v", assetID, email, status, out)
	}
	return id
}

// open2908 opens a thread as c and returns its id.
func open2908(t *testing.T, c *client, body map[string]any) string {
	t.Helper()
	if body["kind"] == nil {
		body["kind"] = "comment"
	}
	status, thread := c.rest(http.MethodPost, "/api/v1/portal/threads", jsonBody(t, body))
	id, _ := thread["id"].(string)
	if status != http.StatusCreated || id == "" {
		t.Fatalf("opening a thread %v: %d %v", body, status, thread)
	}
	return id
}

// portalJSON sends one portal request as c, with body encoded when present.
func portalJSON(t *testing.T, c *client, method, path string, body map[string]any) (int, map[string]any) {
	t.Helper()
	if body == nil {
		return c.rest(method, path, http.NoBody)
	}
	return c.rest(method, path, jsonBody(t, body))
}

// feedback2908 calls manage_feedback as c and returns the result, its text
// and its JSON.
func feedback2908(t *testing.T, c *client, args map[string]any) (*mcp.CallToolResult, string, map[string]any) {
	t.Helper()
	res, text, err := c.callRaw("manage_feedback", args)
	if err != nil {
		t.Fatalf("manage_feedback %v: %v", args, err)
	}
	var out map[string]any
	if !res.IsError {
		_ = json.Unmarshal([]byte(text), &out)
	}
	return res, text, out
}

// agree2908 holds the portal's answer and the tool's to one request to the
// same rule: both allowed, or both refused with the portal's reason. It
// reports whether the request was allowed.
func agree2908(t *testing.T, cell string, status int, answer map[string]any, res *mcp.CallToolResult, text string) bool {
	t.Helper()
	portalOK := status >= 200 && status < 300
	if portalOK != !res.IsError {
		t.Errorf("%s: the portal answered %d %v and the tool %v %s", cell, status, answer, !res.IsError, text)
		return portalOK
	}
	if !portalOK {
		detail, _ := answer["detail"].(string)
		if want := fmt.Sprintf("%s (HTTP %d)", detail, status); detail == "" || !strings.Contains(text, want) {
			t.Errorf("%s: the tool's refusal %q does not carry the portal's %q", cell, text, want)
		}
	}
	return portalOK
}

// bareClient2908 is a session for a person whose persona calls no tool or
// not platform_info, opened without the platform_info and search every other
// session starts with: a tool call shows the refusal itself, and the portal's
// routes answer it as they answer the person.
func bareClient2908(t *testing.T, token string) *client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sessionTimeout)
	t.Cleanup(cancel)
	target := baseURL()
	httpClient := &http.Client{Transport: authRoundTripper{key: token, base: http.DefaultTransport}}
	mc := mcp.NewClient(&mcp.Implementation{Name: "acceptance", Version: "1.0.0"}, nil)
	session, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: target, HTTPClient: httpClient}, nil)
	if err != nil {
		t.Fatalf("opening a session for the external person: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return &client{t: t, ctx: ctx, session: session, base: target, apiKey: token}
}

// TestIssue2908_EveryTargetListsReadsAndRepliesThroughTheTool: a person who
// is not an administrator opens a thread on an asset, a collection, a prompt,
// a knowledge page and the General channel, then lists, reads and replies to
// it through manage_feedback; each answer is the portal's.
func TestIssue2908_EveryTargetListsReadsAndRepliesThroughTheTool(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, devOwnerAPIKey)
	stamp := time.Now().UnixNano()
	assetID := issue2290Asset(t, owner, "2908 targets")
	coll := owner.call("manage_asset", map[string]any{"action": "create_collection", "name": fmt.Sprintf("acc-2908 %d", stamp)})
	collID, _ := coll["id"].(string)
	if collID == "" {
		collID, _ = coll["collection_id"].(string)
	}
	if collID == "" {
		t.Fatalf("creating the collection: %v", coll)
	}
	t.Cleanup(func() {
		_, _, _ = owner.callRaw("manage_asset", map[string]any{"action": "delete_collection", "collection_id": collID})
	})
	prompt := createPrompt1586(t, admin, fmt.Sprintf("acc-2908-%d", stamp), "acc-2908 prompt body")
	pageID := knowledgePage2908(t, admin)

	for _, tc := range []struct {
		target string
		ids    map[string]any
	}{
		{"asset", map[string]any{"asset_id": assetID}},
		{"collection", map[string]any{"collection_id": collID}},
		{"prompt", map[string]any{"prompt_id": prompt.id}},
		{"knowledge_page", map[string]any{"knowledge_page_id": pageID}},
		{"standalone", map[string]any{}},
	} {
		t.Run(tc.target, func(t *testing.T) {
			body := fmt.Sprintf("acc-2908 on a %s %d", tc.target, stamp)
			create := map[string]any{"body": body}
			if tc.target == "standalone" {
				create["target_type"] = "standalone"
			}
			for k, v := range tc.ids {
				create[k] = v
			}
			id := issue2371Create(t, owner, create)["id"].(string)

			list := map[string]any{"action": "list", "target_type": tc.target}
			query := "target_type=" + tc.target
			for k, v := range tc.ids {
				list[k] = v
				query += "&" + k + "=" + fmt.Sprint(v)
			}
			res, text, listed := feedback2908(t, owner, list)
			if res.IsError {
				t.Fatalf("listing the %s's threads: %s", tc.target, text)
			}
			status, portal := owner.rest(http.MethodGet, "/api/v1/portal/threads?"+query, http.NoBody)
			if status != http.StatusOK || portal["total"] != listed["total"] || !strings.Contains(fmt.Sprint(listed["threads"]), id) {
				t.Errorf("the tool lists %v of %v, the portal %d %v; want the same, with %s", listed["total"], tc.target, status, portal["total"], id)
			}

			if _, text, got := feedback2908(t, owner, map[string]any{"action": "get", "thread_id": id}); !strings.Contains(fmt.Sprint(got["events"]), body) {
				t.Errorf("reading the %s thread: %s", tc.target, text)
			}
			reply := fmt.Sprintf("acc-2908 reply on the %s %d", tc.target, stamp)
			if res, text, _ := feedback2908(t, owner, map[string]any{"action": "reply", "thread_id": id, "body": reply}); res.IsError {
				t.Fatalf("replying on the %s thread: %s", tc.target, text)
			}
			// A thread is read by whoever may open what it is on (#3100): the
			// owner's unshared asset or collection is not the administrator's.
			_, events := owner.rest(http.MethodGet, "/api/v1/portal/threads/"+id+"/events", http.NoBody)
			if !strings.Contains(fmt.Sprint(events["data"]), reply) {
				t.Errorf("the portal's timeline of the %s thread lacks the reply: %v", tc.target, events["data"])
			}
		})
	}
}

// knowledgePage2908 is the id of a knowledge page written for the test: the
// first of the list may be another test's, deleted a moment later.
func knowledgePage2908(t *testing.T, admin *client) string {
	t.Helper()
	title := fmt.Sprintf("Acceptance 2908 %d", time.Now().UnixNano())
	status, page := admin.rest(http.MethodPost, "/api/v1/portal/knowledge-pages", jsonBody(t, map[string]any{
		"title": title, "body": "# " + title + "\n", "force_new": true,
	}))
	id, _ := page["id"].(string)
	if status >= http.StatusBadRequest || id == "" {
		t.Fatalf("writing a knowledge page: %d %v", status, page)
	}
	t.Cleanup(func() { _, _ = admin.rest(http.MethodDelete, "/api/v1/portal/knowledge-pages/"+id, http.NoBody) })
	return id
}

// TestIssue2908_APromptsViewerReadsAndRepliesToItsThread: a thread an
// administrator opened on a global prompt is read and answered through
// manage_feedback by a person who can view the prompt and is not an
// administrator, as they can in the portal.
func TestIssue2908_APromptsViewerReadsAndRepliesToItsThread(t *testing.T) {
	admin := connect(t)
	viewer := connectAs(t, devOwnerAPIKey)
	stamp := time.Now().UnixNano()
	prompt := createPrompt1586(t, admin, fmt.Sprintf("acc-2908-pv-%d", stamp), "acc-2908 prompt for a viewer")
	body := fmt.Sprintf("acc-2908 does this prompt cover refunds %d", stamp)
	id := issue2371Create(t, admin, map[string]any{"prompt_id": prompt.id, "body": body})["id"].(string)

	if status, _ := viewer.rest(http.MethodGet, "/api/v1/portal/threads/"+id, http.NoBody); status != http.StatusOK {
		t.Fatalf("the viewer reading the prompt's thread in the portal: %d", status)
	}
	res, text, listed := feedback2908(t, viewer, map[string]any{"action": "list", "target_type": "prompt", "prompt_id": prompt.id})
	if res.IsError || !strings.Contains(fmt.Sprint(listed["threads"]), id) {
		t.Errorf("the viewer listing the prompt's threads: %s", text)
	}
	if _, text, got := feedback2908(t, viewer, map[string]any{"action": "get", "thread_id": id}); !strings.Contains(fmt.Sprint(got["events"]), body) {
		t.Errorf("the viewer reading the prompt's thread: %s", text)
	}
	reply := fmt.Sprintf("acc-2908 it does, from the second section %d", stamp)
	if res, text, _ := feedback2908(t, viewer, map[string]any{"action": "reply", "thread_id": id, "body": reply}); res.IsError {
		t.Fatalf("the viewer replying: %s", text)
	}
	_, events := admin.rest(http.MethodGet, "/api/v1/portal/threads/"+id+"/events", http.NoBody)
	if !strings.Contains(fmt.Sprint(events["data"]), reply) || !strings.Contains(fmt.Sprint(events["data"]), devOwnerEmail) {
		t.Errorf("the portal's timeline lacks the viewer's reply: %v", events["data"])
	}
}

// role2908 is one person in the thread rules table.
type role2908 struct {
	name string
	c    *client
}

// TestIssue2908_EveryThreadActionAllowsAndRefusesAsThePortalDoes: for each
// thread action manage_feedback offers and each person (the author, the
// item's owner, an editor, a viewer, a person with no access, an
// administrator and an external person shown the item), the tool and the
// portal route allow the same calls and refuse the same calls with the same
// reason. Each state-changing call is made on a thread of its own, opened
// alike, one for the portal and one for the tool.
func TestIssue2908_EveryThreadActionAllowsAndRefusesAsThePortalDoes(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, devOwnerAPIKey)
	peer := connectAs(t, devPeerAPIKey)
	internal := newPersona2290(t, admin, "2908roles", nil)
	ext := newPersona2290(t, admin, "2908ext", map[string]any{"external": true})
	author := newPerson2906(t, admin, internal, "2908au")
	editor := newPerson2906(t, admin, internal, "2908ed")
	viewer := newPerson2906(t, admin, internal, "2908vw")
	external := newPerson2290(t, admin, ext, "2908ex")
	assetID := issue2290Asset(t, owner, "2908 roles")
	share2908(t, owner, assetID, author.email, "viewer")
	share2908(t, owner, assetID, editor.email, "editor")
	share2908(t, owner, assetID, viewer.email, "viewer")
	share2908(t, owner, assetID, external.email, "viewer")

	roles := []role2908{
		{"author", author.mcp},
		{"owner", owner},
		{"editor", editor.mcp},
		{"viewer", viewer.mcp},
		{"no access", peer},
		{"administrator", admin},
		{"external", bareClient2908(t, external.idToken)},
	}
	stamp := time.Now().UnixNano()
	n := 0
	open := func() string {
		n++
		return open2908(t, author.mcp, map[string]any{"target_type": "asset", "asset_id": assetID, "body": fmt.Sprintf("acc-2908 table %d %d", stamp, n)})
	}
	authorReply := func(threadID string) string {
		status, ev := author.mcp.rest(http.MethodPost, "/api/v1/portal/threads/"+threadID+"/events", jsonBody(t, map[string]any{"body": "acc-2908 the author's reply"}))
		id, _ := ev["id"].(string)
		if status != http.StatusCreated || id == "" {
			t.Fatalf("the author's reply: %d %v", status, ev)
		}
		return id
	}
	askValidation := func(threadID string) {
		if status, out := owner.rest(http.MethodPost, "/api/v1/portal/threads/"+threadID+"/validation-request", http.NoBody); status != http.StatusOK {
			t.Fatalf("the owner asking for validation: %d %v", status, out)
		}
	}

	// call is one action as the portal request and the tool arguments that
	// make it on a thread, and what a thread needs before it.
	type call struct {
		action  string
		prepare func(threadID string) string // returns the event id the call names, if any
		portal  func(threadID, eventID string) (string, string, map[string]any)
		tool    func(threadID, eventID string) map[string]any
	}
	shared := open()
	calls := []call{
		{
			action: "list",
			portal: func(string, string) (string, string, map[string]any) {
				return http.MethodGet, "/api/v1/portal/threads?asset_id=" + assetID, nil
			},
			tool: func(string, string) map[string]any { return map[string]any{"action": "list", "asset_id": assetID} },
		},
		{
			action: "get",
			portal: func(string, string) (string, string, map[string]any) {
				return http.MethodGet, "/api/v1/portal/threads/" + shared, nil
			},
			tool: func(string, string) map[string]any { return map[string]any{"action": "get", "thread_id": shared} },
		},
		{
			action: "create",
			portal: func(string, string) (string, string, map[string]any) {
				return http.MethodPost, "/api/v1/portal/threads", map[string]any{"kind": "comment", "target_type": "asset", "asset_id": assetID, "body": "acc-2908 a new thread"}
			},
			tool: func(string, string) map[string]any {
				return map[string]any{"action": "create", "asset_id": assetID, "body": "acc-2908 a new thread"}
			},
		},
		{
			action: "reply",
			portal: func(id, _ string) (string, string, map[string]any) {
				return http.MethodPost, "/api/v1/portal/threads/" + id + "/events", map[string]any{"event_type": "comment", "body": "acc-2908 a reply"}
			},
			tool: func(id, _ string) map[string]any {
				return map[string]any{"action": "reply", "thread_id": id, "body": "acc-2908 a reply"}
			},
		},
		{
			action: "resolve",
			portal: func(id, _ string) (string, string, map[string]any) {
				return http.MethodPatch, "/api/v1/portal/threads/" + id, map[string]any{"status": "resolved"}
			},
			tool: func(id, _ string) map[string]any { return map[string]any{"action": "resolve", "thread_id": id} },
		},
		{
			action: "request_validation",
			portal: func(id, _ string) (string, string, map[string]any) {
				return http.MethodPost, "/api/v1/portal/threads/" + id + "/validation-request", nil
			},
			tool: func(id, _ string) map[string]any {
				return map[string]any{"action": "request_validation", "thread_id": id}
			},
		},
		{
			action:  "respond_validation",
			prepare: func(id string) string { askValidation(id); return "" },
			portal: func(id, _ string) (string, string, map[string]any) {
				return http.MethodPost, "/api/v1/portal/threads/" + id + "/validation", map[string]any{"result": "validated"}
			},
			tool: func(id, _ string) map[string]any {
				return map[string]any{"action": "respond_validation", "thread_id": id, "validation_result": "validated"}
			},
		},
		{
			action:  "edit",
			prepare: authorReply,
			portal: func(id, ev string) (string, string, map[string]any) {
				return http.MethodPatch, "/api/v1/portal/threads/" + id + "/events/" + ev, map[string]any{"body": "acc-2908 edited"}
			},
			tool: func(id, ev string) map[string]any {
				return map[string]any{"action": "edit", "thread_id": id, "event_id": ev, "body": "acc-2908 edited"}
			},
		},
		{
			action:  "delete",
			prepare: authorReply,
			portal: func(id, ev string) (string, string, map[string]any) {
				return http.MethodDelete, "/api/v1/portal/threads/" + id + "/events/" + ev, nil
			},
			tool: func(id, ev string) map[string]any {
				return map[string]any{"action": "delete", "thread_id": id, "event_id": ev}
			},
		},
	}
	readOnly := map[string]bool{"list": true, "get": true, "create": true}

	allowed := map[string]bool{}
	for _, r := range roles {
		for _, a := range calls {
			cell := r.name + " " + a.action
			portalThread, toolThread := shared, shared
			var portalEvent, toolEvent string
			if !readOnly[a.action] {
				portalThread, toolThread = open(), open()
				if a.prepare != nil {
					portalEvent, toolEvent = a.prepare(portalThread), a.prepare(toolThread)
				}
			}
			method, path, body := a.portal(portalThread, portalEvent)
			status, answer := portalJSON(t, r.c, method, path, body)
			res, text, out := feedback2908(t, r.c, a.tool(toolThread, toolEvent))
			if r.name == "external" {
				// An external person has no agent access: their persona is
				// denied every tool (docs/personas/overview.md), so their
				// row is the portal's, and the tool refuses each call.
				allowed[cell] = status >= 200 && status < 300
				if !res.IsError || !strings.Contains(text, `not permitted to call "manage_feedback"`) {
					t.Errorf("%s: the tool answered an external person %s", cell, text)
				}
				continue
			}
			ok := agree2908(t, cell, status, answer, res, text)
			allowed[cell] = ok
			if ok && a.action == "list" && fmt.Sprint(answer["total"]) != fmt.Sprint(out["total"]) {
				t.Errorf("%s: the portal lists %v threads and the tool %v", cell, answer["total"], out["total"])
			}
		}
	}

	// The table's rules, so it cannot pass by both surfaces allowing all.
	for cell, want := range map[string]bool{
		"owner resolve": true, "editor resolve": true, "author resolve": true, "administrator resolve": true,
		"viewer resolve": false, "no access get": false, "external get": false, "external reply": false, "external resolve": false, "viewer get": true,
		"author request_validation": false, "owner request_validation": true,
		"author respond_validation": true, "viewer respond_validation": false,
		"author edit": true, "viewer edit": false, "owner delete": true, "viewer delete": false,
	} {
		if allowed[cell] != want {
			t.Errorf("%s allowed = %v, want %v", cell, allowed[cell], want)
		}
	}
}

// statusRows2908 is the status change notices queued about a thread for one
// person, with whether each is still held back by its undo window.
func statusRows2908(t *testing.T, recipient, threadID string) (held, shown int) {
	t.Helper()
	db := devDB(t)
	err := db.QueryRowContext(t.Context(),
		`SELECT count(*) FILTER (WHERE visible_at > now()), count(*) FILTER (WHERE visible_at <= now())
		   FROM notifications
		  WHERE recipient = $1 AND payload->>'kind' = 'thread_status' AND payload->>'item_id' = $2`,
		recipient, threadID).Scan(&held, &shown)
	if err != nil {
		t.Fatalf("reading %s's status notices: %v", recipient, err)
	}
	return held, shown
}

// TestIssue2908_AResolvedThreadTellsTheAuthorWhenTheUndoWindowCloses: the
// owner resolves a thread through manage_feedback. The author's notice is
// held for the ten minutes the change can be undone, then is in their Inbox
// and their email saying it was resolved. A change undone within the window
// sends nothing. The window's close is reached by moving the held notice's
// time to now, which is what ten minutes passing does to it.
func TestIssue2908_AResolvedThreadTellsTheAuthorWhenTheUndoWindowCloses(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2908st", nil)
	// An owner of its own: one person's changes send a limited number of
	// notices a minute, and other criteria use up the shared owner's.
	owner := newPerson2906(t, admin, p, "2908own").mcp
	author := newPerson2906(t, admin, p, "2908st")
	assetID := issue2290Asset(t, owner, "2908 status")
	share2908(t, owner, assetID, author.email, "viewer")
	_, asset := owner.rest(http.MethodGet, "/api/v1/portal/assets/"+assetID, http.NoBody)
	name, _ := asset["name"].(string)

	told := open2908(t, author.mcp, map[string]any{"kind": "question", "target_type": "asset", "asset_id": assetID, "body": "acc-2908 is March final?"})
	res, text, out := feedback2908(t, owner, map[string]any{"action": "resolve", "thread_id": told})
	if res.IsError || out["status"] != "resolved" {
		t.Fatalf("the owner resolving: %s", text)
	}
	notice, _ := out["status_notice"].(map[string]any)
	at, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(notice["at"]))
	if notice["author"] != true || at.Sub(time.Now()) < 9*time.Minute {
		t.Errorf("the resolve answered status_notice %v, want the author told when the ten-minute window closes", notice)
	}
	if held, shown := statusRows2908(t, author.email, told); held != 1 || shown != 0 {
		t.Fatalf("right after the change the author has %d held and %d shown notices, want 1 held", held, shown)
	}
	subject := "Resolved: your feedback on “" + name + "”"
	for _, r := range inbox2906(t, sessionInbox(t, author.externalSession), author.email, name) {
		if r["subject"] == subject {
			t.Fatalf("the notice is in the author's Inbox inside the undo window: %v", r)
		}
	}

	if _, err := devDB(t).ExecContext(t.Context(),
		`UPDATE notifications SET visible_at = now(), scheduled_for = now()
		  WHERE recipient = $1 AND payload->>'kind' = 'thread_status' AND payload->>'item_id' = $2`, author.email, told); err != nil {
		t.Fatalf("closing the window: %v", err)
	}
	waitFor(t, "the status notice in the author's Inbox", func() (bool, string) {
		for _, r := range inbox2906(t, sessionInbox(t, author.externalSession), author.email, name) {
			if r["subject"] == subject {
				return true, ""
			}
		}
		return false, "no row saying " + subject
	})
	mailTo2743(t, "Resolved: your feedback", author.email)

	// Undone within the window: nothing is held, nothing is shown, nothing sent.
	undone := open2908(t, author.mcp, map[string]any{"target_type": "asset", "asset_id": assetID, "body": "acc-2908 typo in the title"})
	status, changed := owner.rest(http.MethodPatch, "/api/v1/portal/threads/"+undone, jsonBody(t, map[string]any{"status": "resolved"}))
	if status != http.StatusOK || changed["status_notice"] == nil {
		t.Fatalf("the owner resolving in the portal: %d %v", status, changed)
	}
	if held, _ := statusRows2908(t, author.email, undone); held != 1 {
		t.Fatalf("the portal's resolve held %d notices for the author, want 1", held)
	}
	_, events := owner.rest(http.MethodGet, "/api/v1/portal/threads/"+undone+"/events", http.NoBody)
	var eventID string
	for _, e := range asList(events["data"]) {
		if e["event_type"] == "status_change" || e["event_type"] == "resolution" {
			eventID, _ = e["id"].(string)
		}
	}
	if status, out := owner.rest(http.MethodPost, "/api/v1/portal/threads/"+undone+"/events/"+eventID+"/undo", http.NoBody); status != http.StatusOK {
		t.Fatalf("undoing the change %q: %d %v", eventID, status, out)
	}
	if held, shown := statusRows2908(t, author.email, undone); held != 0 || shown != 0 {
		t.Errorf("after the undo the author has %d held and %d shown notices, want none", held, shown)
	}
}

// TestIssue2908_TheOwnerAsksTheAuthorToValidateFromThePortal: in the portal
// the owner asks the person who raised a thread to validate it; the thread is
// in the author's Waiting for you list and their Awaiting my validation
// worklist, and they validate it there. Asking someone who can no longer open
// the item is refused, through the portal and the tool alike.
func TestIssue2908_TheOwnerAsksTheAuthorToValidateFromThePortal(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	analyst := connectAs(t, devAnalystKey)
	engineer := bareClient2908(t, devEngineerKey)
	assetID := issue2290Asset(t, owner, "2908 validate")
	share2908(t, owner, assetID, devAnalystEmail, "viewer")
	engineerShare := share2908(t, owner, assetID, "marcus.johnson@example.com", "viewer")
	body := fmt.Sprintf("acc-2908 the totals skip refunds %d", time.Now().UnixNano())
	id := open2908(t, analyst, map[string]any{"kind": "correction", "target_type": "asset", "asset_id": assetID, "body": body})
	if status, out := owner.rest(http.MethodPatch, "/api/v1/portal/threads/"+id, jsonBody(t, map[string]any{"status": "resolved"})); status != http.StatusOK {
		t.Fatalf("the owner resolving: %d %v", status, out)
	}

	threadBrowser2908(t, "asks the author to validate", devOwnerAPIKey,
		"THREAD_ASSET="+assetID, "THREAD_ID="+id, "THREAD_BODY="+body, "THREAD_AUTHOR="+devAnalystEmail)
	if _, thread := owner.rest(http.MethodGet, "/api/v1/portal/threads/"+id, http.NoBody); thread["validation_state"] != "pending" {
		t.Fatalf("after asking, the thread's validation is %v, want pending", thread["validation_state"])
	}
	if _, sme := analyst.rest(http.MethodGet, "/api/v1/portal/worklist/sme", http.NoBody); !strings.Contains(fmt.Sprint(sme["data"]), id) {
		t.Errorf("the thread is not in the analyst's Awaiting my validation list: %v", sme["data"])
	}

	threadBrowser2908(t, "says from the Inbox that it is fixed", devAnalystKey, "THREAD_ID="+id)
	if _, thread := owner.rest(http.MethodGet, "/api/v1/portal/threads/"+id, http.NoBody); thread["validation_state"] != "validated" {
		t.Errorf("after the analyst answered, the thread's validation is %v, want validated", thread["validation_state"])
	}

	gone := open2908(t, engineer, map[string]any{"target_type": "asset", "asset_id": assetID, "body": "acc-2908 the chart's axis is wrong"})
	if status, out := owner.rest(http.MethodDelete, "/api/v1/portal/shares/"+engineerShare, http.NoBody); status != http.StatusOK {
		t.Fatalf("revoking the engineer's share: %d %v", status, out)
	}
	status, answer := owner.rest(http.MethodPost, "/api/v1/portal/threads/"+gone+"/validation-request", http.NoBody)
	if status != http.StatusConflict {
		t.Errorf("asking a person who cannot open the asset: %d %v, want 409", status, answer)
	}
	res, text, _ := feedback2908(t, owner, map[string]any{"action": "request_validation", "thread_id": gone})
	agree2908(t, "asking a person who cannot open the asset", status, answer, res, text)
}

// TestIssue2908_TheSignoffShowsWhereTheThreadsAreListed: an asset shared with
// four people, two of whom approved, shows "Signed off by 2 of 5" where its
// threads are listed; an asset shared with nobody shows no sign-off.
func TestIssue2908_TheSignoffShowsWhereTheThreadsAreListed(t *testing.T) {
	owner := connectAs(t, devOwnerAPIKey)
	analyst := connectAs(t, devAnalystKey)
	engineer := bareClient2908(t, devEngineerKey)
	assetID := issue2290Asset(t, owner, "2908 signoff")
	for _, email := range []string{devAnalystEmail, "marcus.johnson@example.com", "david.park@example.com", devPeerEmailAddr} {
		share2908(t, owner, assetID, email, "viewer")
	}
	unshared := issue2290Asset(t, owner, "2908 unshared")
	id := open2908(t, analyst, map[string]any{"target_type": "asset", "asset_id": assetID, "body": "acc-2908 ready to publish"})
	for _, c := range []*client{analyst, engineer} {
		if status, out := c.rest(http.MethodPost, "/api/v1/portal/threads/"+id+"/events", jsonBody(t, map[string]any{"event_type": "approval", "body": "acc-2908 approved"})); status != http.StatusCreated {
			t.Fatalf("an approval: %d %v", status, out)
		}
	}
	if _, s := owner.rest(http.MethodGet, "/api/v1/portal/assets/"+assetID+"/signoff", http.NoBody); s["signed_off"] != float64(2) || s["stakeholders"] != float64(5) {
		t.Fatalf("the sign-off route answered %v, want 2 of 5", s)
	}
	if _, s := owner.rest(http.MethodGet, "/api/v1/portal/assets/"+unshared+"/signoff", http.NoBody); s["stakeholders"] != float64(1) {
		t.Fatalf("the unshared asset's sign-off: %v, want its owner alone", s)
	}
	threadBrowser2908(t, "sign-off shows", devOwnerAPIKey, "THREAD_ASSET="+assetID, "THREAD_UNSHARED="+unshared)
}

// activityHas2908 reports whether the caller's Recent lists the thread.
func activityHas2908(t *testing.T, c *client, threadID string) bool {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/feedback/activity?limit=200", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading Recent: %d %v", status, out)
	}
	for _, r := range asList(out["data"]) {
		if r["id"] == threadID {
			return true
		}
	}
	return false
}

// TestIssue2908_AKnowledgePageThreadIsInRecent: a thread on a knowledge page
// is in Recent for a person who can open knowledge pages, in the portal too,
// and not for a person whose persona has no Knowledge.
func TestIssue2908_AKnowledgePageThreadIsInRecent(t *testing.T) {
	admin := connect(t)
	analyst := connectAs(t, devAnalystKey)
	none := newPersona2290(t, admin, "2908nokn", map[string]any{"portal": map[string]any{"knowledge": "none"}})
	shut := newPerson2906(t, admin, none, "2908nk")
	body := fmt.Sprintf("acc-2908 this page names a retired tool %d", time.Now().UnixNano())
	id := issue2371Create(t, admin, map[string]any{"knowledge_page_id": knowledgePage2908(t, admin), "body": body})["id"].(string)

	if !activityHas2908(t, analyst, id) {
		t.Fatalf("the knowledge page's thread is not in the analyst's Recent")
	}
	if activityHas2908(t, shut.mcp, id) {
		t.Errorf("the knowledge page's thread is in Recent for a persona with no Knowledge")
	}
	threadBrowser2908(t, "knowledge page's thread is in Recent", devAnalystKey, "THREAD_BODY="+body)
}

// TestIssue2908_APersonOnTheGeneralListChangesAGeneralThreadsStatus: a person
// on the General feedback list resolves a General thread through the tool and
// in the portal; they change nothing else of it, and a person not on the list
// is refused alike by both.
func TestIssue2908_APersonOnTheGeneralListChangesAGeneralThreadsStatus(t *testing.T) {
	admin := connect(t)
	analyst := connectAs(t, devAnalystKey)
	peer := connectAs(t, devPeerAPIKey)
	notOnList := connectAs(t, devOwnerAPIKey)
	const path = "/api/v1/admin/settings/general-feedback"
	status, before := admin.rest(http.MethodGet, path, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the General feedback settings: %d %v", status, before)
	}
	t.Cleanup(func() {
		admin.rest(http.MethodPut, path, jsonBody(t, map[string]any{"recipients": before["recipients"], "acknowledge_author": before["acknowledge_author"]}))
	})
	putSettings(t, admin, path, map[string]any{
		"recipients":         map[string]any{"people": []string{devPeerEmailAddr}, "personas": []string{}, "channels": []string{}},
		"acknowledge_author": before["acknowledge_author"],
	})
	stamp := time.Now().UnixNano()
	general := func(label string) string {
		return open2908(t, analyst, map[string]any{"target_type": "standalone", "body": fmt.Sprintf("acc-2908 general %s %d", label, stamp)})
	}

	first := general("by tool")
	status, answer := notOnList.rest(http.MethodPatch, "/api/v1/portal/threads/"+first, jsonBody(t, map[string]any{"status": "resolved"}))
	res, text, _ := feedback2908(t, notOnList, map[string]any{"action": "resolve", "thread_id": first})
	if agree2908(t, "a person not on the list resolving", status, answer, res, text) {
		t.Errorf("a person not on the General feedback list resolved a General thread")
	}
	if status, out := peer.rest(http.MethodPatch, "/api/v1/portal/threads/"+first, jsonBody(t, map[string]any{"visibility": "shared"})); status != http.StatusForbidden {
		t.Errorf("the person on the list changing who sees the thread: %d %v, want 403", status, out)
	}
	if _, thread := peer.rest(http.MethodGet, "/api/v1/portal/threads/"+first, http.NoBody); fmt.Sprint(thread["permissions"]) == "" ||
		thread["permissions"].(map[string]any)["change_status"] != true {
		t.Errorf("the thread offers the person on the list %v, want change_status", thread["permissions"])
	}
	if res, text, out := feedback2908(t, peer, map[string]any{"action": "resolve", "thread_id": first}); res.IsError || out["status"] != "resolved" {
		t.Errorf("the person on the list resolving through the tool: %s", text)
	}

	second := general("in the portal")
	threadBrowser2908(t, "General feedback list resolves", devPeerAPIKey, "THREAD_ID="+second)
	if _, thread := admin.rest(http.MethodGet, "/api/v1/portal/threads/"+second, http.NoBody); thread["status"] != "resolved" {
		t.Errorf("after the portal's change the General thread is %v, want resolved", thread["status"])
	}
}
