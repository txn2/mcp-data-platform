package desktop

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A computer's name comes from outside, and is safe to show and to log.
func TestDeviceName(t *testing.T) {
	for from, want := range map[string]string{
		"Anas-MacBook-Pro.local":        "Anas-MacBook-Pro.local",
		"":                              unnamed,
		" \t\n ":                        unnamed,
		"\u202egpj.exe\u202c":           "gpj.exe",
		"a\nlevel=ERROR msg=x":          "a level=ERROR msg=x",
		"zero\u200bwidth":               "zero width",
		"<script>alert(1)</script>":     "<script>alert(1)</script>",
		"\xff\xfebad":                   "bad",
		"Büro データ":                      "Büro データ",
		"\x1b[31mred":                   "[31mred",
		strings.Repeat("ä", 300):        strings.Repeat("ä", maxDeviceName),
		strings.Repeat("a", 99) + " bc": strings.Repeat("a", 99),
	} {
		assert.Equal(t, want, deviceName(from), "%q", from)
	}
}

func TestSystemOf(t *testing.T) {
	const tail = " AppleWebKit/537.36 (KHTML, like Gecko) Plexara Desktop/1.0.0 Chrome/156.0.0.0 Electron/45.0.0 Safari/537.36"
	for agent, want := range map[string]string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)" + tail: "macOS",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64)" + tail:       "Windows",
		"Mozilla/5.0 (X11; Linux x86_64)" + tail:                 "Linux",
		"curl/8.7.1":                                             "",
		"":                                                       "",
	} {
		assert.Equal(t, want, systemOf(agent), agent)
	}
}

func TestOriginOf(t *testing.T) {
	for address, want := range map[string]string{
		"https://Data.Example.com":          "https://data.example.com",
		"https://data.example.com/":         "https://data.example.com",
		"https://data.example.com:443/base": "https://data.example.com",
		"http://localhost:8080":             "http://localhost:8080",
		"http://localhost:80":               "http://localhost",
		"null":                              "",
		"":                                  "",
	} {
		assert.Equal(t, want, originOf(address), address)
	}
}

func TestListed(t *testing.T) {
	assert.Equal(t, "ana@example.com", Listed(" Ana@Example.com ", "kc-ana"))
	assert.Equal(t, "kc-ana", Listed("", "kc-ana"))
	assert.Empty(t, Listed("", ""))
}

// Without a public address nothing counts as the platform's own page.
func TestOnlyTheOwnOriginIsAdmitted(t *testing.T) {
	for _, tt := range []struct {
		public  string
		origins []string
		want    int
	}{
		{"https://data.example.com", nil, http.StatusOK},
		{"https://data.example.com", []string{"https://data.example.com"}, http.StatusOK},
		{"https://data.example.com", []string{"https://data.example.com:8443"}, http.StatusForbidden},
		{"https://data.example.com", []string{"http://data.example.com"}, http.StatusForbidden},
		{"https://data.example.com", []string{"https://data.example.com.evil.example.com"}, http.StatusForbidden},
		{"https://data.example.com", []string{"https://data.example.com", "https://evil.example.com"}, http.StatusForbidden},
		{"https://data.example.com", []string{"null"}, http.StatusForbidden},
		{"https://data.example.com", []string{""}, http.StatusForbidden},
		{"", []string{"null"}, http.StatusForbidden},
		{"", []string{""}, http.StatusForbidden},
	} {
		s := &Service{cfg: Config{PublicURL: tt.public}}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/portal/auth/desktop/session", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		r.Header.Set(AppHeader, "1")
		for _, o := range tt.origins {
			r.Header.Add("Origin", o)
		}
		w := httptest.NewRecorder()
		if s.fromApp(w, r) {
			w.WriteHeader(http.StatusOK)
		}
		assert.Equal(t, tt.want, w.Code, "%q from %q", tt.public, tt.origins)
	}
}

// Without a browser sign-in nobody is signed in to the app, and the lists of
// computers say so.
func TestRoutesOfComputersWithoutASignIn(t *testing.T) {
	mux := http.NewServeMux()
	open := func(h http.Handler) http.Handler { return h }
	API{
		Me:        func(*http.Request) (email, id string) { return "ana@example.com", "" },
		Addresses: func(email string) []string { return []string{email} },
	}.Register(mux, open, nil)
	ask := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, http.NoBody))
		return w
	}
	w := ask(http.MethodGet, "/api/v1/portal/desktop/devices")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"devices":[]}`, w.Body.String())
	assert.Equal(t, http.StatusNotFound, ask(http.MethodDelete, "/api/v1/portal/desktop/devices/x").Code)
	assert.Equal(t, http.StatusNotFound, ask(http.MethodGet, "/api/v1/admin/people/ana@example.com/devices").Code, "there is no admin API")
}
