//go:build integration

package acceptance

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3576: notify is for the people who use the platform and the
// people who run what is built on it, and an application or a site mails its
// own customers through an api connection to its own email service. The tool's
// description, the script contract, the refusal for a stranger's address and
// the built-in pages say the same, and the pages' examples run as written
// against an email service this test stands in for (no provider's service can
// be one of the dev stack's upstreams).
//
// Wire forms: notify's people is sent as a string holding an address, a list
// of strings, and a string holding a JSON list, and platform.notify's as a
// string and a list. search takes intent and purpose as strings, and
// manage_script and fetch take strings. No other parameter is touched.

const (
	mailPage3576 = "mcp:knowledge_page:platform-application-email"
	purpose3576  = "Acceptance #3576: who is mailed with what."
)

// mail3576 is one request the email service received.
type mail3576 struct {
	key, auth, to, subject, text string
}

// provider3576 is the email service: it records what it is sent.
type provider3576 struct {
	mu    sync.Mutex
	mails []mail3576
}

func (p *provider3576) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body struct{ To, Subject, Text string }
	_ = json.Unmarshal(raw, &body)
	p.mu.Lock()
	p.mails = append(p.mails, mail3576{r.Header.Get("Idempotency-Key"), r.Header.Get("Authorization"), body.To, body.Subject, body.Text})
	p.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = io.WriteString(w, `{"queued":true}`)
}

// to is the mails sent to one address.
func (p *provider3576) to(address string) []mail3576 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(p.mails), func(m mail3576) bool { return m.to != address })
}

// newProvider3576 starts an email service and connects it as the page says:
// the key a stored secret, sent as a bearer token.
func newProvider3576(t *testing.T, admin *client) (p *provider3576, conn, key string) {
	t.Helper()
	p = &provider3576{}
	srv := httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(srv.Close)
	conn = "acc-3576-mail-" + strings.ToLower(unique1579())
	name, value := secret2051(t, admin, []string{}, conn)
	if status := admin.restJSON(http.MethodPut, "/api/v1/admin/connection-instances/api/"+conn, map[string]any{
		"description": "Acceptance #3576: the application's email service",
		"config":      map[string]any{"base_url": srv.URL, "auth_mode": "bearer", "credential": "{{secret:" + name + "}}"},
	}); status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("saving the email service connection: HTTP %d", status)
	}
	t.Cleanup(func() { admin.rest(http.MethodDelete, "/api/v1/admin/connection-instances/api/"+conn, http.NoBody) })
	return p, conn, value
}

// pageScript3576 is the built-in page's one script holding marker, sending
// through conn.
func pageScript3576(t *testing.T, c *client, page, marker, conn string) string {
	t.Helper()
	got := asJSON(c.call("fetch", map[string]any{"reference": page, "purpose": purpose3576}))
	var out map[string]any
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatalf("fetching %s: %v", page, err)
	}
	for _, src := range blocks2413(text3576(out), "python") {
		if strings.Contains(src, marker) {
			if !strings.Contains(src, `PROVIDER = "mail-provider"`) {
				t.Fatalf("%s's script does not name the email service connection:\n%s", page, src)
			}
			return strings.Replace(src, `PROVIDER = "mail-provider"`, fmt.Sprintf("PROVIDER = %q", conn), 1)
		}
	}
	t.Fatalf("%s has no script holding %q", page, marker)
	return ""
}

// text3576 is every string an answer holds, joined.
func text3576(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		var b strings.Builder
		for _, e := range x {
			b.WriteString(text3576(e) + "\n")
		}
		return b.String()
	case []any:
		var b strings.Builder
		for _, e := range x {
			b.WriteString(text3576(e) + "\n")
		}
		return b.String()
	}
	return ""
}

// A client reads the rule, both sides of it and the page, where it decides
// whether notify is the tool, and an author where the call is described.
func TestIssue3576_TheToolAndTheScriptHelpSayWhoNotifyIsFor(t *testing.T) {
	c := connect(t)
	i := slices.IndexFunc(c.tools(), func(tool *mcp.Tool) bool { return tool.Name == "notify" })
	if i < 0 {
		t.Fatal("notify is not listed")
	}
	desc := c.tools()[i].Description
	for _, want := range []string{"people who use this platform", "own email service", "Telling the team", mailPage3576} {
		if at := strings.Index(desc, want); at < 0 || at > 1200 {
			t.Errorf("notify's description does not open with %q: at %d", want, at)
		}
	}
	help := text3576(c.call("manage_script", map[string]any{"command": "help"}))
	_, entry, ok := strings.Cut(help, "platform.notify(channel, title")
	if !ok {
		t.Fatal("the script help has no platform.notify entry")
	}
	entry = strings.Join(strings.Fields(entry), " ")
	for _, want := range []string{"people who use this platform", "own customers", "api_invoke_endpoint", "platform-application-email"} {
		if !strings.Contains(entry[:min(len(entry), 1100)], want) {
			t.Errorf("platform.notify's entry does not say %q first: %s", want, entry[:min(len(entry), 1100)])
		}
	}
}

// A message to someone with no account here is refused in every form people
// takes, sends nothing, and names the email service connection. However often
// it is refused, it never asks for a report: nothing is missing.
func TestIssue3576_AStrangersAddressIsRefusedNamingTheEmailServiceConnection(t *testing.T) {
	c := connect(t)
	stranger := "buyer-" + unique1579() + "@elsewhere.example.org"
	forms := []any{stranger, []any{stranger}, `["` + stranger + `"]`}
	for round := range 2 {
		for _, people := range forms {
			title := "acc-3576 " + unique1579()
			res, text, err := c.callRaw("notify", map[string]any{"action": "send", "title": title, "body": "Thank you.", "people": people})
			if err != nil || !res.IsError {
				t.Fatalf("people=%v was not refused: %v %s", people, err, text)
			}
			checkRefusal3576(t, fmt.Sprintf("round %d people=%v", round+1, people), text)
			if n := rowsAbout3044(t, title); n != 0 {
				t.Errorf("people=%v wrote %d notifications", people, n)
			}
		}
	}
	for _, people := range []string{fmt.Sprintf("%q", stranger), fmt.Sprintf("[%q]", stranger)} {
		title := "acc-3576 " + unique1579()
		src := fmt.Sprintf("def main():\n    \"\"\"Messages a stranger.\"\"\"\n    platform.notify(people = %s, title = %q)\n", people, title)
		out := c.call("manage_script", map[string]any{"command": "run_draft", "name": "acc-3576-" + unique1579(), "source": src, "allow_writes": true, "purpose": purpose3576})
		checkRefusal3576(t, "platform.notify people="+people, text3576(out))
		if n := rowsAbout3044(t, title); n != 0 {
			t.Errorf("platform.notify people=%s wrote %d notifications", people, n)
		}
	}
	time.Sleep(time.Second)
	if n := mailCount2906(t, stranger); n != 0 {
		t.Errorf("%d emails reached the stranger", n)
	}
}

func checkRefusal3576(t *testing.T, what, text string) {
	t.Helper()
	for _, want := range []string{"nobody in the user directory", "api connection to the application's email service", mailPage3576, "an administrator can add an email channel"} {
		if !strings.Contains(text, want) {
			t.Errorf("%s: the refusal does not say %q: %s", what, want, text)
		}
	}
	if strings.Contains(text, "manage_feedback") {
		t.Errorf("%s: the refusal asks for a report: %s", what, text)
	}
}

// Someone looking for how to email a customer finds a page that shows the
// email service connection.
func TestIssue3576_SearchingForCustomerMailFindsTheEmailServiceConnection(t *testing.T) {
	c := connect(t)
	mail, public := pageID3569(t, "platform-application-email"), pageID3569(t, "platform-public-applications")
	for _, intent := range []string{"send an email to a customer", "order confirmation email", "send a newsletter", "email the person who filled in a form"} {
		found := asJSON(c.call("search", map[string]any{"intent": intent, "sources": []string{"knowledge_pages"}, "purpose": purpose3576}))
		if !strings.Contains(found, mail) && !strings.Contains(found, public) {
			t.Errorf("search %q returned no page that shows the email service connection: %s", intent, found)
		}
	}
}

// The form example runs as written: one submission makes one request to the
// email service, to the address given, in fixed words, under the event's id.
// The service's key reaches the service and nothing the platform keeps.
func TestIssue3576_TheFormExampleConfirmsASubmissionOnce(t *testing.T) {
	admin := connect(t)
	p, conn, key := newProvider3576(t, admin)
	form, _ := bindForm(t, admin, "acc-3576-form", formFields, map[string]any{"auth_mode": "public", "ip_rate_limit": 60})
	name := endpointName("acc-3576-confirm")
	// The save runs the page's own tests, one of which confirms the same event
	// twice and finds the same Idempotency-Key on both.
	if out := admin.call("manage_script", map[string]any{
		"command": "create", "name": name, "description": "Acceptance #3576: confirms a form submission.",
		"source": pageScript3576(t, admin, mailPage3576, "Confirms a contact form submission", conn),
	}); out["status"] != "created" {
		t.Fatalf("saving the page's form script with its tests: %v", out)
	}
	admin.webhookSet(name, "form-"+form)
	t.Cleanup(func() { admin.webhookOff(name, "form-"+form) })

	sender := "ann-" + strings.ToLower(unique1579()) + "@example.com"
	typed := "typed-" + unique1579()
	shown := showForm(t, baseURL(), form, "", nil)
	shown.waitToFill()
	if status, out := submitForm(t, baseURL(), form, shown.fields(map[string]string{"email": sender, "message": typed}), true, nil); status != http.StatusOK {
		t.Fatalf("submitting the form: %d %v", status, out)
	}
	run := issue2332Runs(t, admin, name, 1)[0]
	if run["status"] != "succeeded" {
		t.Fatalf("the confirmation run: %v", run)
	}
	mails := p.to(sender)
	if len(mails) != 1 {
		t.Fatalf("one submission made %d requests to the email service: %v", len(mails), mails)
	}
	if m := mails[0]; m.key != fmt.Sprint(run["event_id"]) || m.auth != "Bearer "+key || strings.Contains(m.subject+m.text, typed) || m.text == "" {
		t.Errorf("the mail is not the page's, under the event's id %v: %+v", run["event_id"], m)
	}
	noKey3576(t, admin, fmt.Sprint(run["run_id"]), key)
}

// noKey3576 fails when the key, in any encoding, is in the run as the
// platform answers it, its rows, or an audit row of the last minutes.
func noKey3576(t *testing.T, admin *client, runID, key string) {
	t.Helper()
	quoted, _ := json.Marshal(key)
	forms := []string{key, base64.StdEncoding.EncodeToString([]byte(key)), hex.EncodeToString([]byte(key)), url.QueryEscape(key), strings.Trim(string(quoted), `"`)}
	told := asJSON(admin.call("manage_script", map[string]any{"command": "get_run", "run_id": runID}))
	for _, f := range forms {
		if strings.Contains(told, f) {
			t.Errorf("the run's answer holds the key as %q", f)
		}
		for what, q := range map[string]string{
			"script_runs": `SELECT COUNT(*) FROM script_runs r WHERE r.id::text = $2 AND position($1 IN row_to_json(r)::text) > 0`,
			"audit_logs":  `SELECT COUNT(*) FROM audit_logs a WHERE $2 <> '' AND a.timestamp > now() - interval '10 minutes' AND position($1 IN row_to_json(a)::text) > 0`,
		} {
			var n int
			if err := devDB(t).QueryRowContext(t.Context(), q, f, runID).Scan(&n); err != nil {
				t.Fatalf("searching %s: %v", what, err)
			}
			if n != 0 {
				t.Errorf("%s holds the key as %q in %d rows", what, f, n)
			}
		}
	}
}

// The shop's order confirmation runs as the applications page writes it: one
// new order makes one request to the email service, addressed to its buyer,
// and queues no notification.
func TestIssue3576_TheShopMailsItsBuyerThroughTheEmailService(t *testing.T) {
	s := buildShop2413(t)
	status, out := s.checkout2413(t, ann2413, map[string]string{"sku_1": "mug", "qty_1": "1"})
	if status != http.StatusOK {
		t.Fatalf("the checkout answered %d: %v", status, out)
	}
	orders := orders2413(s.api2413(t, ann2413, "orders"))
	if len(orders) != 1 {
		t.Fatalf("the shop has %d orders, want 1", len(orders))
	}
	subject := "Order " + fmt.Sprint(orders[0].(map[string]any)["id"]) + " is placed"
	run := issue2332Runs(t, s.admin, s.confirm, 1)
	if len(run) == 0 || run[len(run)-1]["event_id"] == nil {
		t.Fatalf("the order ran no confirmation: %v", run)
	}
	waitFor(t, "the buyer's mail", func() (bool, string) {
		return len(s.provider.to(ann2413.email)) > 0, "no request yet"
	})
	mails := s.provider.to(ann2413.email)
	if len(mails) != 1 || mails[0].subject != subject || mails[0].key == "" {
		t.Errorf("one order made these requests, want one titled %q: %+v", subject, mails)
	}
	if n := rowsAbout3044(t, subject); n != 0 {
		t.Errorf("the confirmation queued %d notifications", n)
	}
}
