package siteaddr

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHost(t *testing.T) {
	for host, want := range map[string]string{
		"API.Example.com":        "api.example.com",
		" api.example.com. ":     "api.example.com",
		"bücher.example.com":     "xn--bcher-kva.example.com",
		"BÜCHER.example.com":     "xn--bcher-kva.example.com",
		"api\u3002example.com":   "api.example.com",
		"::1":                    "::1",
		"FE80::1":                "fe80::1",
		"not a host \u00fc name": "not a host \u00fc name",
	} {
		assert.Equal(t, want, Host(host), host)
	}
	// Letters that Unicode folds into an ASCII one are another host.
	for _, other := range []string{"ap\u0130.example.com", "ap\u0131.example.com"} {
		assert.NotEqual(t, Host("api.example.com"), Host(other), other)
	}
}

func TestCovers(t *testing.T) {
	site := func(at string) Site {
		u, err := url.Parse(at)
		require.NoError(t, err)
		return Of(u)
	}
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"https://a.example.com/v1", "https://A.example.com:443/v2", true},
		{"http://a.example.com", "https://a.example.com", true},
		{"http://a.example.com:8080", "https://a.example.com:8080", true},
		{"http://a.example.com:8080", "https://a.example.com", false},
		{"https://a.example.com", "http://a.example.com", false},
		{"https://a.example.com", "https://b.example.com", false},
		{"https://a.example.com", "https://a.example.com:8443", false},
		{"http://api.example.com", "https://ap\u0130.example.com", false},
	} {
		assert.Equal(t, tc.want, site(tc.from).Covers(site(tc.to)), "%s to %s", tc.from, tc.to)
	}
	assert.Equal(t, "https://[::1]:443", site("https://[::1]/x").String())
}
