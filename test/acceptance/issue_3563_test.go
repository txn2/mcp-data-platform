//go:build integration

package acceptance

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3563: each create, update and delete of a settings section, a
// connection or a persona adds an entry to the Change Log: what, who, when and
// the names of the changed fields, never a value.
//
// Wire forms: PUT /api/v1/admin/settings/smtp,
// /api/v1/admin/notification-channels/{name}, /api/v1/admin/bot-checks/{name} and
// /api/v1/admin/connection-instances/{kind}/{name}, POST /api/v1/admin/personas
// and PUT /api/v1/admin/personas/{name} take a JSON object, a connection's
// config an object whose values are strings, objects and booleans; GET
// /api/v1/admin/config/changelog takes kind, limit and offset in the query.
//
// The page is ui/src/pages/changelog/ChangeLogPage.test.tsx: its description,
// its filter by kind and what one entry shows. This drives the route it reads.

// logged3563 is the newest entries of one kind for one thing.
func logged3563(t *testing.T, c *client, kind, key string) []map[string]any {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/admin/config/changelog?limit=200&kind="+url.QueryEscape(kind), http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the Change Log: %d %v", status, out)
	}
	var found []map[string]any
	for _, e := range listOf(out, "entries") {
		if e["kind"] != kind {
			t.Fatalf("filtered by %s, the Change Log answers a %v", kind, e["kind"])
		}
		if e["key"] == key {
			found = append(found, e)
		}
	}
	return found
}

// expect3563 holds the newest entry of a thing, made since the test began, to
// an action and its fields.
func expect3563(t *testing.T, c *client, since time.Time, kind, key, action string, fields ...string) {
	t.Helper()
	entries := logged3563(t, c, kind, key)
	if len(entries) == 0 {
		t.Fatalf("%s %s: nothing recorded for its %s", kind, key, action)
	}
	e := entries[0]
	raw, _ := json.Marshal(e["fields"])
	var got []string
	if err := json.Unmarshal(raw, &got); err != nil || got == nil {
		t.Fatalf("%s %s: fields is %s, want a list", kind, key, raw)
	}
	if e["action"] != action || !slices.Equal(got, fields) {
		t.Errorf("%s %s: recorded %v of %v, want %s of %v", kind, key, e["action"], got, action, fields)
	}
	if asString(e["changed_by"]) == "" {
		t.Errorf("%s %s: the entry does not say who", kind, key)
	}
	if at, err := time.Parse(time.RFC3339, asString(e["changed_at"])); err != nil || at.Before(since.Truncate(time.Second)) {
		t.Errorf("%s %s: the entry is dated %v", kind, key, e["changed_at"])
	}
	if _, has := e["value"]; has {
		t.Errorf("%s %s: the entry holds a value", kind, key)
	}
}

// saved3563 sends a write the platform must take.
func saved3563(t *testing.T, c *client, method, path string, body map[string]any) {
	t.Helper()
	reader := http.NoBody
	if body == nil {
		if status, out := c.rest(method, path, reader); !succeeded(status) {
			t.Fatalf("%s %s: %d %v", method, path, status, out)
		}
		return
	}
	if status, out := c.rest(method, path, jsonBody(t, body)); !succeeded(status) {
		t.Fatalf("%s %s: %d %v", method, path, status, out)
	}
}

// absent3563 searches everything the Change Log keeps and answers for a value,
// however it is written.
func absent3563(t *testing.T, c *client, since time.Time, secret string) {
	t.Helper()
	var table string
	if err := db3253().QueryRowContext(t.Context(),
		`SELECT COALESCE(json_agg(l)::text, '') FROM config_changelog l WHERE changed_at >= $1`, since).Scan(&table); err != nil {
		t.Fatal(err)
	}
	status, out := c.rest(http.MethodGet, "/api/v1/admin/config/changelog?limit=200", http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading the Change Log: %d", status)
	}
	answer, _ := json.Marshal(out)
	for _, spelled := range spelled3253(secret) {
		if strings.Contains(table, spelled) {
			t.Errorf("the Change Log table holds a saved value, written %q", spelled)
		}
		if strings.Contains(string(answer), spelled) {
			t.Errorf("the Change Log route answers a saved value, written %q", spelled)
		}
	}
}

// unlogged3563 searches the server log for a saved secret, however it is
// written.
func unlogged3563(t *testing.T, secret string) {
	t.Helper()
	log := platformLogs2709(t)
	for _, spelled := range spelled3253(secret) {
		if strings.Contains(log, spelled) {
			t.Error("the server log holds a saved secret")
		}
	}
}

// TestIssue3563_AConnectionsChangesAreRecordedByFieldName: a connection made,
// changed and removed is three entries naming the fields. A key its kind does
// not have, which may itself be a secret pasted in the wrong place, is recorded
// as "other fields".
func TestIssue3563_AConnectionsChangesAreRecordedByFieldName(t *testing.T) {
	c := connect(t)
	since := clock3253(t)
	name := "acc-3563-" + unique1579()
	path := "/api/v1/admin/connection-instances/api/" + name
	key := "api/" + name
	secret := "s3cr3t\"&<" + unique1579() + "/+="
	pasted := "pasted-" + unique1579()
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, path, http.NoBody) })

	config := map[string]any{
		"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": secret, pasted: secret,
	}
	saved3563(t, c, http.MethodPut, path, map[string]any{"config": config, "description": "About " + secret})
	expect3563(t, c, since, "connection", key, "create", "auth_mode", "base_url", "credential", "description", "other fields")

	config["credential"] = secret + "2"
	saved3563(t, c, http.MethodPut, path, map[string]any{"config": config, "description": "About " + secret})
	expect3563(t, c, since, "connection", key, "update", "credential")

	// A secret sent back as the page shows it is the one kept: nothing changed.
	config["credential"] = "[REDACTED]"
	saved3563(t, c, http.MethodPut, path, map[string]any{"config": config, "description": "About it, " + secret})
	expect3563(t, c, since, "connection", key, "update", "description")

	// It goes only to the address it was saved for: with another address it is
	// entered again, and a save that was refused is no change.
	config["base_url"] = "https://api2.example.com"
	body := map[string]any{"config": config, "description": "About it, " + secret}
	if status, out := c.rest(http.MethodPut, path, jsonBody(t, body)); status != http.StatusBadRequest || out["type"] != "urn:mcp-data-platform:problem:enter-secret-again" {
		t.Fatalf("a kept secret and another address: %d %v", status, out)
	}
	config["credential"] = secret + "2"
	saved3563(t, c, http.MethodPut, path, body)
	expect3563(t, c, since, "connection", key, "update", "base_url")

	saved3563(t, c, http.MethodDelete, path, nil)
	expect3563(t, c, since, "connection", key, "delete", "auth_mode", "base_url", "credential", "description", "other fields")
	if n := len(logged3563(t, c, "connection", key)); n != 5 {
		t.Errorf("%d entries for five changes", n)
	}
	for _, value := range []string{secret, pasted, "api2.example.com"} {
		absent3563(t, c, since, value)
	}
	unlogged3563(t, secret)
}

// TestIssue3563_APersonasChangesAreRecordedByFieldName: the same of a persona,
// whose instructions are a field like any other.
func TestIssue3563_APersonasChangesAreRecordedByFieldName(t *testing.T) {
	c := connect(t)
	since := clock3253(t)
	name := "acc-3563-" + unique1579()
	secret := "words-" + unique1579()
	path := "/api/v1/admin/personas/" + name
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, path, http.NoBody) })

	persona := map[string]any{
		"name": name, "display_name": "Acceptance 3563", "roles": []string{name}, "allow_tools": []string{"search"},
	}
	saved3563(t, c, http.MethodPost, "/api/v1/admin/personas", persona)
	created := logged3563(t, c, "persona", name)
	if len(created) != 1 || created[0]["action"] != "create" {
		t.Fatalf("a persona made is recorded as %v", created)
	}
	for _, field := range []string{"display_name", "roles", "tools_allow"} {
		if raw, _ := json.Marshal(created[0]["fields"]); !strings.Contains(string(raw), `"`+field+`"`) {
			t.Errorf("a persona made with a %s is recorded as %s", field, raw)
		}
	}
	persona["description"] = secret
	saved3563(t, c, http.MethodPut, path, persona)
	expect3563(t, c, since, "persona", name, "update", "description")
	saved3563(t, c, http.MethodDelete, path, nil)
	if e := logged3563(t, c, "persona", name); len(e) != 3 || e[0]["action"] != "delete" || asString(e[0]["changed_by"]) == "" {
		t.Errorf("a persona removed is recorded as %v", e)
	}
	absent3563(t, c, since, secret)
}

// TestIssue3563_ASettingsSectionsChangesAreRecordedByFieldName: a section of
// Settings saved is an entry naming what changed in it, the mail server's
// password among them. A section cannot be deleted.
func TestIssue3563_ASettingsSectionsChangesAreRecordedByFieldName(t *testing.T) {
	c := connect(t)
	since := clock3253(t)
	const path = "/api/v1/admin/settings/smtp"
	restore := smtpOff2906(t, c)
	_, current := c.rest(http.MethodGet, path, http.NoBody)
	body := map[string]any{}
	for _, k := range []string{"enabled", "host", "port", "username", "from", "from_name", "tls_mode"} {
		body[k] = current[k]
	}
	secret := "mail\"&<" + unique1579() + "/+="
	body["password"], body["from_name"] = secret, "Acceptance "+unique1579()
	saved3563(t, c, http.MethodPut, path, body)
	expect3563(t, c, since, "setting", "smtp", "update", "from_name", "password")
	delete(body, "password")
	saved3563(t, c, http.MethodPut, path, body)
	expect3563(t, c, since, "setting", "smtp", "update")
	restore()

	// A section written through the shared store of the newer sections.
	const hosts = "/api/v1/admin/settings/embed-hosts"
	_, embeds := c.rest(http.MethodGet, hosts, http.NoBody)
	t.Cleanup(func() { _, _ = c.rest(http.MethodPut, hosts, jsonBody(t, map[string]any{"hosts": embeds["hosts"]})) })
	host := "acc-" + unique1579() + ".example.com"
	saved3563(t, c, http.MethodPut, hosts, map[string]any{"hosts": []string{host}})
	section := logged3563(t, c, "setting", "portal_embeds")
	if len(section) == 0 {
		t.Fatal("the embed hosts were saved and the Change Log does not say so")
	}
	if raw, _ := json.Marshal(section[0]["fields"]); string(raw) != `["hosts"]` {
		t.Errorf("the embed hosts changed and the entry names %s", raw)
	}
	absent3563(t, c, since, secret)
	absent3563(t, c, since, host)
	unlogged3563(t, secret)
}

// TestIssue3563_ChannelsAndBotChecksAreSettings: what Settings keeps by name is
// recorded with its deletes.
func TestIssue3563_ChannelsAndBotChecksAreSettings(t *testing.T) {
	c := connect(t)
	since := clock3253(t)
	name := "acc-3563-" + unique1579()
	words := "words-" + unique1579()
	for _, thing := range []struct {
		path, key string
		body      map[string]any
		field     string
		value     any
	}{
		{
			"/api/v1/admin/notification-channels/" + name, "channel/" + name,
			map[string]any{"kind": "email", "recipients": []string{"acc3563@example.com"}},
			"description", words,
		},
		{"/api/v1/admin/bot-checks/" + name, "bot_check/" + name, map[string]any{"difficulty": 12}, "difficulty", 13},
	} {
		t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, thing.path, http.NoBody) })
		saved3563(t, c, http.MethodPut, thing.path, thing.body)
		if e := logged3563(t, c, "setting", thing.key); len(e) != 1 || e[0]["action"] != "create" || asString(e[0]["changed_by"]) == "" {
			t.Fatalf("%s made is recorded as %v", thing.key, e)
		}
		thing.body[thing.field] = thing.value
		saved3563(t, c, http.MethodPut, thing.path, thing.body)
		expect3563(t, c, since, "setting", thing.key, "update", thing.field)
		saved3563(t, c, http.MethodDelete, thing.path, nil)
		if e := logged3563(t, c, "setting", thing.key); len(e) != 3 || e[0]["action"] != "delete" || asString(e[0]["changed_by"]) == "" {
			t.Errorf("%s removed is recorded as %v", thing.key, e)
		}
	}
	absent3563(t, c, since, words)
	absent3563(t, c, since, "acc3563@example.com")
}

// TestIssue3563_TheFilterTakesOnlyItsKinds: a kind the log does not have is
// refused with the ones it has.
func TestIssue3563_TheFilterTakesOnlyItsKinds(t *testing.T) {
	c := connect(t)
	status, out := c.rest(http.MethodGet, "/api/v1/admin/config/changelog?kind=nonsense", http.NoBody)
	if raw, _ := json.Marshal(out); status != http.StatusBadRequest || !strings.Contains(string(raw), "setting, connection, persona") {
		t.Errorf("an unknown kind answers %d %s", status, raw)
	}
}
