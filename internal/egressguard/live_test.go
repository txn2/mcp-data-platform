package egressguard

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// get sends a GET to url through c, closing any body.
func get(t *testing.T, c *http.Client, url string) error {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("get: %w", err)
	}
	_ = resp.Body.Close()
	return nil
}

// Live admits a loopback address only while its range is listed, and reads
// the list at each request.
func TestLive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) }))
	defer srv.Close()
	ranges := []string{}
	c := &http.Client{Transport: Live(func() []string { return ranges }, "sites.identity.allow_private_cidrs")}
	require.Error(t, get(t, c, srv.URL), "a loopback address is refused unless its range is listed")
	ranges = []string{"127.0.0.0/8"}
	require.NoError(t, get(t, c, srv.URL))
	require.NoError(t, get(t, c, srv.URL), "the same ranges reuse the guard")
	ranges = []string{"not-a-range"}
	assert.ErrorContains(t, get(t, c, srv.URL), "sites.identity.allow_private_cidrs")
	assert.Error(t, get(t, &http.Client{Transport: Live(nil, "x")}, srv.URL), "no ranges admits no private address")
}
