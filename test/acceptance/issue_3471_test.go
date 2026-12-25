//go:build integration

package acceptance

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Acceptance for #3471: a session sign-in is tried and says where its token is
// without showing it, a stored secret signs a request, and a key file is read
// before it is saved.
//
// Wire forms: try-sign-in and read-file take one JSON object;
// api_invoke_endpoint.body is sent as an object and as a string of JSON.

func TestIssue3471_ASessionSignInIsTried(t *testing.T) {
	const token = "the-session-token-of-3471"
	signIn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"credentials":{"token":"`+token+`"},"expires":3600}`)
	}))
	t.Cleanup(signIn.Close)
	c := connect(t)
	name := "acc3471-" + unique1579()
	status, out := c.rest(http.MethodPost, adminInstances+"try-sign-in", jsonBody(t, map[string]any{"kind": "api", "name": name, "config": map[string]any{
		"base_url": issue1592FixtureURL, "auth_mode": "session_login", "session_login_url": signIn.URL, "session_login_method": "POST",
		"session_login_body": `{"user":"acc"}`, "connect_timeout": "5s", "call_timeout": "10s",
	}}))
	if status != http.StatusOK {
		t.Fatalf("trying the sign-in: %d %v", status, out)
	}
	stateIs(t, "the sign-in", out, "works")
	contains(t, "it", out, "body:credentials.token", "body:expires", "3600")
	if containsAny(asJSONString(t, out), token) {
		t.Error("the answer shows the token")
	}
	c.notStored("api", name)
}

// signed3471 is a service that keeps the signature and the body it was sent.
type signed3471 struct {
	mu   sync.Mutex
	sent []http.Header
	body [][]byte
}

func (s *signed3471) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.sent, s.body = append(s.sent, r.Header.Clone()), append(s.body, raw)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

func TestIssue3471_AStoredSecretSignsARequest(t *testing.T) {
	service := &signed3471{}
	server := httptest.NewServer(service)
	t.Cleanup(server.Close)
	c := connect(t)
	name := "acc3471-signed-" + unique1579()
	stored, secret := secret2051(t, c, []string{}, name)
	path := adminInstances + "api/" + name
	t.Cleanup(func() { c.rest(http.MethodDelete, path, http.NoBody) })
	status, out := c.rest(http.MethodPut, path, jsonBody(t, map[string]any{"config": map[string]any{
		"base_url": server.URL, "auth_mode": "hmac", "credential": "{{secret:" + stored + "}}",
		"hmac_signature_header": "X-Signature", "connect_timeout": "5s", "call_timeout": "10s",
	}}))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("saving the connection: %d %v", status, out)
	}
	for form, body := range bodyForms(t, map[string]any{"id": "7"}) {
		c.call("api_invoke_endpoint", map[string]any{"connection": name, "method": "POST", "path": "/orders", "body": body, "purpose": "Acceptance #3471: a request signed with a stored secret, " + form + "."})
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if len(service.sent) != 2 {
		t.Fatalf("the service was asked %d times", len(service.sent))
	}
	for i, header := range service.sent {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(service.body[i])
		if got := header.Get("X-Signature"); got == "" || !containsAny(got, hex.EncodeToString(mac.Sum(nil))) {
			t.Errorf("request %d is signed %q, which is not the stored secret's signature", i, got)
		}
	}
}

func TestIssue3471_AFileIsReadBeforeItIsSaved(t *testing.T) {
	c := connect(t)
	read := func(kind, text string) map[string]any {
		status, out := c.rest(http.MethodPost, adminInstances+"read-file", jsonBody(t, map[string]any{"kind": kind, "text": text}))
		if status != http.StatusOK {
			t.Fatalf("reading a file: %d %v", status, out)
		}
		return out
	}
	if out := read("certificate", issue2247CA(t)); out["ok"] != true || out["not_after"] == nil {
		t.Errorf("a certificate: %v", out)
	}
	if out := read("certificate", "no certificate"); out["ok"] != false || out["reason"] == "" {
		t.Errorf("a file that is none: %v", out)
	}
}
