package browsersession

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A connection that stays open is named by its session and ends with it (#3601).
// The name is no way in, and a cookie nobody issued has none.
func TestOpenSession(t *testing.T) {
	cfg := CookieConfig{Name: "s", Key: testKey(), TTL: time.Hour}
	a := NewAuthenticator(cfg)
	with := func(value string) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		if value != "" {
			r.AddCookie(&http.Cookie{Name: "s", Value: value, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
		}
		return r
	}
	signed := func(cfg CookieConfig, id string) string {
		out, err := SignSession(SessionClaims{UserID: id}, &cfg)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	one := signed(cfg, "u1")
	name, ends := a.OpenSession(with(one))
	if left := time.Until(ends); left < 59*time.Minute || left > time.Hour {
		t.Errorf("the session ends in %s, want an hour", left)
	}
	if name == "" || strings.Contains(one, name) || strings.Contains(name, one) {
		t.Errorf("the name of the session is %q", name)
	}
	if again, _ := a.OpenSession(with(one)); again != name {
		t.Errorf("the same session is called %q and %q", name, again)
	}
	if other, _ := a.OpenSession(with(signed(cfg, "u2"))); other == name {
		t.Error("two sessions have one name")
	}

	elsewhere, over := cfg, cfg
	elsewhere.Key = []byte(strings.Repeat("z", 32))
	over.TTL = -time.Minute
	for what, r := range map[string]*http.Request{
		"no cookie": with(""), "not a session": with("abc"), "signed by somebody else": with(signed(elsewhere, "u1")), "over": with(signed(over, "u1")),
	} {
		if name, ends := a.OpenSession(r); name != "" || !ends.IsZero() {
			t.Errorf("%s: %q until %s, want none", what, name, ends)
		}
	}
	if name, _ := (*Authenticator)(nil).OpenSession(with(one)); name != "" {
		t.Errorf("without sessions: %q", name)
	}
}
