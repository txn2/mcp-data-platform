package apigateway

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// waitingSecrets answers stored secrets as the store does, refusing one that
// has no value yet, to a call's placeholder and a connection's configuration
// alike.
type waitingSecrets struct {
	mu     sync.Mutex
	values map[string]string
}

func (s *waitingSecrets) read(_ context.Context, name, connection string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.values[name]; v != "" {
		return v, nil
	}
	return "", &secretref.WaitingError{Secret: name, Connection: connection}
}

// Lookup implements secretstore.Source.
func (s *waitingSecrets) Lookup(ctx context.Context, connection, _ string) secretref.Lookup {
	return func(name string) (string, error) { return s.read(ctx, name, connection) }
}

func (s *waitingSecrets) enter(name, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[name] = value
}

// TestNothingIsSentWhileASecretWaits: every way an api request carries a
// stored secret is refused while it has no value, in the one sentence a
// caller reads, with nothing sent to the API or to where it gets its token or
// session; entering the value is all the next call needs (#3199).
func TestNothingIsSentWhileASecretWaits(t *testing.T) {
	ph := "{{secret:ship-key}}"
	login := map[string]any{"auth_mode": "session_login", "session_login_url": "/auth/signin", "session_login_body": `{"token":"` + ph + `"}`, "session_token_source": "body:token", "session_token_header": "X-Session"}
	oauth := map[string]any{"auth_mode": "oauth", "oauth_grant": "client_credentials", "oauth_token_url": "/token", "oauth_client_id": "id", "oauth_client_secret": ph}
	for name, tc := range map[string]struct {
		config map[string]any
		in     InvokeInput
	}{
		"bearer":              {config: map[string]any{"auth_mode": "bearer", "credential": ph}},
		"basic":               {config: map[string]any{"auth_mode": "basic", "username": "u", "password": ph}},
		"fixed header":        {config: map[string]any{"static_headers": map[string]any{"X-Key": ph}}},
		"client_credentials":  {config: oauth},
		"session sign-in":     {config: login},
		"call header":         {in: InvokeInput{Headers: map[string]string{"X-Key": ph}}},
		"call query":          {in: InvokeInput{Query: map[string]any{"key": ph}}},
		"call body object":    {in: InvokeInput{Method: "POST", Body: map[string]any{"key": ph}}},
		"call body JSON text": {in: InvokeInput{Method: "POST", Body: `{"key":"` + ph + `"}`}},
	} {
		t.Run(name, func(t *testing.T) {
			secrets := &waitingSecrets{values: map[string]string{}}
			prev := secretref.SetConnectionSource(secrets.read)
			t.Cleanup(func() { secretref.SetConnectionSource(prev) })
			var mu sync.Mutex
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				paths = append(paths, r.URL.Path)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"access_token":"tok","token":"tok","token_type":"Bearer","expires_in":3600}`))
			}))
			t.Cleanup(srv.Close)
			tk := NewMulti(MultiConfig{})
			tk.SetSecrets(secrets)
			config := map[string]any{"base_url": srv.URL}
			maps.Copy(config, tc.config)
			if u, ok := config["oauth_token_url"].(string); ok {
				config["oauth_token_url"] = srv.URL + u
			}
			if err := tk.AddConnection("shipping", config); err != nil {
				t.Fatal(err)
			}
			in := tc.in
			in.Connection, in.Path = "shipping", "/rates"
			if in.Method == "" {
				in.Method = "GET"
			}
			const want = "shipping was not called: its secret ship-key has no value yet. An administrator enters it under Admin, Secrets."
			for range 2 {
				_, refusal := invokeOut(context.Background(), t, tk, in)
				var got struct {
					Error string `json:"error"`
				}
				if err := json.Unmarshal([]byte(refusal), &got); err != nil || got.Error != want {
					t.Fatalf("the call answered %s, want the error %q", refusal, want)
				}
			}
			if len(paths) != 0 {
				t.Fatalf("while the secret waited, %v were requested", paths)
			}
			secrets.enter("ship-key", "entered-value-1")
			out, refusal := invokeOut(context.Background(), t, tk, in)
			if refusal != "" || out.Status != http.StatusOK {
				t.Fatalf("the call after the value was entered answered %d %q %v", out.Status, refusal, out.Error)
			}
			if paths[len(paths)-1] != "/rates" {
				t.Errorf("the API was not called: %v", paths)
			}
		})
	}
}
