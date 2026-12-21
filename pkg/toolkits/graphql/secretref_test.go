package graphql

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// A graphql connection whose own configuration names stored secrets sends
// their values, read as each request is sent, and an answer that carries one
// reaches the caller redacted (#2066).
func TestConnectionConfigSecretsAreSentAndRedacted(t *testing.T) {
	values := map[string]string{"gq-token": "gq-token-value-1", "gq-tenant": "tenant-value-1"}
	prev := secretref.SetConnectionSource(func(_ context.Context, name, connection string) (string, error) {
		if connection != "gql" {
			return "", fmt.Errorf("secret %q may not be used by connection %q", name, connection)
		}
		return values[name], nil
	})
	t.Cleanup(func() { secretref.SetConnectionSource(prev) })

	u := newUpstream(t)
	u.respond = answer(`{"data":{"dataset":{"urn":"leaked gq-token-value-1"}}}`)
	tk := newToolkit(t, u, "flat", map[string]any{
		"auth_mode":      "bearer",
		"credential":     "{{secret:gq-token}}",
		"static_headers": map[string]any{"x-tenant": "{{secret:gq-tenant}}"},
	})
	out := callQuery(t, tk, QueryInput{Connection: "gql", Query: `{ dataset(urn:"x") { urn } }`})
	headers := u.lastHeaders()
	if got := headers.Get("Authorization"); got != "Bearer gq-token-value-1" {
		t.Errorf("Authorization = %q", got)
	}
	if got := headers.Get("x-tenant"); got != "tenant-value-1" {
		t.Errorf("x-tenant = %q", got)
	}
	text, _ := json.Marshal(out)
	if strings.Contains(string(text), "gq-token-value-1") || !strings.Contains(string(text), secretref.Redaction("gq-token")) {
		t.Errorf("the answer was not redacted: %s", text)
	}
}

// Nothing is sent to a graphql endpoint, or to where its token or session
// comes from, while a secret its connection names has no value; the caller is
// told which one, whether or not its schema was ever read, and the next call
// after it is entered goes through (#3199).
func TestNothingIsSentWhileASecretWaits(t *testing.T) {
	const ph = "{{secret:gq-token}}"
	for name, tc := range map[string]struct {
		fixture string
		config  map[string]any
	}{
		"bearer":        {"flat", map[string]any{"auth_mode": "bearer", "credential": ph}},
		"fixed header":  {"flat", map[string]any{"static_headers": map[string]any{"x-tenant": ph}}},
		"schema unread": {"", map[string]any{"auth_mode": "bearer", "credential": ph}},
		"session sign-in": {"flat", map[string]any{
			"auth_mode": "session_login", "session_login_url": "/auth/signin", "session_login_body": `{"token":"` + ph + `"}`,
			"session_token_source": "body:data.token", "session_token_header": "X-Session",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			var value atomic.Pointer[string]
			prev := secretref.SetConnectionSource(func(_ context.Context, secret, connection string) (string, error) {
				if v := value.Load(); v != nil {
					return *v, nil
				}
				return "", &secretref.WaitingError{Secret: secret, Connection: connection}
			})
			t.Cleanup(func() { secretref.SetConnectionSource(prev) })
			u := newUpstream(t)
			u.introspection = flatIntrospectionResult
			u.respond = answer(`{"data":{"token":"tok","dataset":{"urn":"x"}}}`)
			tk := NewMulti(MultiConfig{})
			config := map[string]any{"endpoint_url": u.server.URL}
			maps.Copy(config, tc.config)
			if err := tk.AddConnection("gql", config); err != nil {
				t.Fatal(err)
			}
			if tc.fixture != "" {
				if err := tk.SetSchema(context.Background(), "gql", fixtureSDL(t, tc.fixture)); err != nil {
					t.Fatal(err)
				}
			}
			in := QueryInput{Connection: "gql", Query: `{ dataset(urn:"x") { urn } }`}
			const want = "gql was not called: its secret gq-token has no value yet. An administrator enters it under Admin, Secrets."
			for range 2 {
				if got := refuseQuery(t, tk, in); !strings.Contains(got, want) {
					t.Fatalf("the query answered %q, want %q", got, want)
				}
			}
			u.mu.Lock()
			sent := len(u.requests)
			u.mu.Unlock()
			if sent != 0 {
				t.Fatalf("%d requests were sent while the secret waited", sent)
			}
			entered := "gq-token-value-1"
			value.Store(&entered)
			if tc.fixture == "" {
				// What entering the value does: the connection is put into
				// service again, which reads its schema.
				if err := tk.UpdateConnection("gql", config); err != nil {
					t.Fatal(err)
				}
			}
			callQuery(t, tk, in)
		})
	}
}
