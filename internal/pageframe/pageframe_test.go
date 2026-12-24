package pageframe

import (
	"html/template"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// themeBlock is the body of theme.css's first rule for selector that declares
// colors.
func themeBlock(t *testing.T, css, selector string) string {
	t.Helper()
	for rest := css; ; {
		_, after, found := strings.Cut(rest, "\n  "+selector+" {\n")
		require.True(t, found, "theme.css has no %s rule with colors", selector)
		block, _, _ := strings.Cut(after, "\n  }")
		if strings.Contains(block, "--background:") {
			return block
		}
		rest = after
	}
}

func declared(t *testing.T, block, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^\s*--` + regexp.QuoteMeta(name) + `:\s*([^;]+);`).FindStringSubmatch(block)
	require.NotNil(t, m, "theme.css does not declare --%s", name)
	return m[1]
}

// TestColorsMatchThePortal holds these pages to ui/src/theme.css: a color or a
// typeface changed there has to be changed here.
func TestColorsMatchThePortal(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../ui/src/theme.css")
	require.NoError(t, err)
	css := string(raw)
	light, dark := themeBlock(t, css, ":root"), themeBlock(t, css, ".dark")
	require.NotEmpty(t, Colors())
	for _, c := range Colors() {
		assert.Equal(t, declared(t, light, c.Name), c.Light, "--%s, light", c.Name)
		assert.Equal(t, declared(t, dark, c.Name), c.Dark, "--%s, dark", c.Name)
	}
	assert.Equal(t, declared(t, css, "font-sans"), fontSans)
	assert.Equal(t, declared(t, css, "font-mono"), fontMono)
}

// TestThemeCSS reads the custom properties back out of each of its rules.
func TestThemeCSS(t *testing.T) {
	t.Parallel()
	rules := strings.Split(strings.TrimSpace(ThemeCSS()), "\n")
	require.Len(t, rules, 3)
	for _, c := range Colors() {
		assert.Contains(t, rules[0], "--"+c.Name+":"+c.Light)
		assert.Contains(t, rules[1], "--"+c.Name+":"+c.Dark)
		assert.Contains(t, rules[2], "--"+c.Name+":"+c.Dark)
	}
	assert.Contains(t, rules[1], "prefers-color-scheme: dark")
	assert.Contains(t, rules[1], `:root:not([data-theme="light"])`, "a reader who chose light keeps it in a dark system")
	assert.Contains(t, rules[2], `:root[data-theme="dark"]`)
}

// TestFrameStyleIsSelfContained: the style uses only colors that exist, and
// nothing in the document asks another host for anything.
func TestFrameStyleIsSelfContained(t *testing.T) {
	t.Parallel()
	css := ThemeCSS() + frameCSS
	uses := regexp.MustCompile(`var\(--([a-z-]+)\)`).FindAllStringSubmatch(css, -1)
	require.NotEmpty(t, uses)
	for _, m := range uses {
		assert.Contains(t, css, "--"+m[1]+":", "--%s is used and not declared", m[1])
	}
	for _, reach := range []string{"http:", "https:", "url(", "@import", "@font-face", "<script"} {
		assert.NotContains(t, css+frameHTML, reach)
	}
}

func draw(t *testing.T, f *Frame, p Page) string {
	t.Helper()
	var b strings.Builder
	require.NoError(t, f.Execute(&b, p))
	return b.String()
}

// TestFrameEscapesEverythingButTheLogo puts markup in every value a page can
// be given.
func TestFrameEscapesEverythingButTheLogo(t *testing.T) {
	t.Parallel()
	const bad = `"><script>alert(1)</script>`
	body := draw(t, New(`{{define "head"}}<meta name="x" content="{{.}}">{{end}}<h1>{{.}}</h1>`), Page{
		Title: bad, Body: bad,
		Brand: Brand{
			Name: bad, URL: bad, LogoLight: bad, LogoDark: bad, RunBy: bad, RunByURL: bad, Help: "a@b.io" + bad, TermsURL: bad, PrivacyURL: bad,
		},
	})
	assert.NotContains(t, body, "<script")
	assert.NotContains(t, body, `">"`)
	assert.Contains(t, body, "&lt;script&gt;")

	links := draw(t, New(""), Page{Brand: Brand{
		Name: "n", URL: "javascript:alert(1)", RunBy: "r", RunByURL: "javascript:alert(1)", TermsURL: "javascript:alert(1)", PrivacyURL: "javascript:alert(1)",
	}})
	assert.NotContains(t, links, "javascript:")

	logo := draw(t, New(""), Page{Brand: Brand{Logo: Markup("<svg></svg>"), RunByLogo: Markup("<svg id='r'></svg>")}})
	assert.Contains(t, logo, `<span class="brand-logo"><svg></svg></span>`)
	assert.Contains(t, logo, "<svg id='r'></svg>")
}

func TestFrameLeavesOutWhatTheBrandLacks(t *testing.T) {
	t.Parallel()
	f := New("<h1>Hello</h1>")
	bare := draw(t, f, Page{Title: "Hello"})
	assert.NotContains(t, bare, "<header>")
	assert.NotContains(t, bare, "<footer>")
	assert.Contains(t, bare, "<title>Hello</title>")

	full := draw(t, f, Page{Brand: Brand{
		Name: "Harbor", URL: "https://h.example.com", LogoLight: "/l.svg", LogoDark: "/d.svg",
		RunBy: "Northwind", RunByURL: "https://n.example.com", Help: "help@example.com", TermsURL: "/t", PrivacyURL: "/p",
	}})
	for _, want := range []string{
		`href="https://h.example.com"`, `src="/l.svg"`, `src="/d.svg"`, "Run by Northwind", `href="https://n.example.com"`,
		`href="mailto:help@example.com"`, `<a href="/t">Terms</a>`, `<a href="/p">Privacy</a>`,
	} {
		assert.Contains(t, full, want)
	}
	assert.Contains(t, draw(t, f, Page{Brand: Brand{Help: "the desk in room 4"}}), "Write to the desk in room 4</p>")
}

func TestExecuteReportsAFailedCard(t *testing.T) {
	t.Parallel()
	require.Error(t, New("{{.Missing}}").Execute(&strings.Builder{}, Page{Body: struct{}{}}))
	assert.Panics(t, func() { New("{{") })
}

// TestWithTheme: a page with a frame of its own takes the colors by name.
func TestWithTheme(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	tmpl := template.Must(WithTheme(template.New("page")).Parse(`<style>{{template "theme"}}</style>`))
	require.NoError(t, tmpl.Execute(&b, nil))
	assert.Equal(t, "<style>"+ThemeCSS()+"</style>", b.String())
}

func TestContactHref(t *testing.T) {
	t.Parallel()
	for contact, want := range map[string]string{
		"help@example.com": "mailto:help@example.com", "https://help.example.com": "https://help.example.com",
		"http://help.example.com": "http://help.example.com", "help desk room 4": "", "": "",
	} {
		assert.Equal(t, want, ContactHref(contact), contact)
	}
}
