package epformcard

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

// TestEmbeddedPage matches a form page on the rendered page's own origin
// whatever its query (a tile names it with none), and elsewhere only one
// carrying the platform's embed marker (a printed document's public address).
func TestEmbeddedPage(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		own  bool
		want string
		ok   bool
	}{
		{"http://t-0.render.invalid/forms/signup", true, "signup", true},
		{"http://t-0.render.invalid/forms/signup?form_embed=abc", true, "signup", true},
		{"https://platform.example.com/forms/sign_up-2?form_embed=abc&form_theme=dark", false, "sign_up-2", true},
		{"https://platform.example.com/forms/signup", false, "", false},
		{"https://platform.example.com/forms/signup/extra?form_embed=abc", false, "", false},
		{"http://t-0.render.invalid/forms/signup/extra", true, "", false},
		{"https://platform.example.com/forms/?form_embed=abc", false, "", false},
		{"https://platform.example.com/forms/Sign?form_embed=abc", false, "", false},
		{"http://t-0.render.invalid/endpoints/signup", true, "", false},
	} {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.raw, err)
		}
		got, ok := EmbeddedPage(u, tc.own)
		if got != tc.want || ok != tc.ok {
			t.Errorf("EmbeddedPage(%s, own=%v) = %q, %v; want %q, %v", tc.raw, tc.own, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := EmbeddedPage(nil, true); ok {
		t.Error("a nil URL matched")
	}
}

// TestRendered draws the card in place of an embedded page, light and dark,
// under the name the form gave itself, and declines anything else.
func TestRendered(t *testing.T) {
	c := For(nil, "https://platform.example.com/")
	c.Title = func(_ context.Context, endpoint string) (string, error) {
		if endpoint == "broken" {
			return "", errors.New("down")
		}
		return map[string]string{"signup": `Join <us> "now"`}[endpoint], nil
	}
	draw := func(c Cards, endpoint string) string {
		u, _ := url.Parse("https://platform.example.com/forms/" + endpoint + "?form_embed=abc")
		f, ok := c.Rendered(u, false, nil)
		if !ok || f.ContentType != "text/html; charset=utf-8" {
			t.Fatalf("Rendered(%s) = %+v, %v", endpoint, f, ok)
		}
		return string(f.Body)
	}
	for _, tc := range []struct {
		name, body, want string
	}{
		{"its name, escaped", draw(c, "signup"), "<b class=\"name\">Join &lt;us&gt; &#34;now&#34;</b>"},
		{"its address", draw(c, "signup"), "<b>platform.example.com/forms/signup</b>"},
		{"a small frame", draw(c, "signup"), "Open it to fill in the form"},
		{"a dark page", draw(c, "signup"), "prefers-color-scheme: dark"},
		{"no name", draw(c, "untitled"), "<b class=\"name\">untitled</b>"},
		{"a name that cannot be read", draw(c, "broken"), "<b class=\"name\">broken</b>"},
		{"nothing known", draw(For(nil, ""), "signup"), "<b class=\"name\">signup</b>"},
	} {
		if !strings.Contains(tc.body, tc.want) {
			t.Errorf("%s: the card lacks %q: %s", tc.name, tc.want, tc.body)
		}
		if strings.Contains(tc.body, "form_embed") {
			t.Errorf("%s: the card says the embed marker", tc.name)
		}
	}
	other, _ := url.Parse("https://platform.example.com/portal/refs/x")
	if _, ok := c.Rendered(other, true, nil); ok {
		t.Error("a reference was substituted")
	}
}
