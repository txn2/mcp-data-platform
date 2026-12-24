package emailframe

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

func draw(t *testing.T, body string, e Email) string {
	t.Helper()
	f, err := Parse(body)
	require.NoError(t, err)
	var b strings.Builder
	require.NoError(t, f.Execute(&b, e))
	return b.String()
}

func hexOf(t *testing.T, name string) (light, dark string) {
	t.Helper()
	for _, c := range pageframe.Colors() {
		if c.Name != name {
			continue
		}
		var err error
		light, err = hex(c.Light)
		require.NoError(t, err)
		dark, err = hex(c.Dark)
		require.NoError(t, err)
		return light, dark
	}
	t.Fatalf("no color %q", name)
	return "", ""
}

// TestEmailTakesThePortalsColors: the light colors are on the elements, where
// no program drops them, and the dark ones in the style sheet.
func TestEmailTakesThePortalsColors(t *testing.T) {
	t.Parallel()
	html := draw(t, `<a href="https://x.example.com" [[button]]>Open</a>`, Email{Name: "Harbor"})
	light, dark := hexOf(t, "primary")
	assert.Contains(t, html, "background-color:"+light+";")
	assert.Contains(t, html, ".mf-button{background-color:"+dark+"!important}")
	assert.Contains(t, html, `content="light dark"`)
	assert.NotContains(t, html, "[[", "every part is written out")
	assert.NotContains(t, html, "var(", "a mail program may not read a custom property")
	assert.Empty(t, regexp.MustCompile(`\{[a-z-]+\}`).FindAllString(html, -1), "every color is written out")
	for _, reach := range []string{"url(", "@import", "@font-face", "<script", "<link"} {
		assert.NotContains(t, html, reach)
	}
}

// TestEmailEscapesItsValues puts markup in every value the frame is given.
func TestEmailEscapesItsValues(t *testing.T) {
	t.Parallel()
	const bad = `"><script>alert(1)</script>`
	html := draw(t, `<p [[text]]>{{.}}</p>`, Email{
		Subject: bad, Name: bad, URL: bad, LogoCID: bad, PrefsURL: bad, UnsubURL: bad, TermsURL: bad, PrivacyURL: bad,
		About: bad, Help: "a@b.io" + bad, RunBy: bad, RunByURL: bad, Body: bad,
	})
	assert.NotContains(t, html, "<script")
	assert.Contains(t, html, "&lt;script&gt;")

	links := draw(t, "", Email{Name: "n", URL: "javascript:alert(1)", TermsURL: "javascript:alert(1)", RunBy: "r", RunByURL: "javascript:alert(1)"})
	assert.NotContains(t, links, "javascript:")
}

// TestValuesAreNotReadAsParts: a part is named by a template, never by what a
// person wrote.
func TestValuesAreNotReadAsParts(t *testing.T) {
	t.Parallel()
	assert.Contains(t, draw(t, `<p>{{.}}</p>`, Email{Body: "[[button]] {card}"}), "<p>[[button]] {card}</p>")
}

func TestParseRefusesWhatItCannotDraw(t *testing.T) {
	t.Parallel()
	_, err := Parse(`<p [[sidebar]]>x</p>`)
	require.ErrorContains(t, err, `no part "sidebar"`)
	_, err = Parse(`{{.Broken`)
	require.Error(t, err)
	_, _, err = painted("color:{mauve}", false)
	require.ErrorContains(t, err, `no color "mauve"`)

	f, err := Parse("{{.Missing}}")
	require.NoError(t, err)
	require.Error(t, f.Execute(&strings.Builder{}, Email{Body: struct{}{}}))
}

func TestHex(t *testing.T) {
	t.Parallel()
	for hsl, want := range map[string]string{
		"0.0 0.0% 100.0%": "#ffffff", "0 0% 0%": "#000000", "0 100% 50%": "#ff0000", "120 100% 50%": "#00ff00", "240 100% 50%": "#0000ff",
		"189.9 86.4% 28.8%": "#0a7489", "210.0 20.0% 96.1%": "#f3f5f7", "216.0 15.6% 12.5%": "#1b1f25",
	} {
		got, err := hex(hsl)
		require.NoError(t, err)
		assert.Equal(t, want, got, hsl)
	}
	_, err := hex("teal")
	require.Error(t, err)
}
