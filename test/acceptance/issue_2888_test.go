//go:build integration

package acceptance

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Issue #2888: a person the people resolver gives no roles lists no tools.
// A person an administrator set to No access is refused at the MCP endpoint,
// initialize included, with 403 and no sign-in challenge, through a key bound
// to them as through their own token, until it is cleared; an assigned person
// signing in with an address the identity provider has not verified lists no
// tool only the assigned persona allows.
//
// Wire forms: initialize and tools/list are JSON-RPC requests with no
// parameters a criterion varies; the admin REST bodies are JSON objects: an
// API key with name and user_email, a person with email and personas, an
// array of strings. No access carries no body. No parameter touched admits a
// second form.

// initialize2888 posts an MCP initialize as credential and returns the status,
// the WWW-Authenticate header and the body.
func initialize2888(t *testing.T, credential string) (int, string, string) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"acceptance-2888","version":"1"}}}`
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, baseURL(), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+credential)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", baseURL(), err)
	}
	defer resp.Body.Close() //nolint:errcheck // test
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, resp.Header.Get("WWW-Authenticate"), string(raw)
}

// toolNames2888 opens a session as credential and lists its tools, calling
// nothing else: a caller with no persona may call no tool.
func toolNames2888(t *testing.T, credential string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sessionTimeout)
	defer cancel()
	hc := &http.Client{Transport: authRoundTripper{key: credential, base: http.DefaultTransport}}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "acceptance-2888", Version: "1"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: baseURL(), HTTPClient: hc}, nil)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	defer session.Close() //nolint:errcheck // test
	res, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// TestIssue2888_NoAccessIsRefusedAtTheDoorUntilCleared: a key bound to a
// person lists tools; once No access is set its initialize, and the person's
// own token's, are refused 403 with no challenge naming No access; once
// cleared the key lists tools again.
func TestIssue2888_NoAccessIsRefusedAtTheDoorUntilCleared(t *testing.T) {
	o := newOrg2882(t)
	p := o.kcPerson2269("2888door", true, o.salesRole)
	s := signIn2290(t, p.email)
	awaitPersona2269(t, s, o.sales)
	awaitSignInRecorded(t, p.email)

	name := "acc2888-bound-" + o.stamp
	status, key := o.admin.rest(http.MethodPost, "/api/v1/admin/auth/keys", jsonBody(t, map[string]any{"name": name, "user_email": p.email}))
	if status != http.StatusCreated {
		t.Fatalf("issuing a key for %s: %d %v", p.email, status, key)
	}
	t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/auth/keys/"+name, http.NoBody) })
	bound := fmt.Sprint(key["key"])
	o.holding(bound, o.sales)
	if names := toolNames2888(t, bound); len(names) == 0 {
		t.Fatal("the bound key lists no tools before No access")
	}

	if status, out := o.admin.rest(http.MethodPut, p.path("/no-access"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("setting No access: %d %v", status, out)
	}
	t.Cleanup(func() { o.admin.rest(http.MethodDelete, p.path("/no-access"), http.NoBody) })
	for label, credential := range map[string]string{"the bound key": bound, "the person's token": s.idToken} {
		waitFor(t, label+"'s initialize refused under No access", func() (bool, string) {
			code, challenge, body := initialize2888(t, credential)
			return code == http.StatusForbidden && challenge == "" && strings.Contains(body, "No access"),
				fmt.Sprintf("%d challenge=%q %s", code, challenge, firstRunes(body, 200))
		})
	}

	if status, out := o.admin.rest(http.MethodDelete, p.path("/no-access"), http.NoBody); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("clearing No access: %d %v", status, out)
	}
	waitFor(t, "the bound key's initialize answered once No access is cleared", func() (bool, string) {
		code, _, body := initialize2888(t, bound)
		return code == http.StatusOK, fmt.Sprintf("%d %s", code, firstRunes(body, 200))
	})
	if names := toolNames2888(t, bound); len(names) == 0 {
		t.Error("the bound key lists no tools after No access is cleared")
	}
}

// TestIssue2888_AnUnverifiedAssignedAddressListsNoAssignedTools: a person an
// administrator assigned a persona before they signed in, signing in with an
// address their identity provider has not verified, lists what their identity
// provider roles give and nothing only the assigned persona allows (#3561).
func TestIssue2888_AnUnverifiedAssignedAddressListsNoAssignedTools(t *testing.T) {
	o := newOrg2882(t)
	email := fmt.Sprintf("acc-2888-unverified-%s@example.org", o.stamp)
	if status, out := o.admin.rest(http.MethodPost, "/api/v1/admin/people", jsonBody(t, map[string]any{"email": email, "personas": []string{o.csr}})); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("adding %s with a persona: %d %v", email, status, out)
	}
	t.Cleanup(func() { o.admin.rest(http.MethodDelete, "/api/v1/admin/users/"+email, http.NoBody) })
	kcUser2883(t, email, false, kcRoles2883(t, o.salesRole))
	token := issue1759SignIn(t, email, issue2290Password)
	names := toolNames2888(t, token)
	if !slices.Contains(names, onlySales3561) || slices.Contains(names, onlyCSR3561) {
		t.Errorf("an unverified assigned address lists %v; want its roles' %s and not the assigned persona's %s", names, onlySales3561, onlyCSR3561)
	}
}
