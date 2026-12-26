//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// #3044: notify, and platform.notify and platform.publish in an automation,
// reach people by address or name. Each person gets it in their Inbox and by
// email as they chose for messages, from the person who sent it, and only
// people who can open a published asset are told of it. An administrator
// turns it on for a persona.
//
// The people are signed in through Keycloak (newPerson2290), so each is in
// the user directory, holds a portal session and, through its id token, an
// MCP session of their own.
//
// Wire forms: people is sent as a string holding an address, a string holding
// a name, a list of strings mixing both, and a string holding a JSON list;
// and, refused, as an empty list, a number, a list holding a number, and a
// string that is a broken JSON list. attachments is sent as a list holding
// one asset id and left out. access is sent as the strings "share" and
// "existing" and left out, and refused as "signed_in". The persona's
// message_people is sent as the JSON booleans true and false and left out.
// The preferences body's categories is a JSON object mapping message to the
// strings "off" and "daily".

// team3044 is a persona whose people may message others, and how to add more
// of them.
type team3044 struct {
	t       *testing.T
	admin   *client
	persona persona2290
}

func newTeam3044(t *testing.T, extra map[string]any) *team3044 {
	t.Helper()
	admin := connect(t)
	body := map[string]any{"message_people": true}
	for k, v := range extra {
		body[k] = v
	}
	return &team3044{t: t, admin: admin, persona: newPersona2290(t, admin, "msg", body)}
}

func (m *team3044) person(label string) person2906 {
	m.t.Helper()
	return newPerson2906(m.t, m.admin, m.persona, label)
}

// message3044 is a title nothing else in the deployment has used.
func message3044(label string) string { return "acc-3044 " + label + " " + unique1579() }

// refused3044 calls notify and returns the refusal's text.
func refused3044(t *testing.T, c *client, args map[string]any) string {
	t.Helper()
	res, text, err := c.callRaw("notify", args)
	if err != nil {
		t.Fatalf("notify %v: %v", args, err)
	}
	if !res.IsError {
		t.Fatalf("notify %v was not refused: %s", args, text)
	}
	return text
}

// rowsAbout3044 counts the stored notifications about title, whoever they are
// to.
func rowsAbout3044(t *testing.T, title string) int {
	t.Helper()
	var n int
	if err := devDB(t).QueryRowContext(t.Context(),
		`SELECT COUNT(*) FROM notifications WHERE payload->>'item_title' = $1`, title).Scan(&n); err != nil {
		t.Fatalf("counting notifications: %v", err)
	}
	return n
}

// shares3044 is the asset's shares that still open it, as its owner lists
// them: recipient to permission.
func shares3044(t *testing.T, owner person2906, assetID string) map[string]string {
	t.Helper()
	rows, err := devDB(t).QueryContext(t.Context(),
		`SELECT COALESCE(shared_with_email, ''), permission FROM portal_shares WHERE asset_id = $1 AND NOT revoked`, assetID)
	if err != nil {
		t.Fatalf("reading the shares of %s's asset: %v", owner.email, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var who, permission string
		if err := rows.Scan(&who, &permission); err != nil {
			t.Fatal(err)
		}
		out[who] = permission
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// opens3044 reports whether the person opens the asset's page.
func opens3044(t *testing.T, p person2906, assetID string) bool {
	t.Helper()
	status, _ := p.do(t, http.MethodGet, "/api/v1/portal/assets/"+assetID, nil)
	return status == http.StatusOK
}

// byPerson3044 indexes a list of objects by their person.
func byPerson3044(v any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range asList(v) {
		out[fmt.Sprint(r["person"])] = r
	}
	return out
}

// save3044 saves an automation as the person and returns its id and name.
func save3044(t *testing.T, p person2906, label, source string) (id, name string) {
	t.Helper()
	name = "acc-3044-" + label + "-" + unique1579()
	p.mcp.saveScript(map[string]any{
		"command": "create", "name": name, "display_name": "Acceptance 3044 " + label, "source": source,
	}, nil)
	t.Cleanup(func() { _, _, _ = p.mcp.callRaw("manage_script", map[string]any{"command": "delete", "name": name}) })
	id, _ = p.mcp.call("manage_script", map[string]any{"command": "get", "name": name})["id"].(string)
	return id, name
}

// run3044 runs the automation and returns the run's id.
func run3044(t *testing.T, p person2906, name string) string {
	t.Helper()
	run := p.mcp.call("run_script", map[string]any{"name": name})
	id, _ := run["run_id"].(string)
	if run["status"] != "succeeded" || id == "" {
		t.Fatalf("the run of %s: %v", name, run)
	}
	return id
}

// TestIssue3044_AnAutomationPublishesItsReportToPeople: each run reaches every
// person it names, its owner among them, in their Inbox and by email as each
// chose, gives access to those who had none, and the run's page lists it all.
func TestIssue3044_AnAutomationPublishesItsReportToPeople(t *testing.T) {
	m := newTeam3044(t, nil)
	owner, now, off, daily := m.person("owner"), m.person("now"), m.person("off"), m.person("daily")
	setPrefs2906(t, off.externalSession, map[string]string{"message": "off"})
	setPrefs2906(t, daily.externalSession, map[string]string{"message": "daily"})
	assetID, title := asset2906(t, owner, "report")
	everyone := []person2906{owner, now, off, daily}

	scriptID, name := save3044(t, owner, "report", fmt.Sprintf(`
def main():
    """Publishes the report to the people who read it."""
    platform.publish(people = [%q, %q, %q, %q], name = %q, message = "This week's numbers.")
`, owner.email, now.email, off.email, daily.email, assetID))

	drafted := map[string]int{}
	for _, p := range everyone {
		drafted[p.email] = len(inbox2906(t, sessionInbox(t, p.externalSession), p.email, title))
	}
	first, second := run3044(t, owner, name), run3044(t, owner, name)
	if first == second {
		t.Fatal("two runs share an id")
	}
	for _, p := range everyone {
		rows := awaitInbox(t, sessionInbox(t, p.externalSession), p.email, title, drafted[p.email]+2)
		row := rows[0]
		if row["category"] != "message" || row["automation"] != name || row["actor"] != owner.email || row["item_id"] != assetID {
			t.Errorf("%s's Inbox row = %v", p.email, row)
		}
		if s := fmt.Sprint(row["subject"]); !strings.Contains(s, "sent you “"+title) || !strings.Contains(s, "owner") {
			t.Errorf("the subject %q does not name who sent it", s)
		}
		for _, other := range everyone {
			if other.email != p.email && other.email != owner.email && strings.Contains(asJSON(row), other.email) {
				t.Errorf("%s is shown that %s was sent it too: %v", p.email, other.email, row)
			}
		}
		if !opens3044(t, p, assetID) {
			t.Errorf("%s was told of an asset they cannot open", p.email)
		}
	}
	shares := shares3044(t, owner, assetID)
	if len(shares) != 3 || shares[now.email] != "viewer" || shares[owner.email] != "" {
		t.Errorf("shares = %v, want view access for the three who had none", shares)
	}

	waitFor(t, "the emails", func() (bool, string) {
		mine, theirs := len(mailsWith2906(t, owner.email, title)), len(mailsWith2906(t, now.email, title))
		return mine >= 2 && theirs >= 2, fmt.Sprintf("owner %d, now %d", mine, theirs)
	})
	mail := mailsWith2906(t, now.email, title)[0]
	for _, want := range []string{owner.email, name, "This week"} {
		if !strings.Contains(mail.html, want) {
			t.Errorf("the email does not show %q", want)
		}
	}
	if replyTo := asJSON(mail.headers["Reply-To"]); !strings.Contains(replyTo, owner.email) {
		t.Errorf("a reply goes to %s, want %s", replyTo, owner.email)
	}
	if n := len(mailsWith2906(t, off.email, title)); n != 0 {
		t.Errorf("%d emails to a person who turned message email off", n)
	}
	for _, r := range queueRows2906(t, devDB(t), daily.email, title) {
		if !r.digest || r.status != "pending" {
			t.Errorf("the daily reader's row = %+v, want it waiting for the digest", r)
		}
	}

	status, body := owner.do(t, http.MethodGet, "/api/v1/portal/scripts/"+scriptID+"/runs/"+second+"/posts", nil)
	posts := asList(body["posts"])
	if status != http.StatusOK || len(posts) != 1 {
		t.Fatalf("the run's posts: %d %v", status, body)
	}
	people := byPerson3044(posts[0]["recipients"])
	want := map[string]string{owner.email: "sent", now.email: "sent", off.email: "off", daily.email: "daily"}
	for email, state := range want {
		if people[email]["email"] != state || people[email]["access"] != "held" {
			t.Errorf("the run's page says %v of %s, want %s and access held", people[email], email, state)
		}
	}
	if posts[0]["asset_id"] != assetID || posts[0]["title"] != title {
		t.Errorf("the run's post = %v", posts[0])
	}
}

// TestIssue3044_EveryFormOfPeople: an address, a name, a list of both and a
// list as a string of JSON each reach the one person, once.
func TestIssue3044_EveryFormOfPeople(t *testing.T) {
	m := newTeam3044(t, nil)
	sender := m.person("sender")
	label := "reader" + unique1579()
	reader := m.person(label)
	forms := map[string]any{
		"an address":               reader.email,
		"a name":                   label,
		"a list of both":           []any{strings.ToUpper(reader.email), "Acceptance " + label},
		"a string of a JSON list":  fmt.Sprintf(`["%s"]`, reader.email),
		"an address with its name": fmt.Sprintf("Acceptance Reader <%s>", reader.email),
	}
	for form, people := range forms {
		title := message3044("form")
		out := sender.mcp.call("notify", map[string]any{"action": "send", "title": title, "body": "Hello.", "people": people})
		got := byPerson3044(out["recipients"])
		if out["kind"] != "people" || len(got) != 1 || got[reader.email]["email"] != "immediate" {
			t.Errorf("%s answered %v", form, out)
		}
		awaitInbox(t, sessionInbox(t, reader.externalSession), reader.email, title, 1)
		if n := rowsAbout3044(t, title); n != 1 {
			t.Errorf("%s wrote %d rows", form, n)
		}
	}
}

// TestIssue3044_ARefusalTellsNobodyAndSharesNothing: one entry that is
// nobody, two people, or a person with No access refuses the whole message,
// in the same words for someone outside and someone set to No access.
func TestIssue3044_ARefusalTellsNobodyAndSharesNothing(t *testing.T) {
	m := newTeam3044(t, nil)
	sender, reader := m.person("sender"), m.person("reader")
	twin := "twin" + unique1579()
	one, two := m.person(twin), m.person(twin)
	gone := m.person("gone")
	if status, out := m.admin.rest(http.MethodPut, "/api/v1/admin/people/"+gone.email+"/no-access", http.NoBody); status >= 300 {
		t.Fatalf("setting No access: %d %v", status, out)
	}
	assetID, assetTitle := asset2906(t, sender, "refused")
	outside := "someone-" + unique1579() + "@elsewhere.example.org"

	waitFor(t, "No access on every replica", func() (bool, string) {
		for range 6 {
			res, text, err := sender.mcp.callRaw("notify", map[string]any{"action": "send", "title": message3044("gone"), "people": gone.email})
			if err != nil || !res.IsError {
				return false, text
			}
		}
		return true, ""
	})
	for name, tc := range map[string]struct {
		people any
		want   []string
	}{
		"outside the platform": {[]any{reader.email, outside}, []string{outside, "through an api connection to the application's email service", "an administrator can add an email channel"}},
		"set to No access":     {[]any{reader.email, gone.email}, []string{"nobody in the user directory", "through an api connection to the application's email service", "an administrator can add an email channel"}},
		"a name of two people": {[]any{reader.email, twin}, []string{one.email, two.email}},
		"a name of nobody":     {"Nobody " + unique1579(), []string{"nobody in the user directory"}},
		"an empty list":        {[]any{}, []string{"names nobody"}},
		"a number":             {7, []string{"people"}},
		"a number in the list": {[]any{reader.email, 7}, []string{"entry 2"}},
		"a broken JSON list":   {`["` + reader.email, []string{"not a JSON list"}},
	} {
		title := message3044("refused")
		text := refused3044(t, sender.mcp, map[string]any{"action": "send", "title": title, "body": "b", "people": tc.people})
		published := refused3044(t, sender.mcp, map[string]any{"action": "publish", "asset": assetID, "people": tc.people})
		for _, want := range tc.want {
			if !strings.Contains(text, want) || !strings.Contains(published, want) {
				t.Errorf("%s: send said %s; publish said %s; want %q", name, text, published, want)
			}
		}
		if strings.Contains(text, sender.email) {
			t.Errorf("%s: the refusal lists people it was not asked about: %s", name, text)
		}
		if n := rowsAbout3044(t, title) + rowsAbout3044(t, assetTitle); n != 0 {
			t.Errorf("%s: %d notifications were written", name, n)
		}
		if s := shares3044(t, sender, assetID); len(s) != 0 {
			t.Errorf("%s: the asset was shared: %v", name, s)
		}
	}
	for field, value := range map[string]any{"target": "general", "data": map[string]any{"a": 1}, "reply_to": "a@example.com", "channel": "ops"} {
		text := refused3044(t, sender.mcp, map[string]any{"action": "send", "title": message3044("field"), "people": reader.email, field: value})
		if !strings.Contains(text, "channel") {
			t.Errorf("%s with people: %s", field, text)
		}
	}
	if text := refused3044(t, sender.mcp, map[string]any{"action": "publish", "asset": assetID, "people": reader.email, "access": "signed_in"}); !strings.Contains(text, "with people") {
		t.Errorf("access signed_in with people: %s", text)
	}
	if n := mailCount2906(t, outside); n != 0 {
		t.Errorf("%d emails were sent outside the platform", n)
	}
}

// addPeople3044 adds n people to the user directory, named Reader00 and up
// with the last name given, and answers their addresses.
func addPeople3044(t *testing.T, admin *client, n int, lastName string) []string {
	t.Helper()
	out := make([]string, 0, n)
	for i := range n {
		email := fmt.Sprintf("acc-3044-%s-%d@client.example.org", lastName, i)
		if status, body := admin.rest(http.MethodPost, "/api/v1/admin/users", jsonBody(t, map[string]any{
			"email": email, "first_name": fmt.Sprintf("Reader%02d", i), "last_name": lastName,
		})); status >= 300 {
			t.Fatalf("adding %s: %d %v", email, status, body)
		}
		t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/users/"+email, http.NoBody) })
		out = append(out, email)
	}
	return out
}

// TestIssue3044_ANameIsOnlyAnAnswerWhenEveryMatchWasRead: where more people
// share a name than one lookup reads, a full name that matches one of those
// read, or none, reaches nobody and shares nothing, and asks for the address.
func TestIssue3044_ANameIsOnlyAnAnswerWhenEveryMatchWasRead(t *testing.T) {
	m := newTeam3044(t, nil)
	sender := m.person("sender")
	family := "family" + unique1579()
	addPeople3044(t, m.admin, 101, family)
	assetID, assetTitle := asset2906(t, sender, "crowd")
	for _, name := range []string{"Reader07 " + family, "Nobody " + family} {
		title := message3044("crowd")
		for _, text := range []string{
			refused3044(t, sender.mcp, map[string]any{"action": "send", "title": title, "people": name}),
			refused3044(t, sender.mcp, map[string]any{"action": "publish", "asset": assetID, "people": []any{name}}),
		} {
			if !strings.Contains(text, "name the person by email address") || strings.Contains(text, "nobody in the user directory") {
				t.Errorf("%s: %s", name, text)
			}
		}
		res, text, err := sender.mcp.callRaw("manage_asset", map[string]any{"action": "share", "asset_id": assetID, "recipient": name})
		if err != nil || !res.IsError || !strings.Contains(text, "name the person by email address") {
			t.Errorf("sharing with %s: %v %s", name, err, text)
		}
		if n := rowsAbout3044(t, title) + rowsAbout3044(t, assetTitle); n != 0 {
			t.Errorf("%s: %d notifications were written", name, n)
		}
	}
	if s := shares3044(t, sender, assetID); len(s) != 0 {
		t.Errorf("the asset was shared: %v", s)
	}
}

// TestIssue3044_OnlyPeopleWhoCanOpenTheAssetAreTold: someone who reads an
// asset and does not own it gives nobody access to it, whatever they ask; a
// person who cannot open it is told nothing and is named in the answer; and
// an existing permission is left as it is.
func TestIssue3044_OnlyPeopleWhoCanOpenTheAssetAreTold(t *testing.T) {
	m := newTeam3044(t, nil)
	owner, editor, stranger := m.person("owner"), m.person("editor"), m.person("stranger")
	assetID, title := asset2906(t, owner, "private", editor.email)
	told := func(p person2906) int {
		n := 0
		for _, r := range inbox2906(t, sessionInbox(t, p.externalSession), p.email, title) {
			if r["category"] == "message" {
				n++
			}
		}
		return n
	}
	before := shares3044(t, owner, assetID)

	for _, args := range []map[string]any{{}, {"access": "share"}, {"access": "existing"}} {
		args["action"], args["asset"], args["people"] = "publish", assetID, []any{owner.email, stranger.email}
		out := editor.mcp.call("notify", args)
		notSent := byPerson3044(out["not_sent"])
		if notSent[stranger.email]["reason"] != "they cannot open the asset" || byPerson3044(out["recipients"])[owner.email]["access"] != "held" {
			t.Errorf("publishing with access %v answered %v", args["access"], out)
		}
	}
	if n := told(owner); n != 3 {
		t.Errorf("the owner was told %d times, want 3", n)
	}
	if n := told(stranger); n != 0 || opens3044(t, stranger, assetID) {
		t.Errorf("someone who cannot open the asset was told of it %d times, or given it", n)
	}
	if n := len(queueRows2906(t, devDB(t), stranger.email, title)); n != 0 {
		t.Errorf("%d rows hold the asset's excerpt for someone who cannot open it", n)
	}
	if after := shares3044(t, owner, assetID); asJSON(after) != asJSON(before) {
		t.Errorf("the shares changed from %v to %v", before, after)
	}

	// The owner reaches both: one had access, and keeps it as it was.
	out := owner.mcp.call("notify", map[string]any{"action": "publish", "asset": assetID, "people": []any{editor.email, stranger.email}})
	got := byPerson3044(out["recipients"])
	if got[editor.email]["access"] != "held" || got[stranger.email]["access"] != "given" {
		t.Errorf("the owner's publish answered %v", out)
	}
	after := shares3044(t, owner, assetID)
	if after[editor.email] != before[editor.email] || after[stranger.email] != "viewer" || len(after) != 2 {
		t.Errorf("shares = %v, were %v", after, before)
	}
	awaitInbox(t, sessionInbox(t, stranger.externalSession), stranger.email, title, 1)
}

// TestIssue3044_AKeyHoldsBackARepeat: a repeat inside its window reaches
// nobody and gives nobody access; another automation's key is its own.
func TestIssue3044_AKeyHoldsBackARepeat(t *testing.T) {
	m := newTeam3044(t, nil)
	owner, reader, late := m.person("owner"), m.person("reader"), m.person("late")
	assetID, title := asset2906(t, owner, "keyed")
	args := func(who ...any) map[string]any {
		return map[string]any{"action": "publish", "asset": assetID, "people": who, "key": "weekly", "repeat_after": "6h"}
	}
	owner.mcp.call("notify", args(reader.email))
	awaitInbox(t, sessionInbox(t, reader.externalSession), reader.email, title, 1)
	if out := owner.mcp.call("notify", args(reader.email, late.email)); out["suppressed"] != true {
		t.Errorf("a repeat inside its window answered %v", out)
	}
	if n := len(inbox2906(t, sessionInbox(t, late.externalSession), late.email, title)); n != 0 || opens3044(t, late, assetID) {
		t.Errorf("a held-back publish told someone %d times, or left them with access", n)
	}

	// The automation's key is its own, though its owner used the same word:
	// its first post arrives, and its second is held back.
	_, name := save3044(t, owner, "keyed", fmt.Sprintf(`
def main():
    """Publishes under the same key as a person did."""
    platform.publish(people = %q, name = %q, key = "weekly", repeat_after = "6h")
`, reader.email, assetID))
	run3044(t, owner, name)
	var rows int
	waitFor(t, "the automation's own post", func() (bool, string) {
		rows = len(inbox2906(t, sessionInbox(t, reader.externalSession), reader.email, title))
		return rows >= 2, fmt.Sprintf("%d rows", rows)
	})
	run3044(t, owner, name)
	if n := rowsAbout3044(t, title); n != rows {
		t.Errorf("a second run inside the window took the rows from %d to %d", rows, n)
	}
}

// TestIssue3044_TheHourlyCapHoldsAcrossReplicas: sends racing on two replicas
// reach the cap and never pass it; the one past it is refused whole, with the
// reason.
func TestIssue3044_TheHourlyCapHoldsAcrossReplicas(t *testing.T) {
	m := newTeam3044(t, nil)
	sender := m.person("sender")
	limit := int(number(t, sender.mcp.call("notify", map[string]any{"action": "list"}), "people_per_hour"))
	const each = 50
	if limit%each != 0 || limit > 200 {
		t.Fatalf("the dev stack's cap is %d; this criterion fills it %d at a time", limit, each)
	}
	people := make([]any, 0, each)
	for _, email := range addPeople3044(t, m.admin, each, "cap"+unique1579()) {
		people = append(people, email)
	}
	sessions := []*client{}
	for _, r := range replicas(t) {
		sessions = append(sessions, connectAt(t, r.base, sender.idToken))
	}
	title := message3044("cap")
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		refused []string
	)
	sends := limit/each + 2
	for i := range sends {
		c := sessions[i%len(sessions)]
		wg.Go(func() {
			res, text, err := c.callRaw("notify", map[string]any{"action": "send", "title": title, "people": slices.Clone(people)})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("notify: %v", err)
			} else if res.IsError {
				refused = append(refused, text)
			}
		})
	}
	wg.Wait()
	if n := rowsAbout3044(t, title); n != limit || len(refused) != 2 {
		t.Errorf("%d people were reached and %d sends refused, want %d and 2", n, len(refused), limit)
	}
	for _, text := range refused {
		if !strings.Contains(text, fmt.Sprintf("%d people", limit)) || !strings.Contains(text, "nobody was sent it") {
			t.Errorf("the refusal does not say why: %s", text)
		}
	}
}

// TestIssue3044_ThePersonaDecides: a persona without the setting is refused,
// an administrator turns it on, an external persona never has it, and a
// persona that may not share sends no file and gives no access.
func TestIssue3044_ThePersonaDecides(t *testing.T) {
	reach := newTeam3044(t, nil)
	reader := reach.person("reader")
	m := newTeam3044(t, map[string]any{"message_people": false})
	sender := m.person("sender")
	send := func(title string) map[string]any {
		return map[string]any{"action": "send", "title": title, "people": reader.email}
	}
	title := message3044("persona")
	if text := refused3044(t, sender.mcp, send(title)); !strings.Contains(text, "Messages to people") {
		t.Errorf("the refusal does not name the setting: %s", text)
	}
	if out := sender.mcp.call("notify", map[string]any{"action": "list"}); out["message_people"] != false {
		t.Errorf("list = %v", out)
	}
	if n := rowsAbout3044(t, title); n != 0 {
		t.Errorf("a refused message wrote %d rows", n)
	}

	path := "/api/v1/admin/personas/" + m.persona.name
	set := func(fields map[string]any) {
		t.Helper()
		body := map[string]any{
			"name": m.persona.name, "display_name": "Acceptance msg", "roles": []any{m.persona.role},
			"allow_tools": []any{"*"}, "allow_connections": []any{"*"},
		}
		for k, v := range fields {
			body[k] = v
		}
		if status, out := m.admin.rest(http.MethodPut, path, jsonBody(t, body)); status != http.StatusOK {
			t.Fatalf("saving the persona: %d %v", status, out)
		}
	}
	await := func(want bool) {
		t.Helper()
		waitFor(t, fmt.Sprintf("message_people %v on every replica", want), func() (bool, string) {
			for _, r := range replicas(t) {
				out := connectAt(t, r.base, sender.idToken).call("notify", map[string]any{"action": "list"})
				if out["message_people"] != want {
					return false, r.name
				}
			}
			return true, ""
		})
	}
	set(map[string]any{"message_people": true, "allow_sharing": false})
	if _, got := m.admin.rest(http.MethodGet, path, http.NoBody); got["message_people"] != true {
		t.Errorf("the saved persona = %v", got)
	}
	await(true)
	sender.mcp.call("notify", send(title))
	awaitInbox(t, sessionInbox(t, reader.externalSession), reader.email, title, 1)

	assetID, assetTitle := asset2906(t, sender, "unshared")
	withFile := send(message3044("file"))
	withFile["attachments"] = []any{assetID}
	if text := refused3044(t, sender.mcp, withFile); !strings.Contains(text, "sharing is not available") {
		t.Errorf("a file from a persona that may not share: %s", text)
	}
	out := sender.mcp.call("notify", map[string]any{"action": "publish", "asset": assetID, "people": reader.email})
	if byPerson3044(out["not_sent"])[reader.email] == nil || number(t, out, "queued") != 0 {
		t.Errorf("a publish from a persona that may not share answered %v", out)
	}
	if s := shares3044(t, sender, assetID); len(s) != 0 || rowsAbout3044(t, assetTitle) != 0 {
		t.Errorf("the asset reached someone: %v", s)
	}

	// Left out of a save, the setting is off again.
	set(nil)
	await(false)
}

// TestIssue3044_AMessageAlwaysNamesItsSender: a key that is no person sends
// none, though its persona may, and an external persona never may.
func TestIssue3044_AMessageAlwaysNamesItsSender(t *testing.T) {
	m := newTeam3044(t, nil)
	reader := m.person("reader")
	name := "acc-3044-" + unique1579()
	status, key := m.admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{
		"name": name, "roles": []any{m.persona.role}, "expires_in": "1h",
	}))
	if status != http.StatusCreated {
		t.Fatalf("minting a key: %d %v", status, key)
	}
	t.Cleanup(func() { m.admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	secret := fmt.Sprint(key["key"])
	awaitPersona2241(t, secret, m.persona.name)
	title := message3044("nobody")
	text := refused3044(t, connectAs(t, secret), map[string]any{"action": "send", "title": title, "people": reader.email})
	if !strings.Contains(text, "from a person") || rowsAbout3044(t, title) != 0 {
		t.Errorf("a key that is nobody: %s", text)
	}

	// External takes the setting away, whatever was saved.
	outside := newPersona2290(t, m.admin, "ext", map[string]any{"message_people": true, "external": true})
	status, report := m.admin.rest(http.MethodPost, "/api/v1/admin/personas/effective-access", jsonBody(t, map[string]any{
		"name": outside.name, "roles": []any{outside.role}, "allow_tools": []any{"*"}, "message_people": true, "external": true,
	}))
	if status != http.StatusOK || report["message_people"] != false {
		t.Errorf("an external persona's access: %d, message_people %v", status, report["message_people"])
	}
	ext := newPerson2290(t, m.admin, outside, "ext")
	// connectAs opens with platform_info, which an external person is refused too.
	hc := &http.Client{Transport: authRoundTripper{key: ext.idToken, base: http.DefaultTransport}}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "acceptance-3044", Version: "1.0.0"}, nil).
		Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: baseURL(), HTTPClient: hc}, nil)
	if err != nil {
		t.Fatalf("opening an MCP session as the external person: %v", err)
	}
	defer func() { _ = session.Close() }()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "notify", Arguments: map[string]any{"action": "send", "title": title, "people": reader.email}})
	if err == nil && !res.IsError {
		t.Errorf("an external person messaged someone: %v", res.Content)
	}
	if n := rowsAbout3044(t, title); n != 0 {
		t.Errorf("%d rows were written", n)
	}
}

// TestIssue3044_PeopleSeeItInThePortal: the persona editor's setting, the
// message's row in the Inbox and its button, the Messages choice in Settings,
// and the run page's list of who was sent it, in a real browser.
func TestIssue3044_PeopleSeeItInThePortal(t *testing.T) {
	m := newTeam3044(t, map[string]any{"message_people": false})
	reader := m.person("reader")
	saved := m.admin.call("save_asset", map[string]any{
		"name": message3044("browser"), "content_type": "text/html", "content": "<p>Bookings are up.</p>", "description": "Acceptance #3044.",
	})
	assetID := fmt.Sprint(saved["asset_id"])
	t.Cleanup(func() {
		_, _, _ = m.admin.callRaw("manage_asset", map[string]any{"action": "delete", "asset_id": assetID})
	})
	_, body := m.admin.rest(http.MethodGet, "/api/v1/portal/assets/"+assetID, http.NoBody)
	title := fmt.Sprint(body["name"])
	me := person2906{externalSession: externalSession{email: "admin@example.com"}, mcp: m.admin}
	scriptID, script := save3044(t, me, "browser", fmt.Sprintf(`
def main():
    """Publishes the report to its owner and a reader."""
    platform.publish(people = [%q, %q], name = %q)
`, me.email, reader.email, assetID))
	runID := run3044(t, me, script)
	var link string
	waitFor(t, "the run's message in the administrator's Inbox", func() (bool, string) {
		rows := inbox2906(t, clientInbox(m.admin), me.email, title)
		if len(rows) > 0 {
			link = fmt.Sprint(rows[0]["link"])
		}
		return len(rows) > 0, fmt.Sprintf("%d rows", len(rows))
	})
	// The portal is opened at the address its links carry: one at another
	// address opens in a new tab.
	public, _, found := strings.Cut(link, "/portal/")
	if !found {
		t.Fatalf("the message links to %q, which is no page of the portal", link)
	}

	root, _ := filepath.Abs("../..")
	cmd := exec.Command("npx", "playwright", "test", "--config", "e2e/message-people/playwright.config.ts")
	cmd.Dir = filepath.Join(root, "ui")
	cmd.Env = append(os.Environ(), "MSG_BASE_URL="+public, "MSG_KEY="+devAPIKey(), "MSG_PERSONA="+m.persona.name, "MSG_TITLE="+title,
		"MSG_SCRIPT="+script, "MSG_RUN_PATH=/portal/automations/"+scriptID+"/runs/"+runID, "MSG_READER=Acceptance reader", "MSG_ASSET="+assetID)
	out, err := cmd.CombinedOutput()
	t.Logf("playwright against %s:\n%s", public, out)
	if err != nil {
		t.Fatalf("the browser cases failed: %v", err)
	}
	pollUntil(t, "the persona saved in the editor", 30*time.Second, func() (bool, string) {
		_, got := m.admin.rest(http.MethodGet, "/api/v1/admin/personas/"+m.persona.name, http.NoBody)
		return got["message_people"] == true, asJSON(got["message_people"])
	})
}
