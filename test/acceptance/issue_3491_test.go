//go:build integration

package acceptance

import (
	"net/http"
	"testing"
)

// Acceptance for #3491: an example request is checked with the settings before
// they are saved, a connection is checked before it is chosen, and a name that
// is taken is said at once.
//
// Wire forms: try/request takes one JSON object whose request is text, sent
// with its headers and as a body alone; the other routes take a path or a
// query of strings.

func TestIssue3491_AnExampleIsCheckedBeforeTheSourceIsSaved(t *testing.T) {
	const secret = "secret-of-3491"
	c := connect(t)
	name := issue1870Name("acc3491")
	body := `{"id":"evt_3491","kind":"order"}`
	try := func(auth map[string]any, request, source string) map[string]any {
		status, out := c.rest(http.MethodPost, adminWebhooks+"try/request", jsonBody(t, map[string]any{
			"source": source, "request": request, "auth": auth, "config": map[string]any{"event_id_path": "$.id"},
		}))
		if status != http.StatusOK {
			t.Fatalf("checking an example: %d %v", status, out)
		}
		if containsAny(asJSONString(t, out), secret) {
			t.Error("the answer holds the secret")
		}
		return out
	}
	right := map[string]any{"mode": "hmac", "secret": secret, "signature_header": "X-Signature", "prefix": "sha256="}
	signed := "X-Signature: " + issue1870Sign(secret, []byte(body)) + "\n\n" + body
	out := try(right, signed, "")
	stateIs(t, "a signed request", out, "accepted")
	contains(t, "its events", out["events"], "evt_3491")
	out = try(with(right, map[string]any{"prefix": "v1="}), signed, "")
	stateIs(t, "one signed in another way", out, "refused")
	if asMap(out["fits"])["prefix"] != "sha256=" {
		t.Errorf("the settings that fit: %v", out)
	}
	stateIs(t, "the body alone", try(right, body, ""), "refused")

	issue1870Create(t, c, issue1870HMAC(name, secret, nil))
	stateIs(t, "a saved source with its stored secret", try(with(right, map[string]any{"secret": ""}), signed, name), "accepted")
	recorded(t, "webhook_try_request", name, "evt_3491")
	if free := c.got(adminWebhooks + "name-available?name=" + name); free["available"] != false {
		t.Errorf("a name that is taken: %v", free)
	}
	if free := c.got(adminWebhooks + "name-available?name=acc3491-free"); free["available"] != true || free["path"] != "/hooks/acc3491-free" {
		t.Errorf("a free name: %v", free)
	}
}

func TestIssue3491_AConnectionIsCheckedBeforeItIsChosen(t *testing.T) {
	c := connect(t)
	list := rows(t, c.got(adminWebhooks+"connections"), "items")
	if item := itemNamed(list, issue1870Conn); item["can_store"] != true {
		t.Errorf("the connection that keeps events: %v", item)
	}
	if item := itemNamed(list, "acme"); item["can_store"] != false || item["why"] == "" {
		t.Errorf("a connection that only reads: %v", item)
	}
	status, out := c.rest(http.MethodPost, adminWebhooks+"connections/"+issue1870Conn+"/check", http.NoBody)
	if status != http.StatusOK || out["works"] != true {
		t.Errorf("checking the connection: %d %v", status, out)
	}
	if status, _ := c.rest(http.MethodPost, adminWebhooks+"connections/acc3491-none/check", http.NoBody); status != http.StatusNotFound {
		t.Errorf("a connection that is not there: %d", status)
	}
	onlyAdministrators(t, adminWebhooks+"connections", adminWebhooks+"name-available?name=x")
}

func TestIssue3491_ASaveFromAnOldPageIsRefused(t *testing.T) {
	c := connect(t)
	name := issue1870Name("acc3491-version")
	issue1870Create(t, c, issue1870HMAC(name, "secret-of-3491", nil))
	path := adminWebhooks + "sources/" + name
	version, _ := asMap(c.got(path)["source"])["version"].(string)
	body := issue1870HMAC(name, "", map[string]any{"key_path": "$.id"})
	delete(body, "name")
	delete(body, "connection")
	if status, out := c.based(http.MethodPut, path, version, body); status != http.StatusOK {
		t.Fatalf("saving: %d %v", status, out)
	}
	if status, out := c.based(http.MethodPut, path, version, body); status != http.StatusConflict {
		t.Errorf("a save from the old page: %d %v", status, out)
	}
	recorded(t, "webhook_source_update", name, "secret-of-3491")
}
