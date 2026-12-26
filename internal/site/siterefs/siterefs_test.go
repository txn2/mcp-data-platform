package siterefs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func raws(t *testing.T, name, text string) []string {
	t.Helper()
	found := Find(name, text)
	out := make([]string, 0, len(found))
	for _, r := range found {
		assert.Equal(t, r.Raw, text[r.Start:r.End])
		out = append(out, r.Raw)
	}
	return out
}

func TestFind(t *testing.T) {
	page := `<link href="/css/site.css"><img src='img/a.png' srcset="img/a.png 1x, /img/b.png 2x">
<a href="/contact#hours">x</a><div style="background:url(/img/c.png)"></div><img data-src="../d.png">`
	assert.Equal(t, []string{"/css/site.css", "img/a.png", "img/a.png", "/img/b.png", "/contact#hours", "/img/c.png", "../d.png"}, raws(t, "index.html", page))
	assert.Equal(t, []string{"a.css", "../f.woff2", "/x.png"}, raws(t, "s.css", `@import "a.css"; @font-face{src:url( '../f.woff2' )} b{c:url(/x.png)}`))
	assert.Equal(t, []string{"/img/h.png", "../news/"}, raws(t, "a.md", "image: /img/h.png\n\n[News](../news/)\n"))
	assert.Equal(t, []string{"/img/h.png"}, raws(t, "d.json", `{"image": "/img/h.png", "text": "a / b"}`))
}

func TestAddress(t *testing.T) {
	for _, c := range []struct{ from, raw, want string }{
		{"/news/a.html", "../img/x.png?v=1", "/img/x.png"},
		{"/news/a.html", "b/", "/news/b/"},
		{"/a.html", "/", "/"},
		{"/a.html", "#top", ""},
		{"/a.html", "https://example.com/x", ""},
		{"/a.html", "mailto:a@example.com", ""},
		{"", "x.png", ""},
		{"", "/x.png", "/x.png"},
	} {
		assert.Equal(t, c.want, Ref{Raw: c.raw}.Address(c.from), c.raw)
	}
}

func TestMoved(t *testing.T) {
	assert.Equal(t, "/team?x=1#top", Ref{Raw: "/about?x=1#top"}.Moved("/a.html", "/team"))
	assert.Equal(t, "../img/x.png", Ref{Raw: "x.png"}.Moved("/news/a.html", "/img/x.png"))
	assert.Equal(t, "c.html", Ref{Raw: "b.html"}.Moved("/news/a.html", "/news/c.html"))
	assert.Equal(t, "../", Ref{Raw: "b.html"}.Moved("/news/a.html", "/"))
	assert.Equal(t, "./", Ref{Raw: "b.html"}.Moved("/a.html", "/"))
}
