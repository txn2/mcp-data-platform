//go:build integration

package acceptance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3122: every mailbox source's detail carries reread, null
// until a re-read has run, so a caller can tell "never re-read" from a
// platform with no re-read; any other source leaves the key out. A person
// sees the same thing on the source's page in Admin > Webhooks: the Re-read
// card appears once a re-read has run, and nothing before (RereadCard reads
// the null as none, ui/src/pages/webhooks/RereadFolder.tsx).
//
// Wire forms: GET /api/v1/admin/webhooks/sources/{name} takes no body; the
// mailbox source is created with the admin API's JSON object (folders and
// allow_senders arrays of strings); the re-read is POST .../reread with a JSON
// object of folder and since strings; api_invoke_endpoint is called with
// string connection, method, path, select and purpose, over an API connection
// whose base URL is this platform; the form is a manage_script save bound to
// an endpoint, as #2178's criteria bind one.

// mailbox3122 makes an empty folder and a mailbox source reading it, and
// returns the source's name and the folder.
func mailbox3122(t *testing.T, c *client) (name, folder string) {
	t.Helper()
	run := strconv.FormatInt(time.Now().UnixNano()%1_000_000_000_000, 36)
	folder = "Reread3122-" + run
	mb := issue2247Mailbox(t)
	if err := mb.Create(folder, nil).Wait(); err != nil {
		t.Fatalf("creating folder %s: %v", folder, err)
	}
	t.Cleanup(func() { _ = mb.Delete(folder).Wait() })
	name = "reread3122-" + run
	issue1870Create(t, c, issue2247Source(t, name, folder, issue2247Password))
	return name, folder
}

// detail3122 is a source's detail as raw JSON keys.
func detail3122(t *testing.T, c *client, name string) map[string]json.RawMessage {
	t.Helper()
	status, body := c.restText("/api/v1/admin/webhooks/sources/" + name)
	if status != http.StatusOK {
		t.Fatalf("reading %s: %d %s", name, status, body)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &keys); err != nil {
		t.Fatalf("the detail of %s is not a JSON object: %v", name, err)
	}
	return keys
}

// TestIssue3122_ANeverReReadMailboxAnswersRereadNull: a mailbox source never
// re-read answers "reread": null, the key present.
func TestIssue3122_ANeverReReadMailboxAnswersRereadNull(t *testing.T) {
	c := connect(t)
	name, _ := mailbox3122(t, c)
	keys := detail3122(t, c, name)
	raw, ok := keys["reread"]
	if !ok || string(raw) != "null" {
		t.Fatalf("a mailbox source never re-read answers reread %q (present %v), want null", raw, ok)
	}
}

// TestIssue3122_AfterAReReadTheDetailCarriesIt: after a re-read the same
// route answers its state, counts and times.
func TestIssue3122_AfterAReReadTheDetailCarriesIt(t *testing.T) {
	c := connect(t)
	name, folder := mailbox3122(t, c)
	asked := time.Now()
	if status, out, raw := reread3096(t, c, name, folder, today3096()); status != http.StatusAccepted {
		t.Fatalf("asking for a re-read answered %d: %v %s", status, out, raw)
	}
	r := finished3096(t, c, name, asked)
	if _, ok := r["counts"].(map[string]any); !ok || r["started_at"] == nil || r["finished_at"] == nil || r["folder"] != folder {
		t.Fatalf("the detail's reread after a re-read: %v", r)
	}
}

// spec3122 is the one operation of this platform's admin API the criterion
// reads through the gateway.
const spec3122 = `
openapi: 3.0.3
info: {title: Platform admin, version: "1"}
paths:
  /api/v1/admin/webhooks/sources/{name}:
    get:
      operationId: getWebhookSource
      summary: A webhook source and its status
      parameters:
        - {name: name, in: path, required: true, schema: {type: string}}
      responses: {"200": {description: ok}}
`

// self3122 registers an API connection over this platform's own admin API,
// signed in with the caller's key, as an agent reading the platform's API
// through the gateway would have.
func self3122(t *testing.T, c *client) string {
	t.Helper()
	conn := "acc-3122-" + unique1579()
	catalog := "/api/v1/admin/api-catalogs"
	if status := c.restJSON(http.MethodPost, catalog, map[string]any{"id": conn, "name": conn, "display_name": "Acceptance 3122", "description": "This platform's admin API."}); !succeeded(status) {
		t.Fatalf("create catalog: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, catalog+"/"+conn, http.NoBody) })
	if status := c.restJSON(http.MethodPut, catalog+"/"+conn+"/specs/admin", map[string]any{"source_kind": "inline", "content": spec3122}); !succeeded(status) {
		t.Fatalf("add spec: HTTP %d", status)
	}
	cfg := fixtureConnectionConfig(conn, conn)
	cfg["base_url"] = c.base
	cfg["credential"] = c.apiKey
	route := "/api/v1/admin/connection-instances/api/" + conn
	if status := c.restJSON(http.MethodPut, route, map[string]any{"config": cfg, "description": "Acceptance #3122"}); !succeeded(status) {
		t.Fatalf("register connection: HTTP %d", status)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, route, http.NoBody) })
	return conn
}

// TestIssue3122_SelectRereadIsNullWithoutANote: select "reread" over a
// never-re-read mailbox source's detail returns null, and no select_note says
// the field is missing.
func TestIssue3122_SelectRereadIsNullWithoutANote(t *testing.T) {
	c := connect(t)
	name, _ := mailbox3122(t, c)
	conn := self3122(t, c)
	res, text, err := c.callRaw("api_invoke_endpoint", map[string]any{
		"connection": conn, "method": "GET", "path": "/api/v1/admin/webhooks/sources/" + name,
		"select": "reread", "purpose": "Acceptance #3122: has this mailbox source been re-read?",
	})
	if err != nil || res.IsError {
		t.Fatalf("api_invoke_endpoint: %v %s", err, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("the result is not JSON: %v: %s", err, text)
	}
	if status := fmt.Sprint(out["status"]); status != "200" {
		t.Fatalf("the platform's own route answered %v through the gateway: %s", out["status"], text)
	}
	body, present := out["body"]
	if !present || body != nil || out["select_note"] != nil {
		t.Fatalf("select reread answered body %v (present %v) and select_note %v; want null and no note: %s", body, present, out["select_note"], strings.Join(strings.Fields(firstRunes(text, 900)), " "))
	}
}

// TestIssue3122_AFormSourceHasNoRereadKey: a form's source, which is not a
// mailbox, leaves reread out of its detail.
func TestIssue3122_AFormSourceHasNoRereadKey(t *testing.T) {
	admin := connect(t)
	name, _ := bindForm(t, admin, "acc-3122-form", formFields, map[string]any{"auth_mode": "public"})
	keys := detail3122(t, admin, "form-"+name)
	if raw, ok := keys["reread"]; ok {
		t.Fatalf("a form source's detail carries reread %s", raw)
	}
}
