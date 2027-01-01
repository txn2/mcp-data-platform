//go:build integration

package acceptance

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

// Acceptance for #3603: two to eight people have a chat of their own. They and their
// assistants read it, and nobody else does: not an administrator, not an automation,
// not a key that somebody else made for one of them. What it says and its files are
// encrypted where they are stored. What the page of a chat shows, the portal's own
// suite holds (ui/e2e/chat).
//
// Wire forms: a chat is started with a JSON object whose people is an array of
// addresses, sent with one, with three, with eight and empty. A message is sent as
// #3602 sends it. A caller is signed in with the portal's session cookie, and with an
// API key in X-API-Key and in Authorization.

// person3603 is somebody with a key they made for themselves.
type person3603 struct {
	email, key string
	c          *client
}

// signedIn3603 is a person of the identity provider, in a browser, with a key they make
// there, as anybody makes one on the page API keys.
func signedIn3603(t *testing.T, email, password string) (person3603, *http.Client) {
	t.Helper()
	browser := browserSignIn(t, baseURL(), email, password)
	status, me := browse3603(t, browser, http.MethodGet, issue1759MePath, "", nil)
	csrf := asString(me["csrf_token"])
	if status != http.StatusOK || csrf == "" {
		t.Fatalf("reading who signed in: %d %v", status, me)
	}
	name := "acc-3603-" + unique1568()
	status, made := browse3603(t, browser, http.MethodPost, issue1759PortalKeysPath, csrf, map[string]any{"name": name, "description": "Acceptance #3603", "expires_in": "24h"})
	key := asString(made["key"])
	if status != http.StatusCreated || key == "" {
		t.Fatalf("making a key: %d %v", status, made)
	}
	t.Cleanup(func() {
		browse3603(t, browser, http.MethodDelete, issue1759PortalKeysPath+"/"+name, csrf, nil)
	})
	return person3603{email: email, key: key, c: connectAs(t, key)}, browser
}

// browse3603 is a request of a page, with the session cookie of browser.
func browse3603(t *testing.T, browser *http.Client, method, path, csrf string, body map[string]any) (int, map[string]any) {
	t.Helper()
	var b bytes.Buffer
	if body != nil {
		_, _ = b.ReadFrom(jsonBody(t, body))
	}
	req, err := http.NewRequestWithContext(context.Background(), method, baseURL()+path, &b)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	res, err := browser.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// newPerson3603 is somebody new, with an account and a key of their own making. The key
// is made by the administrator's route and then said to be theirs, since an account of
// the identity provider for each of ten people is what the development realm lacks.
func newPerson3603(t *testing.T, admin *client, first, last string) person3603 {
	t.Helper()
	mark := unique1568()
	email := strings.ToLower(first) + "." + mark + "@example.com"
	db := devDB(t)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO users (email, first_name, last_name, confirmed, email_verified, roles, roles_seen_at, last_seen_at) VALUES ($1, $2, $3, TRUE, TRUE, '["collaborator"]', NOW(), NOW())`, email, first, last); err != nil {
		t.Fatalf("adding %s: %v", email, err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM users WHERE email = $1`, email)
		_, _ = db.ExecContext(context.Background(), `DELETE FROM identity_subjects WHERE address = $1`, email)
	})
	if _, err := db.ExecContext(t.Context(), `INSERT INTO identity_subjects (address, subject, from_person) VALUES ($1, $2, TRUE)`, email, "acc-3603-"+mark); err != nil {
		t.Fatalf("recording the sign-in of %s: %v", email, err)
	}
	p := person3603{email: email, key: keyFor3603(t, admin, email)}
	if _, err := db.ExecContext(t.Context(), `UPDATE api_keys SET created_by = user_email WHERE LOWER(user_email) = $1`, email); err != nil {
		t.Fatal(err)
	}
	p.c = connectAs(t, p.key)
	return p
}

// keyFor3603 is a key that the administrator makes for somebody.
func keyFor3603(t *testing.T, admin *client, email string) string {
	t.Helper()
	name := "acc-3603-" + unique1568()
	status, made := admin.rest(http.MethodPost, issue1759AdminKeysPath, jsonBody(t, map[string]any{"name": name, "user_email": email, "description": "Acceptance #3603"}))
	key := asString(made["key"])
	if key == "" {
		t.Fatalf("making a key for %s: %d %v", email, status, made)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, issue1759AdminKeysPath+"/"+name, http.NoBody) })
	return key
}

// start3603 is the chat of p and the others.
func start3603(t *testing.T, p person3603, want int, others ...string) map[string]any {
	t.Helper()
	if others == nil {
		others = []string{}
	}
	return chat3602(t, p.c, want, http.MethodPost, "", map[string]any{"people": others})
}

// stored3603 is a stored file, nothing where there is none.
func stored3603(t *testing.T, key string) []byte {
	t.Helper()
	body, _ := assetStore(t).get(key)
	return body
}

// TestIssue3603_TheSamePeopleHaveOneChat is criterion 1: two people talk, and four do,
// and whoever of them starts it again is in the same chat. A new one does not show what
// the one of fewer people says.
func TestIssue3603_TheSamePeopleHaveOneChat(t *testing.T) {
	admin := connect(t)
	dana, sam, kim, ola := newPerson3603(t, admin, "Dana", "Ruiz"), newPerson3603(t, admin, "Sam", "Ortiz"), newPerson3603(t, admin, "Kim", "Lee"), newPerson3603(t, admin, "Ola", "Berg")
	two := asString(start3603(t, dana, http.StatusCreated, sam.email)["id"])
	say3602(t, dana.c, two, "Did the file come?", nil)
	say3602(t, sam.c, two, "Yes, this morning", nil)
	if said := read3602(t, dana.c, two, ""); len(said) != 2 || said[1]["text"] != "Yes, this morning" {
		t.Errorf("the chat of two reads %v", said)
	}
	if again := start3603(t, sam, http.StatusOK, strings.ToUpper(dana.email)); again["id"] != two {
		t.Errorf("the other one starts %v, want the chat there is, %s", again["id"], two)
	}
	four := asString(start3603(t, dana, http.StatusCreated, sam.email, kim.email, ola.email)["id"])
	if four == two {
		t.Fatal("four people are in the chat of two")
	}
	for i, p := range []person3603{dana, sam, kim, ola} {
		say3602(t, p.c, four, fmt.Sprintf("%d here", i), nil)
	}
	if again := start3603(t, ola, http.StatusOK, kim.email, dana.email, sam.email); again["id"] != four {
		t.Errorf("the fourth starts %v, want %s", again["id"], four)
	}
	said := read3602(t, kim.c, four, "")
	if len(said) != 4 || strings.Contains(text2892(said), "Did the file come") {
		t.Errorf("the chat of four reads %v", said)
	}
	about := chat3602(t, kim.c, http.StatusOK, http.MethodGet, "/"+four+"/about", nil)
	if people := asList(about["people"]); len(people) != 4 {
		t.Errorf("the chat names %v as who can read it", people)
	}
}

// TestIssue3603_NineAreRefused is criterion 5, and the other people a chat is not
// started with.
func TestIssue3603_NineAreRefused(t *testing.T) {
	admin := connect(t)
	dana := newPerson3603(t, admin, "Dana", "Ruiz")
	var others []string
	for i := range 8 {
		others = append(others, newPerson3603(t, admin, fmt.Sprintf("Guest%d", i), "Ng").email)
	}
	eight := start3603(t, dana, http.StatusCreated, others[:7]...)
	if len(asList(eight["people"])) != 7 {
		t.Errorf("eight people: %v", eight)
	}
	if got := start3603(t, dana, http.StatusBadRequest, others...); !strings.Contains(asString(got["detail"]), "8") {
		t.Errorf("the ninth is refused with %v", got)
	}
	start3603(t, dana, http.StatusBadRequest)
	start3603(t, dana, http.StatusBadRequest, dana.email)
	unknown := start3603(t, dana, http.StatusBadRequest, "nobody."+unique1568()+"@example.com")
	_, external, _ := issue2257ExternalAccount(t, admin, "3603", nil)
	if got := start3603(t, dana, http.StatusBadRequest, external); got["detail"] == "" || unknown["detail"] == "" {
		t.Errorf("refused without a reason: %v, %v", got, unknown)
	}
}

// TestIssue3603_OnlyItsPeopleReadIt is criteria 2, 3 and 4. Planted words, in a message
// and in a file, are looked for by everybody else, by each way there is to read: each
// answer about the chat is the one about a made-up id. They stand in no table, in no
// stored file and in no log.
func TestIssue3603_OnlyItsPeopleReadIt(t *testing.T) {
	admin := connect(t)
	dana, sam, other := newPerson3603(t, admin, "Dana", "Ruiz"), newPerson3603(t, admin, "Sam", "Ortiz"), newPerson3603(t, admin, "Kim", "Lee")
	planted := "zq" + unique1568()
	chat := asString(start3603(t, dana, http.StatusCreated, sam.email)["id"])
	up := file3602(t, dana.c, http.StatusCreated, chat, planted+"-plan.txt", "the file says "+planted)
	sent := say3602(t, dana.c, chat, planted+" is the offer, "+mentionOf(sam.email), map[string]any{"files": []any{up["id"]}})
	message, file := asString(sent["id"]), asString(asList(sent["files"])[0]["id"])
	// An assistant of each of them wrote and read it too, so that what is kept of a
	// call is looked through as well.
	dana.c.call("manage_chat", map[string]any{"command": "send", "people": []any{sam.email}, "text": planted + " once more"})
	sam.c.call("manage_chat", map[string]any{"command": "search", "query": planted})

	paths := []string{"", "/about", "/messages", "/messages?around=" + message, "/messages/" + message + "/thread", "/replies?after=0", "/changes?since=0", "/files/" + file, "/wait?after=0&ms=1", "/writing"}
	if _, _, body := sam.c.restGet(chats3602+"/"+chat+"/messages", nil); !strings.Contains(body, planted) {
		t.Fatalf("the other person of the chat does not read it: %.300s", body)
	}
	if status, body := content3602(t, sam.c, chats3602+"/"+chat+"/files/"+file); status != http.StatusOK || body != "the file says "+planted {
		t.Errorf("the other person reads the file as %d %q", status, body)
	}

	_, root := signedIn3603(t, "admin@example.com", "admin-password")
	_, _, outsideOf := issue2257ExternalAccount(t, admin, "3603r", map[string]any{"portal": map[string]any{"feedback": true}})
	type reader func(path string) (int, string)
	byKey := func(c *client) reader {
		return func(path string) (int, string) { status, _, body := c.restGet(path, nil); return status, body }
	}
	readers := map[string]reader{
		"another person": byKey(other.c), "an administrator's key": byKey(admin), "a key an administrator made for one of them": byKey(connectAs(t, keyFor3603(t, admin, sam.email))),
		"a service key": byKey(connectAs(t, keyOutsider2892)),
		"an administrator in the portal": func(path string) (int, string) {
			status, out := browse3603(t, root, http.MethodGet, path, "", nil)
			return status, text2892(out)
		},
		"a person of an external persona": func(path string) (int, string) {
			status, out := outsideOf.do(t, http.MethodGet, path, nil)
			return status, text2892(out)
		},
	}
	madeUp := "cht_" + strings.Repeat("a", len(chat)-4)
	holds := func(text string) bool { return strings.Contains(text, planted) || strings.Contains(text, chat) }
	everywhere := []string{
		chats3602, chats3602 + "/unread", chats3602 + "/search?q=" + planted, "/api/v1/portal/search/results?q=" + planted, "/api/v1/portal/notifications/list?q=" + planted,
		"/api/v1/portal/feedback/activity", "/api/v1/admin/audit/events?search=" + planted, "/api/v1/admin/notifications/list?q=" + planted,
		"/api/v1/admin/notifications/list?q=" + sam.email, "/api/v1/admin/notifications?per_page=100&recipient=" + sam.email,
	}
	notWho3603(t, admin, sam.email, dana.email)
	for who, read := range readers {
		for _, path := range paths {
			status, body := read(chats3602 + "/" + chat + path)
			none, same := read(chats3602 + "/" + madeUp + path)
			if status != none || strings.ReplaceAll(body, chat, madeUp) != same || status/100 == 2 {
				t.Errorf("%s is answered %d %.200s at %s, and %d %.200s for a made-up chat", who, status, body, path, none, same)
			}
		}
		for _, path := range everywhere {
			if _, body := read(path); holds(body) {
				t.Errorf("%s finds it at %s: %.300s", who, path, body)
			}
		}
	}
	// The tools of others, and the general search of its own people, who ask for it
	// with manage_chat.
	for who, c := range map[string]*client{"another person": other.c, "an administrator": admin, "a key an administrator made": connectAs(t, keyFor3603(t, admin, dana.email))} {
		for _, call := range []map[string]any{
			{"command": "list"}, {"command": "read", "chat": chat}, {"command": "read", "chat": chat, "message": message}, {"command": "search", "query": planted},
			{"command": "about", "chat": chat}, {"command": "read_file", "chat": chat, "file": file}, {"command": "send", "chat": chat, "text": "hello"},
		} {
			if _, text, err := c.callRaw("manage_chat", call); err != nil || strings.Contains(text, planted) {
				t.Errorf("the assistant of %s reads it by %v: %.300s %v", who, call, text, err)
			}
		}
	}
	for who, c := range map[string]*client{"its own person": dana.c, "an administrator": admin} {
		if _, text, _ := c.callRaw("search", map[string]any{"intent": planted + " offer", "purpose": "Acceptance #3603: who finds a direct chat."}); strings.Contains(text, chat) {
			t.Errorf("the general search of %s answers the chat: %.300s", who, text)
		}
	}
	// A tool that sends requests, and one that files what they answer, as its own person.
	for _, tool := range []string{"api_invoke_endpoint", "api_export"} {
		args := map[string]any{"connection": "platform-admin", "method": "GET", "path": chats3602 + "/" + chat + "/messages", "purpose": "Acceptance #3603: a tool that sends requests reads no chat."}
		if tool == "api_export" {
			args["name"] = "acc-3603-" + planted[2:]
		}
		for who, c := range map[string]*client{"its own person": dana.c, "an administrator": admin} {
			if _, text, _ := c.callRaw(tool, args); strings.Contains(text, planted) {
				t.Errorf("%s of %s answers it: %.300s", tool, who, text)
			}
		}
	}

	// What is stored. The words are in no table, as they are or in hexadecimal, and the
	// stored file holds none of them.
	db := devDB(t)
	if _, err := db.ExecContext(t.Context(), `DELETE FROM audit_logs WHERE tool_name = 'search' AND parameters ->> 'intent' LIKE '%' || $1 || '%'`, planted); err != nil {
		t.Fatalf("leaving out what the others typed into the general search: %v", err)
	}
	if found := holding3602(t, db, []string{planted}); len(found) != 0 {
		t.Errorf("the words stand in %v", found)
	}
	var object string
	if err := db.QueryRowContext(t.Context(), `SELECT object_key FROM chat_files WHERE message_id = $1`, message).Scan(&object); err != nil || object == "" {
		t.Fatalf("where the file is stored: %q %v", object, err)
	}
	stored := stored3603(t, object)
	if len(stored) == 0 || bytes.Contains(stored, []byte(planted)) || strings.Contains(object, planted) {
		t.Errorf("the stored file %s holds %d bytes: %.100q", object, len(stored), stored)
	}
	if logs := os.Getenv("DEV_AIR_LOG"); logs != "" {
		for _, name := range []string{logs, os.Getenv("DEV_AIR_B_LOG")} {
			if raw, err := os.ReadFile(name); err != nil { // #nosec G304 G703 -- the development stack's own log
				t.Errorf("reading the server's log: %v", err)
			} else if bytes.Contains(raw, []byte(planted+" is the offer")) || bytes.Contains(raw, []byte(planted+"-plan")) {
				t.Errorf("the server's log %s holds what was said", name)
			}
		}
	}
}

// notWho3603 waits until the administrators' lists of what was sent have the notice to
// one person of a chat, and looks in them for who wrote to them.
func notWho3603(t *testing.T, admin *client, to, by string) {
	t.Helper()
	for _, path := range []string{"/api/v1/admin/notifications?per_page=100&recipient=" + to, "/api/v1/admin/notifications/list?q=" + to} {
		var body string
		for end := time.Now().Add(20 * time.Second); !strings.Contains(body, to) && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			_, _, body = admin.restGet(path, nil)
		}
		if !strings.Contains(body, to) {
			t.Errorf("%s does not have the notice to %s: %.300s", path, to, body)
		}
		if strings.Contains(body, by) {
			t.Errorf("%s tells an administrator that %s wrote to %s: %.600s", path, by, to, body)
		}
	}
}

// TestIssue3603_AnAutomationReadsNone is the rest of criterion 2: a script of one of its
// people, run by them and as a draft, reads no chat and writes in none.
func TestIssue3603_AnAutomationReadsNone(t *testing.T) {
	admin := connect(t)
	dana, sam := newPerson3603(t, admin, "Dana", "Ruiz"), newPerson3603(t, admin, "Sam", "Ortiz")
	chat := asString(start3603(t, dana, http.StatusCreated, sam.email)["id"])
	planted := "zq" + unique1568()
	say3602(t, sam.c, chat, planted, nil)
	for _, command := range []string{
		`{"command": "read", "chat": "` + chat + `"}`, `{"command": "list"}`, `{"command": "search", "query": "` + planted + `"}`, `{"command": "send", "chat": "` + chat + `", "text": "from a script"}`,
	} {
		// The name is put together where it runs: a source that says it is refused before.
		source := "def main():\n    tool = \"manage_\" + \"chat\"\n    platform.result(platform.call(tool, " + command + "))\n"
		_, text, err := dana.c.callRaw("manage_script", map[string]any{"command": "run_draft", "name": "acc-3603-" + unique1568(), "source": source, "allow_writes": true})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(text, `"text":"`+planted) || strings.Contains(text, `"succeeded"`) {
			t.Errorf("a script runs manage_chat %s: %s", command, text)
		}
	}
	if said := read3602(t, dana.c, chat, ""); len(said) != 1 {
		t.Errorf("a script wrote in the chat: %v", said)
	}
}

// TestIssue3603_WhoIsRemovedIsOutAtOnce is criterion 6, on a session that was open: the
// other one keeps what was said, by name, and writes no more.
func TestIssue3603_WhoIsRemovedIsOutAtOnce(t *testing.T) {
	admin := connect(t)
	dana, sam := newPerson3603(t, admin, "Dana", "Ruiz"), newPerson3603(t, admin, "Sam", "Ortiz")
	chat := asString(start3603(t, dana, http.StatusCreated, sam.email)["id"])
	say3602(t, sam.c, chat, "See you on Monday", nil)
	heard := open3601(t, sam.c.base, withKey3601(sam.key), url.Values{"watch": {"chat:" + chat}})
	if status, out := admin.rest(http.MethodDelete, "/api/v1/admin/users/"+url.PathEscape(sam.email), http.NoBody); !succeeded(status) {
		t.Fatalf("removing the account: %d %v", status, out)
	}
	for _, path := range []string{chats3602 + "/" + chat, chats3602 + "/" + chat + "/messages"} {
		if status, _, body := sam.c.restGet(path, nil); succeeded(status) {
			t.Errorf("who was removed reads %s: %.200s", path, body)
		}
	}
	mark := len(heard.said())
	got := chat3602(t, dana.c, http.StatusOK, http.MethodGet, "/"+chat, nil)
	can := asMap(got["can"])
	if can["write"] == true || got["why_not"] != "left" || !strings.Contains(text2892(got["people"]), "Sam Ortiz") {
		t.Errorf("the chat with somebody who left reads %v", got)
	}
	if said := read3602(t, dana.c, chat, ""); len(said) != 1 || said[0]["text"] != "See you on Monday" {
		t.Errorf("what was said is not there any more: %v", said)
	}
	if status, out := dana.c.rest(http.MethodPost, chats3602+"/"+chat+"/messages", jsonBody(t, map[string]any{"text": "Hello?", "key": "k1"})); succeeded(status) || out["detail"] == "" {
		t.Errorf("writing to somebody who left answers %d %v", status, out)
	}
	if said := heard.said()[mark:]; strings.Contains(said, chat) {
		t.Errorf("who was removed is told: %s", said)
	}
}

// fill3603 writes each messages to every chat as the server would have encrypted them,
// with the development stack's key: as many calls would only time the calls. One of
// them, and only one, says zanzibar.
func fill3603(t *testing.T, db *sql.DB, author string, chats []string, each int) {
	t.Helper()
	key, err := hex.DecodeString(os.Getenv("ENCRYPTION_KEY"))
	if err != nil || len(key) == 0 {
		t.Fatalf("this criterion encrypts as the development stack does, and needs its ENCRYPTION_KEY: %v", err)
	}
	enc, err := fieldcrypt.NewFieldEncryptor(key)
	if err != nil {
		t.Fatal(err)
	}
	seal := fieldcrypt.NewRestFieldEncryptor(enc)
	for c, chat := range chats {
		ids, bodies := make([]string, each), make([]string, each)
		for i := range each {
			text := fmt.Sprintf("What was said about the offer %d of the shelves. %s", i, strings.Repeat("They come on Monday. ", i%10))
			if c == 3 && i == 1777 {
				text += " zanzibar"
			}
			ids[i] = fmt.Sprintf("acc3603-%s-%d", chat, i)
			if bodies[i], err = seal.SealBound("chat\x00text\x00"+chat+"\x00"+ids[i], text); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.ExecContext(t.Context(), `INSERT INTO chat_messages (id, chat_id, seq, change, author, body, client_key)
			SELECT id, $1, n, n, $2, body, id FROM unnest($3::text[], $4::text[]) WITH ORDINALITY AS u(id, body, n)`, chat, author, pq.Array(ids), pq.Array(bodies)); err != nil {
			t.Fatalf("writing the messages: %v", err)
		}
		if _, err := db.ExecContext(t.Context(), `UPDATE chats SET last_seq = $2, last_change = $2 WHERE id = $1`, chat, each); err != nil {
			t.Fatal(err)
		}
	}
}

// TestIssue3603_FiftyThousandMessagesAreSearchedInUnderTwoSeconds is criterion 7.
func TestIssue3603_FiftyThousandMessagesAreSearchedInUnderTwoSeconds(t *testing.T) {
	admin := connect(t)
	dana := newPerson3603(t, admin, "Dana", "Ruiz")
	db := devDB(t)
	var chats []string
	for i := range 10 {
		chats = append(chats, asString(start3603(t, dana, http.StatusCreated, newPerson3603(t, admin, fmt.Sprintf("Guest%d", i), "Ng").email)["id"]))
	}
	fill3603(t, db, dana.email, chats, 5_000)
	var got map[string]any
	readWithin(t, "a search of 50,000 messages", 2*time.Second, func() {
		got = chat3602(t, dana.c, http.StatusOK, http.MethodGet, "/search?q="+url.QueryEscape("zanzibar offer"), nil)
	})
	if found := asList(got["messages"]); len(found) != 1 {
		t.Errorf("the search finds %v", found)
	}
}

// TestIssue3603_WhatWasDeletedIsErased is criterion 8: the message, and the stored file.
func TestIssue3603_WhatWasDeletedIsErased(t *testing.T) {
	admin := connect(t)
	dana, sam := newPerson3603(t, admin, "Dana", "Ruiz"), newPerson3603(t, admin, "Sam", "Ortiz")
	chat := asString(start3603(t, dana, http.StatusCreated, sam.email)["id"])
	up := file3602(t, dana.c, http.StatusCreated, chat, "plan.txt", "the floor plan")
	message := asString(say3602(t, dana.c, chat, "The offer", map[string]any{"files": []any{up["id"]}})["id"])
	db := devDB(t)
	var object string
	if err := db.QueryRowContext(t.Context(), `SELECT object_key FROM chat_files WHERE message_id = $1`, message).Scan(&object); err != nil {
		t.Fatal(err)
	}
	if len(stored3603(t, object)) == 0 {
		t.Fatal("the file is not stored")
	}
	chat3602(t, sam.c, http.StatusForbidden, http.MethodDelete, "/"+chat+"/messages/"+message, nil)
	chat3602(t, dana.c, http.StatusNoContent, http.MethodDelete, "/"+chat+"/messages/"+message, nil)
	if said := read3602(t, sam.c, chat, ""); strings.Contains(text2892(said), "The offer") || strings.Contains(text2892(said), "plan.txt") {
		t.Errorf("the other one still reads %v", said)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE chat_messages SET deleted_at = deleted_at - INTERVAL '400 days' WHERE id = $1`, message); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message and its stored file are gone", func() (bool, string) {
		var body string
		var files int
		if err := db.QueryRowContext(t.Context(), `SELECT body, (SELECT COUNT(*) FROM chat_files WHERE message_id = m.id) FROM chat_messages m WHERE id = $1`, message).Scan(&body, &files); err != nil {
			return false, err.Error()
		}
		left := len(stored3603(t, object))
		return body == "" && files == 0 && left == 0, fmt.Sprintf("%d characters, %d files, %d stored bytes", len(body), files, left)
	})
}

// TestIssue3603_InTheBrowser: somebody signed in to the portal starts a chat and writes
// in it, and with the key they made there is the same person in it.
func TestIssue3603_InTheBrowser(t *testing.T) {
	analyst, browser := signedIn3603(t, issue1759AnalystEmail, issue1759AnalystPass)
	admin := connect(t)
	sam := newPerson3603(t, admin, "Sam", "Ortiz")
	_, me := browse3603(t, browser, http.MethodGet, issue1759MePath, "", nil)
	status, chat := browse3603(t, browser, http.MethodPost, chats3602, asString(me["csrf_token"]), map[string]any{"people": []any{sam.email}})
	if !succeeded(status) {
		t.Fatalf("starting a chat in the portal: %d %v", status, chat)
	}
	if status, out := browse3603(t, browser, http.MethodPost, chats3602+"/"+asString(chat["id"])+"/messages", "", map[string]any{"text": "no token", "key": "k0"}); status != http.StatusForbidden {
		t.Errorf("a page without the token writes: %d %v", status, out)
	}
	status, out := browse3603(t, browser, http.MethodPost, chats3602+"/"+asString(chat["id"])+"/messages", asString(me["csrf_token"]), map[string]any{"text": "From the portal", "key": "k1"})
	if status != http.StatusCreated {
		t.Fatalf("writing in the portal: %d %v", status, out)
	}
	if said := read3602(t, analyst.c, asString(chat["id"]), ""); len(said) != 1 || said[0]["mine"] != true {
		t.Errorf("with their own key they read %v", said)
	}
	if said := read3602(t, sam.c, asString(chat["id"]), ""); len(said) != 1 || said[0]["text"] != "From the portal" {
		t.Errorf("the other one reads %v", said)
	}
}
