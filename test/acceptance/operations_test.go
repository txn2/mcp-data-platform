//go:build integration

package acceptance

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// based is rest with the version a page was opened with, as the portal sends
// it.
func (c *client) based(method, path, version string, body any) (int, map[string]any) {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.ctx, method, c.base+path, jsonBody(c.t, body))
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	if version != "" {
		req.Header.Set("If-Match", `"`+version+`"`)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out) //nolint:errcheck // an empty answer leaves out nil
	return res.StatusCode, out
}

// got is a route's answer, which must be 200.
func (c *client) got(path string) map[string]any {
	c.t.Helper()
	status, out := c.rest(http.MethodGet, path, http.NoBody)
	if status != http.StatusOK {
		c.t.Fatalf("GET %s: %d %v", path, status, out)
	}
	return out
}

// restOnly is a person who opens no agent session, whose persona may not call
// the tools a session begins with.
func restOnly(t *testing.T, base, key string) *client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), sessionTimeout)
	t.Cleanup(cancel)
	return &client{t: t, ctx: ctx, base: base, apiKey: key}
}

// rows is the list under a key of an answer.
func rows(t *testing.T, out map[string]any, key string) []map[string]any {
	t.Helper()
	list, ok := out[key].([]any)
	if !ok {
		t.Fatalf("the answer has no list %q: %v", key, out)
	}
	items := make([]map[string]any, 0, len(list))
	for _, one := range list {
		item, _ := one.(map[string]any)
		items = append(items, item)
	}
	return items
}

// onlyAdministrators asks for each address as an analyst and with no sign-in.
func onlyAdministrators(t *testing.T, paths ...string) {
	t.Helper()
	analyst := connectAs(t, devAnalystKey)
	for _, path := range paths {
		if status, out := analyst.rest(http.MethodGet, path, http.NoBody); status != http.StatusForbidden && status != http.StatusUnauthorized {
			t.Errorf("an analyst reads %s: %d %v", path, status, out)
		}
	}
}
