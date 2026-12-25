//go:build integration

package acceptance

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
)

// What the criteria of the connection and webhook pages (#3461 to #3497)
// share.

const (
	adminInstances = "/api/v1/admin/connection-instances/"
	adminWebhooks  = "/api/v1/admin/webhooks/"
	placeholder    = "[REDACTED]"
)

// connected saves a connection and removes it after the test.
func (c *client) connected(kind, prefix string, config map[string]any) (name string) {
	c.t.Helper()
	name = prefix + "-" + unique1579()
	path := adminInstances + kind + "/" + name
	c.t.Cleanup(func() { c.rest(http.MethodDelete, path, http.NoBody) })
	status, out := c.rest(http.MethodPut, path, jsonBody(c.t, map[string]any{"config": config, "description": "Acceptance of the connection pages."}))
	if status != http.StatusOK && status != http.StatusCreated {
		c.t.Fatalf("PUT %s: %d %v", path, status, out)
	}
	return name
}

// tried asks a connection's settings before they are saved.
func (c *client) tried(kind, name string, config map[string]any) map[string]any {
	c.t.Helper()
	status, out := c.rest(http.MethodPost, adminInstances+"check", jsonBody(c.t, map[string]any{"kind": kind, "name": name, "config": config}))
	if status != http.StatusOK {
		c.t.Fatalf("trying a %s connection: %d %v", kind, status, out)
	}
	return out
}

// stateIs checks the state of a try.
func stateIs(t *testing.T, what string, out map[string]any, want string) {
	t.Helper()
	if out["state"] != want {
		t.Errorf("%s: %v, want %s", what, out, want)
	}
}

// notStored checks that a try left no connection behind.
func (c *client) notStored(kind, name string) {
	c.t.Helper()
	if status, _ := c.rest(http.MethodGet, adminInstances+kind+"/"+name, http.NoBody); status != http.StatusNotFound {
		c.t.Errorf("a try of %s/%s stored something: %d", kind, name, status)
	}
}

// recorded waits for an administrator's change in the audit log, and checks
// that hidden is in none of its lines.
func recorded(t *testing.T, tool, value, hidden string) {
	t.Helper()
	db := devDB(t)
	waitFor(t, "an audit entry of "+tool, func() (bool, string) {
		var n int
		err := db.QueryRow(`SELECT count(*) FROM audit_logs WHERE tool_name = $1 AND parameters::text LIKE '%' || $2 || '%' AND COALESCE(user_email, '') <> ''`, tool, value).Scan(&n)
		return err == nil && n > 0, strconv.Itoa(n)
	})
	if hidden == "" {
		return
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM audit_logs WHERE tool_name = $1 AND parameters::text LIKE '%' || $2 || '%'`, tool, hidden).Scan(&n); err != nil || n > 0 {
		t.Errorf("the audit log of %s holds what it must not: %d %v", tool, n, err)
	}
}

// trinoConfig is the dev stack's Trino, as a new connection.
func trinoConfig() map[string]any {
	host, port := os.Getenv("TRINO_HOST"), 9283
	if host == "" {
		host = "localhost"
	}
	if n, err := strconv.Atoi(os.Getenv("TRINO_PORT")); err == nil {
		port = n
	}
	user := os.Getenv("TRINO_USER")
	if user == "" {
		user = "dev"
	}
	return map[string]any{"host": host, "port": port, "user": user, "catalog": "memory", "schema": "default", "ssl": false}
}

// s3Config is the dev stack's object store.
func s3Config() map[string]any {
	port := os.Getenv("DEV_S3_PORT")
	if port == "" {
		port = "9000"
	}
	return map[string]any{
		"endpoint": "http://localhost:" + port, "region": "us-east-1", "access_key_id": "dev-access-key",
		"secret_access_key": "dev-secret-key", "use_path_style": true,
	}
}

// appdbConfig is the dev stack's order system.
func appdbConfig() map[string]any {
	port := 5442
	if n, err := strconv.Atoi(os.Getenv("DEV_PG_TARGET_PORT")); err == nil {
		port = n
	}
	return map[string]any{"host": "localhost", "port": port, "database": "orders", "user": "orders_app", "password": "orders_secret", "sslmode": "disable"}
}

// with is a configuration with some settings changed.
func with(config map[string]any, more map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range config {
		out[k] = v
	}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// itemNamed is the item of a list with a name.
func itemNamed(items []map[string]any, name string) map[string]any {
	for _, i := range items {
		if i["name"] == name {
			return i
		}
	}
	return nil
}

// contains checks an answer's text for words.
func contains(t *testing.T, what string, out any, words ...string) {
	t.Helper()
	text := asJSONString(t, out)
	for _, w := range words {
		if !strings.Contains(text, w) {
			t.Errorf("%s does not say %q: %.600s", what, w, text)
		}
	}
}
