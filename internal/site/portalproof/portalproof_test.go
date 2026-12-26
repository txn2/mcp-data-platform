package portalproof

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var master = []byte("0123456789abcdef0123456789abcdef")

// nothingHere is the rest of a portal: its answer for a path that is not there.
var nothingHere = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "not here", http.StatusNotFound) })

func portOf(t *testing.T, s *httptest.Server) string {
	t.Helper()
	at, err := netip.ParseAddrPort(s.Listener.Addr().String())
	require.NoError(t, err)
	return url.PathEscape(strings.TrimPrefix(at.String(), at.Addr().String()+":"))
}

// Only a process with the same key is this portal: another replica is, and
// another portal is not, though it runs the same code at the same address
// (#3517).
func TestAsk(t *testing.T) {
	asks := New(master)
	for name, tc := range map[string]struct {
		there http.Handler
		want  Outcome
	}{
		"another replica":        {New(master).Middleware(nothingHere), This},
		"another portal":         {New([]byte("the key of somebody else")).Middleware(nothingHere), Another},
		"a portal with no key":   {New(nil).Middleware(nothingHere), Another},
		"a page for every path":  {http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("Welcome")) }), Another},
		"what was asked, again":  {http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.URL.Query().Get("q"))) }), Another},
		"a redirect":             {http.RedirectHandler("https://portal.example.com", http.StatusFound), Another},
		"nothing behind a proxy": {http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }), Silent},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(tc.there)
			defer s.Close()
			got, err := asks.Ask(t.Context(), "http", "127.0.0.1", portOf(t, s), []string{"127.0.0.1"})
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.want == Silent, err != nil, "%v", err)
		})
	}
}

// An address inside the network is asked only when it is the portal's own.
func TestAsk_NotInsideTheNetwork(t *testing.T) {
	asked := false
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer s.Close()
	got, err := New(master).Ask(t.Context(), "http", "127.0.0.1", portOf(t, s), []string{"10.0.0.7", "not an address"})
	assert.Equal(t, Silent, got)
	require.Error(t, err)
	assert.False(t, asked)
}

func TestAsk_NoCertificate(t *testing.T) {
	p := New(master)
	s := httptest.NewUnstartedServer(p.Middleware(nothingHere))
	s.StartTLS()
	defer s.Close()
	got, err := p.Ask(t.Context(), "https", "127.0.0.1", portOf(t, s), []string{"127.0.0.1"})
	assert.Equal(t, NoCertificate, got)
	require.Error(t, err)
}

// What this portal did not ask is answered as if there were nothing here, so
// that nobody learns from it which portal answers.
func TestMiddleware_AnswersOnlyItsOwnQuestions(t *testing.T) {
	p := New(master)
	ask := func(method, host, at, q string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, "http://"+host+at+"?q="+url.QueryEscape(q), http.NoBody)
		w := httptest.NewRecorder()
		p.Middleware(nothingHere).ServeHTTP(w, r)
		return w
	}
	const host = "check.pages.example.net"
	q := p.question(host)
	w := ask(http.MethodGet, host, path, q)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	assert.NotContains(t, w.Body.String(), "example")

	for name, w := range map[string]*httptest.ResponseRecorder{
		"nothing asked":    ask(http.MethodGet, host, path, ""),
		"made up":          ask(http.MethodGet, host, path, "9999999999.bm9uY2U.c2lnbmF0dXJl"),
		"for another host": ask(http.MethodGet, "www.example.com", path, q),
		"changed":          ask(http.MethodGet, host, path, "9"+q),
		"its own answer":   ask(http.MethodGet, host, path, w.Body.String()),
		"far too long":     ask(http.MethodGet, host, path, strings.Repeat("x.", maxQuestion)),
		"another path":     ask(http.MethodGet, host, "/", q),
		"another method":   ask(http.MethodPost, host, path, q),
		"another portal's": ask(http.MethodGet, host, path, New([]byte("other")).question(host)),
	} {
		assert.Equal(t, http.StatusNotFound, w.Code, name)
		assert.Equal(t, "not here\n", w.Body.String(), name)
	}
	p.now = func() time.Time { return time.Now().Add(goodFor + 2*time.Second) }
	assert.Equal(t, http.StatusNotFound, ask(http.MethodGet, host, path, q).Code, "too old")
}
