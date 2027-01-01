//go:build integration

package acceptance

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// Acceptance for #3602: everybody who opens a project talks in its chat. A message is
// there for the others within a second, once however often it was sent, and for nobody
// who does not open the project. A project's chat is a page of the project, and every
// chat of a person is on the page Chat; what those pages show and do at each width,
// and from the keyboard, the portal's own suite holds (ui/e2e/chat).
//
// Wire forms: a message is a JSON object with the strings text, key and reply_to and
// the array of strings files; files is sent as an array, as an empty one and left out,
// and text with files and as an empty string beside them. A reaction is a JSON object
// with the string reaction and the boolean on. A file is a multipart form with one
// part, file. Reading takes before, around and limit in the query. The live stream is
// watched with chat:<id>.

const (
	chats3602 = "/api/v1/portal/chats"

	// A third person, who is on no team until a criterion puts them on one.
	keyThird3602   = "acme-analyst-key"
	emailThird3602 = "rachel.thompson@example.com"
)

// chat3602 asks a route of the chats as c, which has to answer want.
func chat3602(t *testing.T, c *client, want int, method, path string, body map[string]any) map[string]any {
	t.Helper()
	return ask3711(t, c, want, method, "/chats"+path, body)
}

// say3602 writes in a chat and gives the message.
func say3602(t *testing.T, c *client, chat, text string, more map[string]any) map[string]any {
	t.Helper()
	send := map[string]any{"text": text, "key": "k" + unique1568()}
	for k, v := range more {
		send[k] = v
	}
	path := chats3602 + "/" + chat + "/messages"
	status, got := c.rest(http.MethodPost, path, jsonBody(t, send))
	for range 60 { // somebody who sends a lot at once is asked to wait
		if status != http.StatusTooManyRequests {
			break
		}
		time.Sleep(time.Second)
		status, got = c.rest(http.MethodPost, path, jsonBody(t, send))
	}
	if status != http.StatusCreated {
		t.Fatalf("writing %q answered %d: %v", text, status, got)
	}
	return got
}

// read3602 is the latest messages of a chat.
func read3602(t *testing.T, c *client, chat, query string) []map[string]any {
	t.Helper()
	return asList(chat3602(t, c, http.StatusOK, http.MethodGet, "/"+chat+"/messages"+query, nil)["messages"])
}

// file3602 uploads a file to a chat and gives it.
func file3602(t *testing.T, c *client, want int, chat, name, content string) map[string]any {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, content)
	_ = form.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.base+chats3602+"/"+chat+"/files", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		t.Fatalf("uploading %s answered %d, want %d: %s", name, res.StatusCode, want, raw)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

// content3602 is what the address of a file of a chat answers c.
func content3602(t *testing.T, c *client, href string) (status int, body string) {
	t.Helper()
	status, _, body = c.restGet(href, nil)
	return status, body
}

// holding3602 names the tables of the platform's database in which a row holds one of
// the words, those of except aside. Bytes are written in hexadecimal by the database,
// so they are looked through for the words written so.
func holding3602(t *testing.T, db *sql.DB, words []string, except ...string) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT c.oid::regclass::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND NOT c.relispartition AND c.oid::regclass::text <> ALL(string_to_array($1, ','))`, strings.Join(except, ","))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // best-effort close after read
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil || len(tables) < 50 {
		t.Fatalf("listing the tables: %d, %v", len(tables), err)
	}
	var patterns []string
	for _, w := range words {
		patterns = append(patterns, "%"+w+"%", "%"+fmt.Sprintf("%x", w)+"%")
	}
	raw, _ := json.Marshal(patterns)
	var found []string
	for _, table := range tables {
		var there bool
		q := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s x WHERE x::text ILIKE ANY(ARRAY(SELECT jsonb_array_elements_text($1::jsonb))))`, table) // #nosec G201 -- a table's own name
		if err := db.QueryRowContext(t.Context(), q, string(raw)).Scan(&there); err != nil {
			t.Fatalf("looking through %s: %v", table, err)
		}
		if there {
			found = append(found, table)
		}
	}
	return found
}

// TestIssue3602_AMessageIsThereWithinASecond is criterion 1: two people on two
// replicas, each message shown to the other within a second: the stream says that the
// chat changed, and the page reads it.
func TestIssue3602_AMessageIsThereWithinASecond(t *testing.T) {
	w := newWork3711(t, "Talk")
	found := replicas(t)
	lead, peer := connectAt(t, found[0].base, keyOwner2892), connectAt(t, found[1].base, keyPeer2892)
	watch := url.Values{"watch": {"chat:" + w.id}}
	type side struct {
		from, to *client
		heard    *stream3601
	}
	sides := []side{
		{lead, peer, open3601(t, peer.base, withKey3601(keyPeer2892), watch)},
		{peer, lead, open3601(t, lead.base, withKey3601(keyOwner2892), watch)},
	}
	sent := 0
	for i, s := range sides {
		readWithin(t, fmt.Sprintf("a message from page %d to the other", i+1), time.Second, func() {
			sent++
			text := fmt.Sprintf("Message %d", sent)
			for s.heard.next(event3601{Kind: "chat", ID: w.id}, 50*time.Millisecond) { //nolint:revive // each side is told of its own reading too
			}
			say3602(t, s.from, w.id, text, nil)
			if !s.heard.next(event3601{Kind: "chat", ID: w.id}, 5*time.Second) {
				t.Fatalf("the other page is not told of %q: %s", text, s.heard.said())
			}
			said := read3602(t, s.to, w.id, "?limit=1")
			if len(said) != 1 || said[0]["text"] != text || said[0]["mine"] == true {
				t.Fatalf("the other page shows %v", said)
			}
		})
	}
}

// TestIssue3602_TalkInAProject is criterion 2: a message is sent, answered in a
// thread, changed, reacted to and deleted, and a file stands in it.
func TestIssue3602_TalkInAProject(t *testing.T) {
	w := newWork3711(t, "Opening")
	first := say3602(t, w.lead, w.id, "The **shelves** come on Monday", map[string]any{"files": []any{}})
	id := asString(first["id"])
	reply := say3602(t, w.peer, w.id, "I will be there", map[string]any{"reply_to": id})
	thread := chat3602(t, w.lead, http.StatusOK, http.MethodGet, "/"+w.id+"/messages/"+id+"/thread", nil)
	if replies := asList(thread["replies"]); len(replies) != 1 || replies[0]["text"] != "I will be there" {
		t.Errorf("the thread holds %v", replies)
	}
	// The page of the chat leads to it: for who wrote the message it is new, and for who wrote it not.
	for c, want := range map[*client]int{w.lead: 1, w.peer: 0} {
		waiting := asList(chat3602(t, c, http.StatusOK, http.MethodGet, "/"+w.id+"/replies?after=0", nil)["replies"])
		if len(waiting) != want || want == 1 && (waiting[0]["thread"] != id || waiting[0]["message"] != reply["id"]) {
			t.Errorf("the replies that wait are %v, want %d", waiting, want)
		}
	}
	chat3602(t, w.peer, http.StatusForbidden, http.MethodPatch, "/"+w.id+"/messages/"+id, map[string]any{"text": "On Friday"})
	changed := chat3602(t, w.lead, http.StatusOK, http.MethodPatch, "/"+w.id+"/messages/"+id, map[string]any{"text": "The shelves come on Tuesday"})
	if changed["text"] != "The shelves come on Tuesday" || changed["edited_at"] == nil {
		t.Errorf("the changed message reads %v", changed)
	}
	react := "/" + w.id + "/messages/" + id + "/reaction"
	got := chat3602(t, w.peer, http.StatusOK, http.MethodPut, react, map[string]any{"reaction": "thumbs_up", "on": true})
	if len(asList(got["reactions"])) != 1 {
		t.Errorf("the reaction is not there: %v", got)
	}
	got = chat3602(t, w.peer, http.StatusOK, http.MethodPut, react, map[string]any{"reaction": "thumbs_up", "on": false})
	if len(asList(got["reactions"])) != 0 {
		t.Errorf("the reaction is still there: %v", got)
	}

	up := file3602(t, w.peer, http.StatusCreated, w.id, "plan.txt", "the floor plan")
	withFile := say3602(t, w.peer, w.id, "", map[string]any{"files": []any{up["id"]}})
	files := asList(withFile["files"])
	if len(files) != 1 || files[0]["name"] != "plan.txt" {
		t.Fatalf("the message holds the files %v", files)
	}
	if status, body := content3602(t, w.lead, asString(files[0]["href"])); status != http.StatusOK || body != "the floor plan" {
		t.Errorf("the file answers %d %q", status, body)
	}
	if status, _ := content3602(t, w.outside, asString(files[0]["href"])); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("somebody who is not on the project reads the file: %d", status)
	}

	chat3602(t, w.peer, http.StatusNoContent, http.MethodDelete, "/"+w.id+"/messages/"+asString(reply["id"]), nil)
	said := read3602(t, w.lead, w.id, "")
	if len(said) != 2 || strings.Contains(text2892(said), "I will be there") {
		t.Errorf("after the reply was deleted the chat reads %v", said)
	}
	if got := chat3602(t, w.lead, http.StatusBadRequest, http.MethodPost, "/"+w.id+"/messages", map[string]any{"text": " ", "key": "k"}); got["detail"] == "" {
		t.Errorf("an empty message is refused without a reason: %v", got)
	}
}

// TestIssue3602_SentAgainItIsThereOnce is criterion 3: a page that did not hear
// whether its message arrived sends it again with the same key, here on both replicas
// at once, and some of them give up before they are answered.
func TestIssue3602_SentAgainItIsThereOnce(t *testing.T) {
	w := newWork3711(t, "Dropped")
	found := replicas(t)
	body, _ := json.Marshal(map[string]any{"text": "Only once", "key": "k" + unique1568()})
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if i%3 == 0 { // this connection is cut off
				time.AfterFunc(time.Duration(i)*time.Millisecond, cancel)
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, found[i%2].base+chats3602+"/"+w.id+"/messages", bytes.NewReader(body))
			if err != nil {
				t.Error(err)
				return
			}
			req.Header.Set("X-API-Key", keyPeer2892)
			req.Header.Set("Content-Type", "application/json")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return // cut off
			}
			_ = res.Body.Close()
			if !succeeded(res.StatusCode) {
				t.Errorf("sending it again answered %d", res.StatusCode)
			}
		})
	}
	wg.Wait()
	if said := read3602(t, w.lead, w.id, ""); len(said) != 1 {
		t.Errorf("the message is there %d times: %v", len(said), said)
	}
}

// TestIssue3602_NobodyElseIsReached is criterion 4: planted words, in a message that
// names everybody, are found by a member by each way to read, and by nobody who was
// never on the team, was taken off it or is of an external persona on it.
func TestIssue3602_NobodyElseIsReached(t *testing.T) {
	w := newWork3259(t, "Payroll")
	_, outsideEmail, external := issue2257ExternalAccount(t, w.admin, "3602", map[string]any{"portal": map[string]any{"feedback": true}})
	if _, err := devDB(t).ExecContext(t.Context(), `INSERT INTO project_members (project_id, email, role, added_by) VALUES ($1, $2, 'member', $3)`, w.id, outsideEmail, devOwnerEmail); err != nil {
		t.Fatalf("naming a person of an external persona on the team: %v", err)
	}
	planted := "zq" + unique1568()
	sent := say3602(t, w.lead, w.id, planted+" "+mentionOf(emailPeer2892)+" "+mentionOf(outsideEmail), nil)
	message := asString(sent["id"])

	routes := []string{
		chats3602, chats3602 + "/" + w.id, chats3602 + "/" + w.id + "/about", chats3602 + "/" + w.id + "/messages", chats3602 + "/" + w.id + "/messages?around=" + message,
		chats3602 + "/" + w.id + "/messages/" + message + "/thread", chats3602 + "/" + w.id + "/new?after=0", chats3602 + "/" + w.id + "/changes?after=0",
		chats3602 + "/search?q=" + planted, "/api/v1/portal/notifications/list?q=" + planted, "/api/v1/portal/search/results?q=" + planted, "/api/v1/portal/feedback/activity",
	}
	tools := func(c *client) map[string]string {
		out := map[string]string{}
		for name, call := range map[string]map[string]any{
			"read": {"command": "read", "chat": w.id}, "read by project": {"command": "read", "project": w.id}, "message": {"command": "read", "chat": w.id, "message": message},
			"list": {"command": "list"}, "search": {"command": "search", "query": planted}, "about": {"command": "about", "chat": w.id},
		} {
			_, text, err := c.callRaw("manage_chat", call)
			if err != nil {
				t.Fatalf("manage_chat %s: %v", name, err)
			}
			out[name] = text
		}
		_, out["the general search"], _ = c.callRaw("search", map[string]any{"intent": planted, "purpose": "Acceptance #3602: who finds what a chat says."})
		return out
	}
	holds := func(text string) bool { return strings.Contains(text, planted) || strings.Contains(text, message) }

	// First as somebody on the team, so that an empty answer below means something.
	w.member(t, emailPeer2892, "member")
	say3602(t, w.lead, w.id, planted+" for "+mentionOf(emailPeer2892), nil)
	for _, path := range []string{chats3602, chats3602 + "/" + w.id + "/messages", chats3602 + "/search?q=" + planted} {
		if _, _, body := w.peer.restGet(path, nil); !holds(body) {
			t.Errorf("a member does not find it at %s: %.300s", path, body)
		}
	}
	for name, text := range tools(w.peer) {
		if name != "about" && !holds(text) {
			t.Errorf("a member's assistant does not find it by %s: %.300s", name, text)
		}
	}
	db := devDB(t)
	// An email is for who did not read it within a quarter of an hour, which passes now.
	overdue := func() {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), `UPDATE notifications SET scheduled_for = NOW() WHERE category = 'chat' AND payload->>'item_id' = $1 AND scheduled_for > NOW()`, w.id); err != nil {
			t.Fatal(err)
		}
	}
	mailed := func(to string) (n int, held bool) {
		t.Helper()
		for _, m := range asList(getJSON(t, mailpitBase()+"/api/v1/search?query="+url.QueryEscape("to:"+to+" "+w.id), "")["messages"]) {
			n++
			held = held || holds(text2892(getJSON(t, mailpitBase()+"/api/v1/message/"+asString(m["ID"]), "")["Subject"]))
		}
		return n, held
	}
	overdue()
	waitFor(t, "the email that says the member was named", func() (bool, string) {
		n, _ := mailed(emailPeer2892)
		return n == 1, fmt.Sprintf("%d emails are about the chat", n)
	})
	heard := open3601(t, w.peer.base, withKey3601(keyPeer2892), url.Values{"watch": {"chat:" + w.id}, "app": {"1"}})
	w.do(t, "remove_member", map[string]any{"email": emailPeer2892})
	after := len(heard.said())
	say3602(t, w.lead, w.id, planted+" again, "+mentionOf(emailPeer2892)+" "+mentionOf(outsideEmail), nil)

	for who, c := range map[string]*client{"never on the team": connectAs(t, keyThird3602), "taken off it": w.peer} {
		for _, path := range routes {
			if _, _, body := c.restGet(path, nil); holds(body) {
				t.Errorf("somebody %s finds it at %s: %.300s", who, path, body)
			}
		}
		for name, text := range tools(c) {
			if holds(text) {
				t.Errorf("the assistant of somebody %s finds it by %s: %.300s", who, name, text)
			}
		}
		chat3602(t, c, http.StatusNotFound, http.MethodPost, "/"+w.id+"/messages", map[string]any{"text": "me too", "key": "k" + unique1568()})
	}
	for _, path := range routes {
		if _, out := external.do(t, http.MethodGet, path, nil); holds(text2892(out)) {
			t.Errorf("somebody of an external persona finds it at %s: %v", path, out)
		}
	}
	overdue()
	// What the page of the one who was taken off hears: a chat they still have, and
	// nothing of this one.
	own := newWork3711(t, "Still theirs")
	say3602(t, own.lead, own.id, "Hello", nil)
	heard.await(t, "a project they are still on", event3601{Kind: "chat", ID: own.id})
	if said := heard.said()[after:]; strings.Contains(said, w.id) {
		t.Errorf("after they were taken off the project the stream said:\n%s", said)
	}
	if said := heard.said(); strings.Contains(said, planted) || strings.Contains(said, "@") {
		t.Errorf("the stream holds words or an address:\n%s", said)
	}
	n := 0
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM notifications WHERE category = 'chat' AND payload->>'item_id' = $1 AND recipient = $2`, w.id, outsideEmail).Scan(&n); err != nil || n != 0 {
		t.Errorf("somebody of an external persona is told %d times, %v", n, err)
	}
	time.Sleep(10 * time.Second) // as long as the first one took to be sent, several times over
	if n, held := mailed(emailPeer2892); n != 1 || held {
		t.Errorf("the one who was taken off has %d emails about the chat, want the one from before; its subject holds the words: %v", n, held)
	}
	if n, _ := mailed(outsideEmail); n != 0 {
		t.Errorf("somebody of an external persona was sent %d emails", n)
	}
}

// TestIssue3602_AHundredMessagesTellNobodyWhoWasNotNamed is criterion 5.
func TestIssue3602_AHundredMessagesTellNobodyWhoWasNotNamed(t *testing.T) {
	w := newWork3711(t, "Busy")
	w.member(t, emailThird3602, "member")
	third := connectAs(t, keyThird3602)
	for i := range 100 {
		say3602(t, w.lead, w.id, fmt.Sprintf("Delivery %d is in", i), nil)
	}
	say3602(t, w.lead, w.id, "Look at this, "+mentionOf(emailPeer2892), nil)
	db := devDB(t)
	count := func(email string) (n int) {
		if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM notifications WHERE recipient = $1 AND (payload->>'item_id' = $2 OR payload::text LIKE '%' || $2 || '%')`, email, w.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	waitFor(t, "the notice of the one who was named", func() (bool, string) { n := count(emailPeer2892); return n > 0, fmt.Sprint(n) })
	if n := count(emailPeer2892); n != 1 {
		t.Errorf("the one who was named has %d notices", n)
	}
	if n := count(emailThird3602); n != 0 {
		t.Errorf("somebody who was not named has %d notices", n)
	}
	for email, c := range map[string]*client{emailPeer2892: w.peer, emailThird3602: third} {
		for _, row := range asList(c.got(chats3602)["chats"]) {
			if row["id"] == w.id && row["unread"] != float64(101) {
				t.Errorf("the list shows %s %v new messages", email, row["unread"])
			}
		}
	}
}

// fill3602 writes n messages to a chat in the database, since as many calls would only
// time the calls.
func fill3602(t *testing.T, db *sql.DB, chat, author string, n int) (prefix string) {
	t.Helper()
	prefix = "acc3602-" + unique1568() + "-"
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO chats (id, project_id, created_by) VALUES ($1, $1, $2) ON CONFLICT (id) DO NOTHING`, []any{chat, author}},
		{`INSERT INTO chat_messages (id, chat_id, seq, change, author, body, client_key, created_at)
		  SELECT $1 || n, $2, n, n, $3, 'What was said about delivery ' || n || ' of the shelves', $1 || n, NOW() - ($4 - n) * INTERVAL '1 minute' FROM generate_series(1, $4::int) n`, []any{prefix, chat, author, n}},
		{`UPDATE chats SET last_seq = $2, last_change = $2 WHERE id = $1`, []any{chat, n}},
	} {
		if _, err := db.ExecContext(t.Context(), q.sql, q.args...); err != nil {
			t.Fatalf("writing the messages: %v", err)
		}
	}
	return prefix
}

// TestIssue3602_AHundredThousandMessagesOpenInUnderASecond is criterion 6: the end of
// the chat, a part from long ago, one message by its link and a search of it.
func TestIssue3602_AHundredThousandMessagesOpenInUnderASecond(t *testing.T) {
	w := newWork3711(t, "Years")
	prefix := fill3602(t, devDB(t), w.id, devOwnerEmail, 100_000)
	for query, want := range map[string]string{"": prefix + "100000", "?before=50001": prefix + "50000", "?around=" + prefix + "20": prefix + "20"} {
		var said []map[string]any
		readWithin(t, "messages"+query, time.Second, func() { said = read3602(t, w.peer, w.id, query) })
		if !strings.Contains(text2892(said), `"`+want+`"`) {
			t.Errorf("messages%s does not show %s: %.300s", query, want, text2892(said))
		}
	}
	for _, path := range []string{"/" + w.id, "/" + w.id + "/about", "/search?q=" + url.QueryEscape("delivery 77777")} {
		readWithin(t, path, time.Second, func() { chat3602(t, w.peer, http.StatusOK, http.MethodGet, path, nil) })
	}
}

// TestIssue3602_FourHundredChatsAreListedInUnderASecond is criterion 7.
func TestIssue3602_FourHundredChatsAreListedInUnderASecond(t *testing.T) {
	db, prefix := devDB(t), "prj_acc3602"+unique1568()
	t.Cleanup(func() {
		if _, err := db.ExecContext(context.Background(), `DELETE FROM projects WHERE id LIKE $1 || '%'`, prefix); err != nil {
			t.Errorf("deleting the projects: %v", err)
		}
	})
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by, work_key) SELECT $1 || n, 'Shop ' || n, $2, 'Q' || n || right(md5($1), 4) FROM generate_series(1, 400) n`,
		`INSERT INTO project_members (project_id, email, role, added_by) SELECT $1 || n, $2, 'member', $2 FROM generate_series(1, 400) n`,
		`INSERT INTO chats (id, project_id, created_by, last_seq, last_change) SELECT $1 || n, $1 || n, $2, 50, 50 FROM generate_series(1, 400) n`,
		`INSERT INTO chat_messages (id, chat_id, seq, change, author, body, client_key)
		 SELECT $1 || n || '-' || m, $1 || n, m, m, $2, 'What was said about the delivery', $1 || n || '-' || m FROM generate_series(1, 400) n, generate_series(1, 50) m`,
	} {
		if _, err := db.ExecContext(t.Context(), q, prefix, emailPeer2892); err != nil {
			t.Fatalf("writing the chats: %v", err)
		}
	}
	peer := connectAs(t, keyPeer2892)
	var listed string
	readWithin(t, "the list", time.Second, func() { listed = text2892(peer.got(chats3602)) })
	if n := strings.Count(listed, `"id":"`+prefix); n < 400 {
		t.Errorf("the list shows %d of the 400 chats", n)
	}
	readWithin(t, "how many are new", time.Second, func() { peer.got(chats3602 + "/unread") })
}

// TestIssue3602_WhatWasDeletedIsErased is criterion 9: once the Trash period is over,
// no table holds what a deleted message said, nor a notice of it, and its file is gone.
func TestIssue3602_WhatWasDeletedIsErased(t *testing.T) {
	w := newWork3711(t, "Forget")
	planted := "zq" + unique1568()
	up := file3602(t, w.lead, http.StatusCreated, w.id, "note.txt", "what the file "+planted+" says")
	sent := say3602(t, w.lead, w.id, planted+", "+mentionOf(emailPeer2892), map[string]any{"files": []any{up["id"]}})
	id, href := asString(sent["id"]), asString(asList(sent["files"])[0]["href"])
	db := devDB(t)
	if found := holding3602(t, db, []string{planted}); len(found) == 0 {
		t.Fatal("the words are in no table before they are deleted, so the search below proves nothing")
	}
	chat3602(t, w.lead, http.StatusNoContent, http.MethodDelete, "/"+w.id+"/messages/"+id, nil)
	if _, err := db.ExecContext(t.Context(), `UPDATE chat_messages SET deleted_at = deleted_at - INTERVAL '400 days' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message and its file are erased", func() (bool, string) {
		var erased sql.NullTime
		if err := db.QueryRowContext(t.Context(), `SELECT erased_at FROM chat_messages WHERE id = $1`, id).Scan(&erased); err != nil {
			return false, err.Error()
		}
		status, _ := content3602(t, w.lead, href)
		return erased.Valid && status == http.StatusNotFound, fmt.Sprintf("erased: %v, the file answers %d", erased.Valid, status)
	})
	if found := holding3602(t, db, []string{planted}); len(found) != 0 {
		t.Errorf("what was deleted is still in %v", found)
	}
}
