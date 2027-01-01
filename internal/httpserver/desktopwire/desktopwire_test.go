package desktopwire

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
)

// The two pages of the app answer everybody and are framed by nobody. The rest
// of the portal is not touched.
func TestThePagesCannotBeFramed(t *testing.T) {
	mux := http.NewServeMux()
	MountPages(mux, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("page")) }))
	for path, want := range map[string]int{"/portal/desktop": 200, "/portal/desktop/sign-in": 200, "/portal/desktops": 404, "/portal/": 404} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		assert.Equal(t, want, w.Code, path)
		if want == http.StatusOK {
			assert.Equal(t, "DENY", w.Header().Get("X-Frame-Options"))
			assert.Equal(t, "frame-ancestors 'none'", w.Header().Get("Content-Security-Policy"))
		}
	}
}

// Without a browser sign-in there is nothing to sign in to: the portal's own
// routes stay as they are and none is added.
func TestWithoutABrowserSignIn(t *testing.T) {
	d := New(nil, nil)
	next := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }
	for name, h := range map[string]http.HandlerFunc{"callback": d.Callback(next), "logout": d.Logout(next)} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))
		assert.Equal(t, http.StatusTeapot, w.Code, name)
	}
	mux := http.NewServeMux()
	d.MountSignIn(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/portal/auth/desktop/renew", http.NoBody))
	assert.Equal(t, http.StatusNotFound, w.Code)
	var none *Desktop
	none.MountDevices(mux, nil, nil, nil)
}

func TestTooManyRequests(t *testing.T) {
	clients, err := ratelimit.NewResolver(nil)
	require.NoError(t, err)
	d := &Desktop{limiter: ratelimit.NewHTTPLimiter(60, 2, clients)}
	h := d.limited(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	ask := func(from string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/portal/auth/desktop/session", http.NoBody)
		r.RemoteAddr = from
		h(w, r)
		return w
	}
	for range 2 {
		assert.Equal(t, http.StatusNoContent, ask("192.0.2.1:1000").Code)
	}
	w := ask("192.0.2.1:2000")
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.NotEmpty(t, w.Header().Get("Retry-After"))
	assert.Equal(t, http.StatusNoContent, ask("192.0.2.2:1000").Code)
}

func TestAddressesWithoutARecordOfPeople(t *testing.T) {
	assert.Equal(t, []string{"ana@example.com"}, addresses(nil)("ana@example.com"))
}
