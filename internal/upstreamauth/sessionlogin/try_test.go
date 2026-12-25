package sessionlogin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answering is a system that answers every sign-in with body.
func answering(t *testing.T, header map[string]string, body string) []Place {
	t.Helper()
	places, err := trying(t, header, body)
	require.NoError(t, err)
	return places
}

func trying(t *testing.T, header map[string]string, body string) ([]Place, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for k, v := range header {
			w.Header().Set(k, v)
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return Try(t.Context(), sessionConfig(t, srv.URL, map[string]any{"session_logout_url": ""}), "apigateway", http.DefaultTransport)
}

// A tried sign-in shows where the values are and never a text, which may be
// the token, and signs out what it signed in.
func TestTry(t *testing.T) {
	u, srv := newSessionUpstream(t)
	places, err := Try(t.Context(), sessionConfig(t, srv.URL, nil), "apigateway", http.DefaultTransport)
	require.NoError(t, err)
	assert.Equal(t, []Place{
		{Source: "body:credentials.site.contentUrl", Kind: "text", Length: 4},
		{Source: "body:credentials.site.id", Kind: "text", Length: 6},
		{Source: "body:credentials.token", Kind: "text", Length: 5},
	}, places)
	assert.Equal(t, []string{"tok-1"}, u.signOuts)

	u.refuse = true
	_, err = Try(t.Context(), sessionConfig(t, srv.URL, nil), "apigateway", http.DefaultTransport)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), u.secret)
}

func TestTry_WhatAnAnswerHolds(t *testing.T) {
	assert.Equal(t, []Place{
		{Source: "header:X-Session", Kind: "text", Length: 6},
		{Source: "body:expires", Kind: "number", Value: "3600"},
		{Source: "body:ok", Kind: "yes_no", Value: "true"},
		{Source: "body:roles.0", Kind: "text", Length: 3},
	}, answering(t, map[string]string{"X-Session": "abcdef", "Cache-Control": "no-store"}, `{"ok":true,"expires":3600,"roles":["für"],"none":null,"empty":""}`))

	deep := strings.Repeat(`{"a":`, maxPlaceDepth+2) + `"x"` + strings.Repeat("}", maxPlaceDepth+2)
	assert.Empty(t, answering(t, nil, deep), "nobody looks for a token that deep")
	many := `[` + strings.TrimSuffix(strings.Repeat(`"x",`, maxPlaces+50), ",") + `]`
	assert.Len(t, answering(t, nil, many), maxPlaces)
	assert.Len(t, answering(t, map[string]string{"X-Session": "abcdef"}, "<ok/>"), 1, "the token can be in a header")
	_, err := trying(t, nil, "<token>abc</token>")
	require.ErrorContains(t, err, "not with JSON")
	assert.NotContains(t, err.Error(), "abc")
}
