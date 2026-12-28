//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// #2907: the Inbox opens on Waiting on you, one list of everything that
// needs the signed-in person to act (threads needing resolution, threads
// awaiting their validation, unread mentions, access requests, approval
// requests they can decide, insights awaiting review), each acted on in
// place, counted once on the rail, the tab and Home. Every signed-in person
// reaches it; each source keeps its own area, and a person named on an
// approval request decides it whatever their areas.
//
// The browser cases are ui/e2e/waiting-on-you, signed in with the key of the
// person each case names.
//
// Wire forms: GET /api/v1/portal/waiting takes no body. Each decision is the
// route its own page uses: POST /api/v1/portal/access-requests/{id}/approve
// with permission as a JSON string and /decline with no body;
// manage_approval decide with id and decision as JSON strings; PATCH
// /api/v1/portal/threads/{id} with status as a JSON string and POST
// /api/v1/portal/threads/{id}/events with body as a JSON string, sent by the
// portal's own forms in the browser cases. A persona's portal block is sent
// to the admin API as a JSON object of booleans and strings.

// waitBrowser2907 runs one case of ui/e2e/waiting-on-you as the person key
// names.
func waitBrowser2907(t *testing.T, grep, key string, extra ...string) {
	t.Helper()
	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/waiting-on-you/playwright.config.ts", "--grep", grep)
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(append(os.Environ(), "WAIT_BASE_URL="+baseURL(), "WAIT_API_KEY="+key), extra...)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", baseURL(), out)
	if err != nil {
		t.Fatalf("the browser case %q failed: %v", grep, err)
	}
}

// keyed2907 is a person who signed in, with an API key issued against their
// account, so the browser signs in as them and a session calls as them.
type keyed2907 struct {
	email, key string
	c          *client
}

func newKeyed2907(t *testing.T, admin *client, p persona2290, label string) keyed2907 {
	t.Helper()
	email, key := signIn2907(t, admin, p, label)
	return keyed2907{email: email, key: key, c: connectAs(t, key)}
}

// signIn2907 is a new person of the persona and a key that is theirs. A person
// from outside has no tools, so theirs is for the portal alone.
func signIn2907(t *testing.T, admin *client, p persona2290, label string) (email, key string) {
	t.Helper()
	s := newPerson2290(t, admin, p, label)
	name := fmt.Sprintf("acc-2907-%s-%d", label, time.Now().UnixNano())
	status, out := admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{
		"name": name, "user_email": s.email, "description": "Acceptance #2907",
	}))
	key, _ = out["key"].(string)
	if (status != http.StatusCreated && status != http.StatusOK) || key == "" {
		t.Fatalf("issuing a key for %s: %d %v", s.email, status, out)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	return s.email, key
}

// waiting2907 is the caller's Waiting on you and its raw answer.
func waiting2907(t *testing.T, c *client) (entries []map[string]any, total float64, raw string) {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/waiting?limit=200", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading Waiting on you: %d %v", status, out)
	}
	total, _ = out["total"].(float64)
	return asList(out["data"]), total, fmt.Sprint(out)
}

// entry2907 is the caller's waiting entry of kind with id, or nil.
func entry2907(t *testing.T, c *client, kind, id string) map[string]any {
	t.Helper()
	entries, _, _ := waiting2907(t, c)
	for _, e := range entries {
		if e["kind"] == kind && e["id"] == id {
			return e
		}
	}
	return nil
}

// asset2907 saves an asset as c and returns its id and name.
func asset2907(t *testing.T, c *client, label string) (string, string) {
	t.Helper()
	name := fmt.Sprintf("acc-2907 %s %d", label, time.Now().UnixNano())
	saved := c.call("save_asset", map[string]any{
		"name": name, "content_type": "text/html", "content": "<p>acc-2907</p>", "description": "Acceptance #2907.",
	})
	id, _ := saved["asset_id"].(string)
	if id == "" {
		t.Fatalf("saving %s: %v", name, saved)
	}
	t.Cleanup(func() { _, _, _ = c.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": id}) })
	return id, name
}

// accessRequest2907 asks, as c, to open the item at base (an asset's or a
// collection's portal path) and returns the request's id.
func accessRequest2907(t *testing.T, c *client, base string) string {
	t.Helper()
	status, out := c.rest(http.MethodPost, base+"/access-requests", jsonBody(t, map[string]any{"message": "acc-2907 for the review"}))
	id, _ := out["id"].(string)
	if (status != http.StatusCreated && status != http.StatusOK) || id == "" {
		t.Fatalf("asking to open %s: %d %v", base, status, out)
	}
	return id
}

// approverPolicy2907 is a call policy holding every call for one person to
// approve.
func approverPolicy2907(email string) string {
	return fmt.Sprintf(`def decide(_call):
    """Holds every call for %s."""
    return platform.require_approval([%q], "Every call waits for them.")
`, email, email)
}

// approval2907 files a call request, as the administrator, that a policy
// names approver on, and returns its id. When the test ends, a request left
// pending is declined, and a call that was approved is made: an approval nobody
// spent would let the administrator's next held call through.
func approval2907(t *testing.T, admin *client, approver string) string {
	t.Helper()
	heldFor(t, admin, map[string]any{"users": []string{devAdminEmail2907}}, approverPolicy2907(approver))
	id := submitCall(t, admin, 1)
	t.Cleanup(func() {
		_, _, _ = admin.callRaw("manage_approval", map[string]any{"command": "decide", "id": id, "decision": "deny"})
		if got := admin.call("manage_approval", map[string]any{"command": "get", "id": id}); got["status"] == "approved" {
			echoPut(t, admin, handlerNonce("t2907-spent"), map[string]any{})
		}
	})
	return id
}

const devAdminEmail2907 = "admin@example.com"

// world2907 is a person with one thing of each kind waiting on them: a
// thread needing resolution on an asset they own, a mention in another
// thread, a request to open a collection they own, and an approval request
// they are named on.
type world2907 struct {
	me                                  keyed2907
	analyst, peer                       *client
	assetID, collID                     string
	thread, mentionThread, access, appr string
}

func newWorld2907(t *testing.T, admin *client) world2907 {
	t.Helper()
	p := newPersona2290(t, admin, "2907me", nil)
	w := world2907{me: newKeyed2907(t, admin, p, "2907me"), analyst: connectAs(t, devAnalystKey), peer: connectAs(t, devPeerAPIKey)}
	w.assetID, _ = asset2907(t, w.me.c, "waiting")
	share2908(t, w.me.c, w.assetID, devAnalystEmail, "viewer")
	stamp := time.Now().UnixNano()
	w.thread = open2908(t, w.analyst, map[string]any{
		"kind": "question", "target_type": "asset", "asset_id": w.assetID, "requires_resolution": true,
		"body": fmt.Sprintf("acc-2907 is the March total final %d", stamp),
	})
	w.mentionThread = open2908(t, w.analyst, map[string]any{
		"target_type": "asset", "asset_id": w.assetID, "requires_resolution": false,
		"body": fmt.Sprintf("acc-2907 %s can you check the legend %d", mentionOf(w.me.email), stamp),
	})
	coll := w.me.c.call("manage_asset", map[string]any{"action": "create_collection", "name": fmt.Sprintf("acc-2907 %d", stamp)})
	w.collID, _ = coll["id"].(string)
	if w.collID == "" {
		w.collID, _ = coll["collection_id"].(string)
	}
	if w.collID == "" {
		t.Fatalf("creating the collection: %v", coll)
	}
	t.Cleanup(func() {
		_, _, _ = w.me.c.callRaw("manage_asset", map[string]any{"action": "delete_collection", "collection_id": w.collID})
	})
	w.access = accessRequest2907(t, w.peer, "/api/v1/portal/collections/"+w.collID)
	w.appr = approval2907(t, admin, w.me.email)
	waitFor(t, "four things waiting on the person", func() (bool, string) {
		entries, total, _ := waiting2907(t, w.me.c)
		return total == 4, fmt.Sprintf("%v: %v", total, entries)
	})
	return w
}

// TestIssue2907_WaitingOnYouListsEverySourceWithOneCount: a person with a
// thread needing resolution, a mention, an access request and an approval
// request waiting on them sees all four in Waiting on you, and the rail
// badge, the tab and Home all show 4.
func TestIssue2907_WaitingOnYouListsEverySourceWithOneCount(t *testing.T) {
	admin := connect(t)
	w := newWorld2907(t, admin)
	entries, _, _ := waiting2907(t, w.me.c)
	kinds := map[string]string{}
	for _, e := range entries {
		kinds[fmt.Sprint(e["kind"])] = fmt.Sprint(e["id"])
	}
	if kinds["feedback"] != w.thread || kinds["access_request"] != w.access || kinds["approval"] != w.appr || kinds["mention"] == "" {
		t.Errorf("Waiting on you lists %v, want the thread %s, a mention, the access request %s and the approval %s",
			kinds, w.thread, w.access, w.appr)
	}
	for _, e := range entries {
		if e["title"] == "" || e["since"] == nil || e["link"] == "" {
			t.Errorf("an entry does not say what it is, since when and where it lives: %v", e)
		}
	}
	waitBrowser2907(t, "listed and counted once", w.me.key, "WAIT_COUNT=4")
}

// TestIssue2907_TheOwnerRepliesAndResolvesFromTheInbox: the owner replies to
// a thread needing resolution and resolves it from Waiting on you, without
// opening the asset.
func TestIssue2907_TheOwnerRepliesAndResolvesFromTheInbox(t *testing.T) {
	admin := connect(t)
	w := newWorld2907(t, admin)
	reply := fmt.Sprintf("acc-2907 yes, it closed on the 3rd %d", time.Now().UnixNano())
	waitBrowser2907(t, "replies to a thread and resolves it", w.me.key,
		"WAIT_THREAD="+w.thread, "WAIT_AUTHOR="+devAnalystEmail, "WAIT_REPLY="+reply)
	// A thread is read by whoever may open what it is on (#3100): the asset
	// is the owner's, shared with the analyst, not with the administrator.
	_, thread := w.me.c.rest(http.MethodGet, "/api/v1/portal/threads/"+w.thread, http.NoBody)
	if thread["status"] != "resolved" {
		t.Errorf("the thread is %v after the owner resolved it from the Inbox", thread["status"])
	}
	_, events := w.me.c.rest(http.MethodGet, "/api/v1/portal/threads/"+w.thread+"/events", http.NoBody)
	if s := fmt.Sprint(events["data"]); !strings.Contains(s, reply) || !strings.Contains(s, w.me.email) {
		t.Errorf("the owner's reply from the Inbox is not on the thread: %v", events["data"])
	}
	if entry2907(t, w.me.c, "feedback", w.thread) != nil {
		t.Errorf("the resolved thread is still waiting on the owner")
	}
}

// TestIssue2907_TheOwnerApprovesAnAccessRequestFromTheInbox: the owner
// approves a request to open their collection from Waiting on you; the
// requester can open it and the entry leaves the list.
func TestIssue2907_TheOwnerApprovesAnAccessRequestFromTheInbox(t *testing.T) {
	admin := connect(t)
	w := newWorld2907(t, admin)
	if status, _ := w.peer.rest(http.MethodGet, "/api/v1/portal/collections/"+w.collID, http.NoBody); status == http.StatusOK {
		t.Fatalf("the requester opens the collection before the request is decided")
	}
	waitBrowser2907(t, "approves an access request", w.me.key, "WAIT_REQUEST="+w.access)
	if status, out := w.peer.rest(http.MethodGet, "/api/v1/portal/collections/"+w.collID, http.NoBody); status != http.StatusOK {
		t.Errorf("after approval the requester opening the collection: %d %v", status, out)
	}
	if entry2907(t, w.me.c, "access_request", w.access) != nil {
		t.Errorf("the approved request is still waiting on the owner")
	}
}

// approvalLink2907 is the link in the approval email to recipient about the
// request, on the address the suite reaches.
func approvalLink2907(t *testing.T, recipient, requestID string) string {
	t.Helper()
	var link string
	pattern := regexp.MustCompile(`https?://[^"'\s<>]+/portal/approvals/` + regexp.QuoteMeta(url.PathEscape(requestID)))
	waitFor(t, "the approval email to "+recipient, func() (bool, string) {
		for _, m := range mailsWith2906(t, recipient, "requests your approval") {
			if found := pattern.FindString(m.html + m.text); found != "" {
				link = found
				return true, ""
			}
		}
		return false, "no email linking to the request"
	})
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("the email's link %q: %v", link, err)
	}
	return strings.TrimRight(baseURL(), "/") + u.Path
}

// TestIssue2907_ANamedApproverWithoutFeedbackOrAutomationsDecidesIt: a
// person whose persona has neither Feedback nor Automations is named on an
// approval request. Their Inbox lists it and no feedback thread, though a
// thread on their asset needs resolution, and they were sent nothing about
// the thread; the email's link opens the request, and they approve it there.
func TestIssue2907_ANamedApproverWithoutFeedbackOrAutomationsDecidesIt(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2907nofa", map[string]any{"portal": map[string]any{"feedback": false, "automations": false}})
	me := newKeyed2907(t, admin, p, "2907nofa")
	analyst := connectAs(t, devAnalystKey)
	assetID, _ := asset2907(t, me.c, "no feedback")
	share2908(t, me.c, assetID, devAnalystEmail, "viewer")
	body := fmt.Sprintf("acc-2907 the June column is empty %d", time.Now().UnixNano())
	thread := open2908(t, analyst, map[string]any{"kind": "question", "target_type": "asset", "asset_id": assetID, "requires_resolution": true, "body": body})
	id := approval2907(t, admin, me.email)

	waitFor(t, "the approval waiting on the named approver", func() (bool, string) {
		return entry2907(t, me.c, "approval", id) != nil, "not listed"
	})
	for _, path := range []string{"/api/v1/portal/waiting?limit=200", "/api/v1/portal/notifications?per_page=200"} {
		_, out := me.c.rest(http.MethodGet, path, http.NoBody)
		if s := fmt.Sprint(out); strings.Contains(s, thread) || strings.Contains(s, body) {
			t.Errorf("%s names a feedback thread to a persona without Feedback: %v", path, out)
		}
	}
	link := approvalLink2907(t, me.email, id)
	// The thread was opened before the request, so a row about it would be
	// queued by now: none was written, so none was emailed either.
	_, sent := admin.rest(http.MethodGet, "/api/v1/admin/notifications?per_page=200&recipient="+url.QueryEscape(me.email), http.NoBody)
	if s := fmt.Sprint(sent); strings.Contains(s, thread) || strings.Contains(s, body) {
		t.Errorf("a notification about a feedback thread was sent to a persona without Feedback: %v", sent)
	}
	waitBrowser2907(t, "named approver decides", me.key, "WAIT_APPROVAL="+id, "WAIT_LINK="+link)
	if got := admin.call("manage_approval", map[string]any{"command": "get", "id": id}); got["status"] != "approved" || got["decided_by"] != me.email {
		t.Errorf("the request after the named approver approved it: %v", got)
	}
}

// TestIssue2907_AnOwnerWithoutFeedbackSeesAnAccessRequest: a person whose
// persona has no Feedback receives a request to open their asset and sees it
// in their Inbox, whose link opens Waiting on you.
func TestIssue2907_AnOwnerWithoutFeedbackSeesAnAccessRequest(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2907nof", map[string]any{"portal": map[string]any{"feedback": false}})
	me := newKeyed2907(t, admin, p, "2907nof")
	assetID, name := asset2907(t, me.c, "asked")
	id := accessRequest2907(t, connectAs(t, devPeerAPIKey), "/api/v1/portal/assets/"+assetID)
	waitFor(t, "the access request waiting on the owner", func() (bool, string) {
		return entry2907(t, me.c, "access_request", id) != nil, "not listed"
	})
	var link string
	waitFor(t, "the access request's notification", func() (bool, string) {
		for _, r := range inbox2906(t, clientInbox(me.c), me.email, name) {
			link, _ = r["link"].(string)
			return true, ""
		}
		return false, "no notification about " + name
	})
	if !strings.HasSuffix(link, "/portal/feedback#waiting") {
		t.Errorf("the access request's notification links to %q, want Waiting on you", link)
	}
	waitBrowser2907(t, "reaches an owner without Feedback", me.key, "WAIT_REQUEST="+id)
}

// TestIssue2907_EveryNotificationLinksToAPageItsRecipientOpens: a person
// whose persona has no Automations is told their scheduled automation
// failed; the link they are given, in the Inbox and the email, opens their
// Inbox's Notifications rather than a run page that would refuse them. The
// link of every notification kind, judged against a recipient without the
// area its page belongs to, is TestEveryKindsLinkOpensForItsRecipient in
// internal/platform/notifydelivery; this is the same guard on the platform.
func TestIssue2907_EveryNotificationLinksToAPageItsRecipientOpens(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2907noau", map[string]any{"portal": map[string]any{"automations": false}})
	me := newKeyed2907(t, admin, p, "2907noau")
	name := fmt.Sprintf("acc-2907-failing-%d", time.Now().UnixNano())
	me.c.saveScript(map[string]any{
		"command": "create", "name": name, "display_name": name,
		"source": `
def main():
    """Fails the way a nightly load does when the warehouse is short."""
    fail("the warehouse returned 0 rows for yesterday", retryable = False)
`,
	}, nil)
	t.Cleanup(func() { _, _, _ = me.c.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	got := me.c.call("manage_script", map[string]any{"command": "get", "name": name})
	scriptID, _ := got["id"].(string)
	me.c.scheduleSet(name, "* * * * *", "UTC", nil)
	t.Cleanup(func() { me.c.schedulesOff(name) })
	fireNow1986(t, scriptID)

	var link string
	waitFor(t, "the run failure in the owner's Inbox", func() (bool, string) {
		for _, r := range inbox2906(t, clientInbox(me.c), me.email, name) {
			if r["kind"] == "script_run" {
				link, _ = r["link"].(string)
				return true, ""
			}
		}
		return false, "no run failure row"
	})
	if !strings.HasSuffix(link, "/portal/feedback#notifications") {
		t.Errorf("a recipient without Automations is linked to %q, want their Inbox's Notifications", link)
	}
	for _, m := range mailsWith2906(t, me.email, name) {
		if strings.Contains(m.html, "/portal/automations/") {
			t.Errorf("the email links a recipient without Automations to an automation page")
		}
	}
}

// TestIssue2907_HomeOpensAKnowledgePageThread: a person mentioned in a thread
// on a knowledge page opens it from Home's Waiting on you.
func TestIssue2907_HomeOpensAKnowledgePageThread(t *testing.T) {
	admin := connect(t)
	p := newPersona2290(t, admin, "2907home", nil)
	me := newKeyed2907(t, admin, p, "2907home")
	body := fmt.Sprintf("acc-2907 %s is this page still right %d", mentionOf(me.email), time.Now().UnixNano())
	thread := issue2371Create(t, admin, map[string]any{"knowledge_page_id": knowledgePage2908(t, admin), "body": body})["id"].(string)
	var title string
	waitFor(t, "the mention on Home's list", func() (bool, string) {
		entries, _, _ := waiting2907(t, me.c)
		for _, e := range entries {
			if about, _ := e["about"].(map[string]any); e["kind"] == "mention" && about["id"] == thread {
				title, _ = e["title"].(string)
				return true, ""
			}
		}
		return false, fmt.Sprint(entries)
	})
	waitBrowser2907(t, "Home opens a knowledge page", me.key, "WAIT_THREAD="+thread, "WAIT_TITLE="+title,
		"WAIT_BODY="+strings.TrimPrefix(body, "acc-2907 "+mentionOf(me.email)+" "))
}

// TestIssue2907_ADeclinedRequestReadsDeclined: an approval request an
// administrator declined reads Declined on its page and in the Approvals
// list; an access request the owner declines from the Inbox reads Declined,
// and the requester is told it was declined. The stored values stay denied
// and declined.
func TestIssue2907_ADeclinedRequestReadsDeclined(t *testing.T) {
	admin := connect(t)
	owner := connectAs(t, devOwnerAPIKey)
	appr := approval2907(t, admin, devPeerEmailAddr)
	if out := admin.call("manage_approval", map[string]any{"command": "decide", "id": appr, "decision": "deny"}); out["status"] != "denied" {
		t.Fatalf("declining the approval request: %v", out)
	}
	waitBrowser2907(t, "declined approval request reads Declined", defaultDevAPIKey, "WAIT_APPROVAL="+appr)

	assetID := issue2290Asset(t, owner, "2907 declined")
	_, asset := owner.rest(http.MethodGet, "/api/v1/portal/assets/"+assetID, http.NoBody)
	name, _ := asset["name"].(string)
	peer := connectAs(t, devPeerAPIKey)
	access := accessRequest2907(t, peer, "/api/v1/portal/assets/"+assetID)
	waitFor(t, "the access request waiting on the owner", func() (bool, string) {
		return entry2907(t, owner, "access_request", access) != nil, "not listed"
	})
	waitBrowser2907(t, "declining an access request", devOwnerAPIKey, "WAIT_REQUEST="+access)
	if entry2907(t, owner, "access_request", access) != nil {
		t.Errorf("the declined request is still waiting on the owner")
	}
	waitFor(t, "the requester told the request was declined", func() (bool, string) {
		for _, r := range inbox2906(t, clientInbox(peer), devPeerEmailAddr, name) {
			if r["kind"] == "access_decision" && strings.HasPrefix(fmt.Sprint(r["subject"]), "Access declined: ") {
				return true, ""
			}
		}
		return false, "no decision row saying no"
	})
	if status, _ := peer.rest(http.MethodGet, "/api/v1/portal/assets/"+assetID, http.NoBody); status == http.StatusOK {
		t.Errorf("the requester opens the asset after the request was declined")
	}
}
