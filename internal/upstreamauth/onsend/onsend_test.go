package onsend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// upstream answers with the path and the header X-Sub it was sent.
func upstream(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.EscapedPath()+" "+r.Header.Get("X-Sub"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func filled(with string) Fill {
	return func(_ context.Context, value string) (string, error) {
		return strings.ReplaceAll(value, "{{secret:one}}", with), nil
	}
}

// sent is what the upstream was sent through rt, and the request as the caller
// still has it.
func sent(t *testing.T, rt http.RoundTripper, url, header string) (string, *http.Request, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader("{}"))
	require.NoError(t, err)
	if header != "" {
		req.Header.Set("X-Sub", header)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return "", req, fmt.Errorf("sending the request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(got), req, nil
}

func TestPath(t *testing.T) {
	base := upstream(t)
	got, req, err := sent(t, Path(http.DefaultTransport, "api", "/T1/{{secret:one}}/", filled("two")), base+"/hooks/", "")
	require.NoError(t, err)
	assert.Equal(t, "/hooks/T1/two ", got)
	assert.Equal(t, "/hooks/", req.URL.Path, "the caller's request is not changed")

	_, _, err = sent(t, Path(http.DefaultTransport, "api", "{{secret:one}}", filled("has space")), base, "")
	require.ErrorContains(t, err, "api: the stored secret path_secret names")
	assert.NotContains(t, err.Error(), "has space")

	require.NoError(t, CheckPath("api", "T1/B2"))
	for _, bad := range []string{"a?b", "a#b", "a b", "a\nb"} {
		require.ErrorContains(t, CheckPath("api", bad), "api: path_secret must be path segments", bad)
	}
}

func TestHeaders(t *testing.T) {
	base := upstream(t)
	fixed := map[string]string{"X-Sub": "{{secret:one}}", "X-Plain": "as it is"}
	got, req, err := sent(t, Headers(http.DefaultTransport, fixed, filled("key")), base+"/a", "{{secret:one}}")
	require.NoError(t, err)
	assert.Equal(t, "/a key", got)
	assert.Equal(t, "{{secret:one}}", req.Header.Get("X-Sub"), "the caller's request is not changed")

	got, _, err = sent(t, Headers(http.DefaultTransport, fixed, filled("key")), base+"/a", "literal")
	require.NoError(t, err)
	assert.Equal(t, "/a literal", got)
	assert.Equal(t, http.DefaultTransport, Headers(http.DefaultTransport, map[string]string{"X-Plain": "as it is"}, filled("key")), "nothing to fill takes no step")
}

type closing struct {
	io.Reader
	closed bool
}

func (c *closing) Close() error { c.closed = true; return nil }

// TestARequestThatIsNotSent: nothing reaches the upstream, and the body is
// closed, as every round trip has to.
func TestARequestThatIsNotSent(t *testing.T) {
	gone := errors.New("no such secret")
	no := func(context.Context, string) (string, error) { return "", gone }
	for name, rt := range map[string]http.RoundTripper{
		"path": Path(nil, "api", "{{secret:one}}", no), "headers": Headers(nil, map[string]string{"X-Sub": "{{secret:one}}"}, no),
	} {
		body := &closing{Reader: strings.NewReader("{}")}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://h.example.com/", body)
		require.NoError(t, err)
		req.Header.Set("X-Sub", "{{secret:one}}")
		_, err = rt.RoundTrip(req) //nolint:bodyclose // there is no answer
		require.ErrorIs(t, err, gone, name)
		assert.True(t, body.closed, name)
	}
}
