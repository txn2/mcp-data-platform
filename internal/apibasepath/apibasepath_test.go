package apibasepath

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// TestServerPath covers each servers[].url shape: a host contributes no
// prefix, a path keeps its leading slash, a relative path gains one.
func TestServerPath(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"": "", "https://api.example.com": "", "https://api.example.com/v1/": "/v1",
		"/v1": "/v1", "/": "", "v1": "/v1", "api/v2": "/api/v2", "://bad": "",
	}
	for raw, want := range cases {
		if got := ServerPath(raw); got != want {
			t.Errorf("ServerPath(%q) = %q, want %q", raw, got, want)
		}
	}
}

// TestServers_Positional proves the result is positional rather
// than filtered: a server that contributes no prefix still occupies its
// index, so index 0 stays servers[0] and a bare-host first server keeps
// contributing nothing even when a later server declares a path.
func TestServers_Positional(t *testing.T) {
	if got := Servers(nil); got != nil {
		t.Errorf("Servers(nil) = %v; want nil", got)
	}
	doc := &openapi3.T{Servers: openapi3.Servers{
		nil,
		{URL: "https://api.example.com"},
		{URL: "://not-a-url"},
		{URL: "https://api.example.com/"},
		{URL: "https://api.example.com/v1"},
	}}
	got := Servers(doc)
	want := []string{"", "", "", "", "/v1"}
	if len(got) != len(want) {
		t.Fatalf("Servers = %v; want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Servers[%d] = %q; want %q", i, got[i], want[i])
		}
	}
}

// TestEffective covers finding #1: when an operator's
// connection.base_url already contains a declared servers[] path
// segment as a suffix, the toolkit must NOT prepend the segment to
// the operation paths or the invoke-time URL join will double it.
// Drives the dedupe rule from a tabulated set of operator inputs.
//
// The multi-server rows are issue #1298: one curated spec shared by
// several connections that speak the identical API. Every connection
// must resolve against the server entry that is its own, not against
// servers[0] alone.
func TestEffective(t *testing.T) {
	cases := []struct {
		name      string
		connURL   string
		specBases []string
		want      string
	}{
		{"no spec servers", "https://api.example.com/v1", nil, ""},
		{"empty spec base", "https://api.example.com/v1", []string{""}, ""},
		{"host-only conn", "https://api.example.com", []string{"/v1"}, "/v1"},
		{"trailing slash on conn", "https://api.example.com/", []string{"/v1"}, "/v1"},
		{"conn already includes spec base", "https://api.example.com/v1", []string{"/v1"}, ""},
		{"conn includes deeper spec base", "https://api.example.com/api/v2", []string{"/api/v2"}, ""},
		{"conn includes spec base as suffix", "https://api.example.com/foo/api/v2", []string{"/api/v2"}, ""},
		{"conn path is unrelated to spec base", "https://api.example.com/legacy", []string{"/v1"}, "/v1"},
		{"unparseable conn falls back to spec base", "://not-a-url", []string{"/v1"}, "/v1"},
		{
			name:      "conn matches first of several servers",
			connURL:   "https://ks.example.gov/adaptor/rest/FeatureServer",
			specBases: []string{"/adaptor/rest/FeatureServer", "/server/rest/Hosted/FeatureServer"},
			want:      "",
		},
		{
			name:      "conn matches a later server",
			connURL:   "https://mo.example.gov/server/rest/Hosted/FeatureServer",
			specBases: []string{"/adaptor/rest/FeatureServer", "/server/rest/Hosted/FeatureServer"},
			want:      "",
		},
		{
			name:      "conn matches no declared server keeps the first",
			connURL:   "https://other.example.gov/mount",
			specBases: []string{"/adaptor/rest/FeatureServer", "/server/rest/Hosted/FeatureServer"},
			want:      "/adaptor/rest/FeatureServer",
		},
		{
			name:      "bare-host first server contributes no prefix",
			connURL:   "https://api.example.com/legacy",
			specBases: []string{"", "/v1"},
			want:      "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Effective(tc.connURL, tc.specBases); got != tc.want {
				t.Errorf("Effective(%q, %v) = %q; want %q",
					tc.connURL, tc.specBases, got, tc.want)
			}
		})
	}
}

// TestJoin proves a base path and an operation path join with
// exactly one "/" whatever slashes each carries (#3013).
func TestJoin(t *testing.T) {
	t.Parallel()
	cases := []struct{ base, raw, want string }{
		{"", "/orders", "/orders"},
		{"/", "/orders", "/orders"},
		{"//", "/orders", "/orders"},
		{"/v2", "/orders", "/v2/orders"},
		{"/v2/", "/orders", "/v2/orders"},
		{"/v2", "orders", "/v2/orders"},
		{"", "orders", "/orders"},
		{"/v2", "/", "/v2/"},
	}
	for _, tc := range cases {
		if got := Join(tc.base, tc.raw); got != tc.want {
			t.Errorf("Join(%q, %q) = %q, want %q", tc.base, tc.raw, got, tc.want)
		}
	}
}

// TestEffective_Root proves a base of "/" contributes no
// prefix, whatever the connection's base_url is.
func TestEffective_Root(t *testing.T) {
	t.Parallel()
	for _, conn := range []string{"https://api.example.com", "https://api.example.com/v1", "://bad"} {
		if got := Effective(conn, []string{"/"}); got != "" {
			t.Errorf("Effective(%q, [/]) = %q, want \"\"", conn, got)
		}
	}
}
