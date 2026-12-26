package connsave

import (
	"maps"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/connkeys"
	"github.com/txn2/mcp-data-platform/internal/connserved"
)

// What another place is, by the settings of each kind (#3470).
func TestWhatAnotherPlaceIs(t *testing.T) {
	api := map[string]any{"base_url": "https://api.example.com/v1", "additional_hosts": []any{"files.example.com"}, "oauth_token_url": "https://id.example.com/token", "session_login_url": "/login"}
	graphql := map[string]any{"endpoint_url": "http://api.example.com:8080/graphql"}
	mcp := map[string]any{"endpoint": "http://chat.example.com/mcp", "oauth": map[string]any{"token_url": "https://id.example.com/token"}}
	trino := map[string]any{"host": "trino.example.com", "port": float64(443), "ssl": true}
	s3 := map[string]any{"region": "us-east-1", "endpoint": "https://files.example.com"}
	appdb := map[string]any{"host": "db.example.com", "database": "shop", "sslmode": "require", "test_connection": "probe"}
	bare := map[string]any{"host": "trino.example.com"}
	for name, tc := range map[string]struct {
		kind   string
		before map[string]any
		change map[string]any // nil takes a setting away
		moved  []string
	}{
		"nothing":                    {"api", api, nil, nil},
		"another path":               {"api", api, map[string]any{"base_url": "https://api.example.com/v2"}, nil},
		"the same host, written out": {"api", api, map[string]any{"base_url": "https://API.example.com.:443"}, nil},
		"another host":               {"api", api, map[string]any{"base_url": "https://api.other.example/v1"}, []string{"base_url", "session_login_url"}},
		"a letter that looks alike":  {"api", api, map[string]any{"base_url": "https://ap\u0130.example.com/v1"}, []string{"base_url", "session_login_url"}},
		"another port":               {"api", api, map[string]any{"base_url": "https://api.example.com:8443/v1"}, []string{"base_url", "session_login_url"}},
		"no longer https":            {"api", api, map[string]any{"base_url": "http://api.example.com/v1"}, []string{"base_url", "session_login_url"}},
		"one that does not parse":    {"api", api, map[string]any{"base_url": "https://a b/"}, []string{"base_url", "session_login_url"}},
		"one more host":              {"api", api, map[string]any{"additional_hosts": []any{"files.example.com", "b.example.com"}}, []string{"additional_hosts"}},
		"one more that looks alike":  {"api", api, map[string]any{"additional_hosts": []any{"files.example.com", "f\u0130les.example.com"}}, []string{"additional_hosts"}},
		"one host less":              {"api", api, map[string]any{"additional_hosts": nil}, nil},
		"another token address":      {"api", api, map[string]any{"oauth_token_url": "https://id.other.example/token"}, []string{"oauth_token_url"}},
		"no token address":           {"api", api, map[string]any{"oauth_token_url": nil}, nil},
		"another sign-in page":       {"api", api, map[string]any{"oauth_authorization_url": "https://id.other.example/a"}, nil},
		"a sign-in elsewhere":        {"api", api, map[string]any{"session_login_url": "https://id.example.com/login"}, []string{"session_login_url"}},
		"a sign-out where was none":  {"api", api, map[string]any{"session_logout_url": "https://id.example.com/out"}, []string{"session_logout_url"}},
		"another end of a sign-in":   {"api", api, map[string]any{"session_login_url": "auth/signin"}, nil},
		"an end alone":               {"api", api, map[string]any{"base_url": "/v1"}, []string{"base_url", "session_login_url"}},
		"another CA":                 {"api", api, map[string]any{"tls_ca_bundle_pem": "pem"}, []string{"tls_ca_bundle_pem"}},
		"a key the kind ignores":     {"api", api, map[string]any{"host": "other.example"}, nil},

		"https at the same port":  {"graphql", graphql, map[string]any{"endpoint_url": "https://api.example.com:8080/graphql"}, nil},
		"https at the usual port": {"mcp", mcp, map[string]any{"endpoint": "https://chat.example.com/mcp"}, nil},
		"https at another port":   {"graphql", graphql, map[string]any{"endpoint_url": "https://api.example.com/graphql"}, []string{"endpoint_url"}},
		"another nested address":  {"mcp", mcp, map[string]any{"oauth": map[string]any{"token_url": "https://id.other.example/token"}}, []string{"oauth_token_url"}},

		"another Trino port":     {"trino", trino, map[string]any{"port": float64(8443)}, []string{"port"}},
		"the port as text":       {"trino", trino, map[string]any{"port": "443"}, nil},
		"a Trino host alike":     {"trino", trino, map[string]any{"host": "tr\u0130no.example.com"}, []string{"host"}},
		"no TLS":                 {"trino", trino, map[string]any{"ssl": false}, []string{"ssl"}},
		"TLS":                    {"trino", bare, map[string]any{"ssl": true}, nil},
		"certificate not looked": {"trino", trino, map[string]any{"ssl_verify": false}, []string{"ssl_verify"}},
		"another user":           {"trino", trino, map[string]any{"user": "dana"}, nil},

		"a file store at Amazon":   {"s3", s3, map[string]any{"endpoint": nil}, []string{"endpoint"}},
		"a page for the browsers":  {"s3", s3, map[string]any{"public_endpoint": "https://cdn.example.com"}, nil},
		"a file store without TLS": {"s3", s3, map[string]any{"disable_ssl": true}, []string{"disable_ssl"}},

		"the usual port":     {"appdb", appdb, map[string]any{"port": float64(5432)}, nil},
		"another port there": {"appdb", appdb, map[string]any{"port": float64(6432)}, []string{"port"}},
		"less TLS":           {"appdb", appdb, map[string]any{"sslmode": "disable"}, []string{"sslmode"}},
		"more TLS":           {"appdb", appdb, map[string]any{"sslmode": "verify-full"}, nil},
		"tests elsewhere":    {"appdb", appdb, map[string]any{"test_connection": "other"}, nil},
	} {
		now := maps.Clone(tc.before)
		for key, v := range tc.change {
			if v == nil {
				delete(now, key)
			} else {
				now[key] = v
			}
		}
		if tc.moved == nil {
			tc.moved = []string{}
		}
		assert.Equal(t, tc.moved, elsewhere(tc.kind, now, tc.before), name)
	}
}

// A setting that sounds like an address or its protection is either a place or
// said here to be none, so that a new one is decided on.
func TestEverySettingOfAnAddressIsDecidedOn(t *testing.T) {
	sounds := regexp.MustCompile(`url|host|port|endpoint|ssl|tls|server|proxy|address|_ca_`)
	noPlace := map[string]bool{
		"oauth_authorization_url": true, "public_endpoint": true, "oauth_endpoint_auth_style": true, "oauth_registration_details": true,
		"mtls_client_cert_pem": true, "mtls_client_key_pem": true, // what is sent, not where to
	}
	for kind := range connserved.Kinds {
		for _, key := range connkeys.Known(kind) {
			if _, place := places[key]; sounds.MatchString(key) && !place && !noPlace[key] {
				t.Errorf("%s of %s: add it to places, or to noPlace here with the reason in places.go", key, kind)
			}
		}
	}
}
