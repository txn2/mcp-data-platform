package siteescape

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

// shown is a template with each {} filled by a record's string, as it is served.
func shown(name, template string, values ...string) string {
	for _, v := range values {
		template = strings.Replace(template, "{}", Mark(v), 1)
	}
	return string(Escape(name, []byte(template)))
}

func TestEscape_ByWhereItLands(t *testing.T) {
	for name, tc := range map[string]struct{ file, template, value, want string }{
		"text":                 {"a.html", `<p>{}</p>`, `Tom & "Jerry" (1 < 2)`, `<p>Tom & &#34;Jerry&#34; (1 &lt; 2)</p>`},
		"an entity":            {"a.html", `<p>{}</p>`, `Tom &amp; Jerry`, `<p>Tom &amp; Jerry</p>`},
		"HTML in text":         {"a.html", `<div>{}</div>`, `<p class="x">Hi <b>you</b></p>`, `<div><p class="x">Hi <b>you</b></p></div>`},
		"HTML in a title":      {"a.html", `<title>{}</title>`, `<b>Hi</b> you`, `<title>Hi you</title>`},
		"an attribute":         {"a.html", `<a title="{}">x</a>`, `" onclick="alert(1)`, `<a title="&#34; onclick=&#34;alert(1)">x</a>`},
		"HTML in one":          {"a.html", `<meta content="{}">`, `<p>Hi "you"</p>`, `<meta content="Hi &#34;you&#34;">`},
		"an unquoted one":      {"a.html", `<a title={}>x</a>`, `x onclick=alert(1)`, `<a title="x">x</a>`},
		"a link":               {"a.html", `<a href="{}">x</a>`, `https://example.com/?a=1&b=2`, `<a href="https://example.com/?a=1&amp;b=2">x</a>`},
		"a script link":        {"a.html", `<a href="{}">x</a>`, `javascript:alert(1)`, `<a href="#">x</a>`},
		"one in disguise":      {"a.html", `<a href="{}">x</a>`, "java\tscript&colon;alert(1)", `<a href="#">x</a>`},
		"a handler":            {"a.html", `<a onclick="f('{}')">x</a>`, `');alert(1)//`, `<a onclick="f(&#39;\u0027\u0029\u003balert\u00281\u0029//&#39;)">x</a>`},
		"a style":              {"a.html", `<p style="color:{}">x</p>`, `red;background:url(//x)`, `<p style="color:red\00003bbackground:url\000028//x\000029">x</p>`},
		"srcdoc":               {"a.html", `<iframe srcdoc="{}"></iframe>`, `1 < 2`, `<iframe srcdoc="1 &amp;lt; 2"></iframe>`},
		"a script's string":    {"a.html", `<script>var t="{}"</script>`, `</script><script>alert(1)`, `<script>var t=""</script>`},
		"a script's quote":     {"a.html", `<script>var t="{}"</script>`, `";alert(1)//\`, `<script>var t="\u0022\u003balert\u00281\u0029//\u005c"</script>`},
		"a script's code":      {"a.html", `<script>var n={}</script>`, `alert(1)`, `<script>var n=alert\u00281\u0029</script>`},
		"a style sheet":        {"a.html", `<style>.x{content:"{}"}</style>`, `"}body{display:none`, `<style>.x{content:"\000022\00007dbody\00007bdisplay:none"}</style>`},
		"a comment":            {"a.html", `<!-- {} -->`, `--><script>x</script>`, `<!-- --gt -->`},
		"a tag's name":         {"a.html", `<x{} y="1">`, `=">`, `<x y="1">`},
		"a feed":               {"feed.xml", `<title>{}</title>`, `Tom & Jerry <b>`, `<title>Tom &amp; Jerry </title>`},
		"a feed's entity":      {"feed.xml", `<title>{}</title>`, `Tom &amp; Jerry`, `<title>Tom &amp; Jerry</title>`},
		"a feed's HTML":        {"feed.xml", `<d><![CDATA[{}]]></d>`, `<p>a & b</p>`, `<d><![CDATA[<p>a &amp; b</p>]]></d>`},
		"out of CDATA":         {"feed.xml", `<d><![CDATA[{}]]></d>`, `]]><x xmlns="a">`, `<d><![CDATA[]]&gt;]]></d>`},
		"JSON":                 {"a.json", `{"t":"{}"}`, `a"b\c`, `{"t":"a\u0022b\u005cc"}`},
		"a script in srcdoc":   {"a.html", `<iframe srcdoc="<script>var t='{}'</script>"></iframe>`, `a\`, `<iframe srcdoc="&lt;script&gt;var t=&#39;a\u005c&#39;&lt;/script&gt;"></iframe>`},
		"a framework's code":   {"a.html", `<p x-data="{t:'{}'}">x</p>`, `'+alert(1)+'`, `<p x-data="{t:&#39;\u0027+alert\u00281\u0029+\u0027&#39;}">x</p>`},
		"a script file":        {"a.js", `var t="{}"`, `";alert(1)//`, `var t="\u0022\u003balert\u00281\u0029//"`},
		"a style file":         {"a.css", `.x{content:"{}"}`, `"}`, `.x{content:"\000022\00007d"}`},
		"plain text":           {"robots.txt", `{}`, `a "b" < c`, `a "b" < c`},
		"ordinary punctuation": {"a.html", `<p>{}</p>`, `10:30, a/b - c.`, `<p>10:30, a/b - c.</p>`},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, tc.want, shown(tc.file, tc.template, tc.value)) })
	}
	cut := string([]rune(Mark("/a/javascript:alert(1)"))[3:])
	assert.Equal(t, `<a href="#">`, string(Escape("a.html", []byte(`<a href="`+cut+`">`))), "a filter may cut the front off")
	untouched := []byte(`<A HREF=x onclick='y'>&nbsp;<script>if (a<b) c()</script>`)
	assert.Equal(t, untouched, Escape("a.html", untouched), "a page with nothing from a record is served as it was written")
	assert.Equal(t, `<A HREF=x>1</A><p>(</p>`, shown("a.html", `<A HREF=x>1</A><p>{}</p>`, "("), "nor is a tag with none")
}

func TestMark_TextIsStillText(t *testing.T) {
	for _, s := range []string{"2026-12-08T10:30:00Z", "https://example.com/a", "posts/launch", "mailto:jane@example.com", "12.50", "Überblick, 1 - 2"} {
		assert.Equal(t, s, Mark(s), "what templates compare and parse is unchanged")
	}
	assert.Equal(t, `say "hi" (now)`, Plain(Mark(`say "hi" (now)`)))
	assert.Equal(t, "ab", Mark("a"+string(openTag)+"b"), "a record cannot write a mark")
	assert.Equal(t, "Hi you", StripTags(Mark("<p>Hi <b>you</b></p>")))
}

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{
		`<p onclick="x()">a</p>`:                       `<p>a</p>`,
		`a<script>alert(1)</script>b`:                  `ab`,
		`<svg><script>x</script></svg>b`:               `b`,
		`<form action="x"><input name=p>a</form>`:      `a`,
		`<a href="javascript:x">a</a>`:                 `<a>a</a>`,
		`<a href="/x" target="_blank">a</a>`:           `<a href="/x" target="_blank" rel="noopener">a</a>`,
		`<img src=x onerror=y>`:                        `<img src="x">`,
		`</div></main><p>a`:                            `<p>a</p>`,
		`<b><i>a</b>c`:                                 `<b><i>a</i></b>c`,
		`<style>body{}</style><h2 style="x">a</h2>`:    `<h2>a</h2>`,
		`<img src="data:text/html,x"><!-- c -->`:       `<img>`,
		`<iframe src="//x"></iframe>a`:                 `a`,
		`<p aria-label="x" data-y="1">a</p>`:           `<p aria-label="x">a</p>`,
		`<textarea></textarea><img src=x onerror=y>ok`: `<img src="x">ok`,
	} {
		assert.Equal(t, want, Sanitize(in), in)
	}
}

// FuzzEscape: whatever two records hold and however a filter cut them, the
// page has the elements and attributes its template gave it, and none of its
// own that runs.
func FuzzEscape(f *testing.F) {
	for _, s := range []string{`"><script>alert(1)</script>`, `<img src=x onerror=alert(1)>`, `javascript:alert(1)`, "`${alert(1)}`", `<a href="x`, `</title><script>`, `\`, `--!>`, `&#34;`} {
		f.Add(s, s, 3)
	}
	const template = `<html><title>{}</title><body class="{}"><a href="{}" onclick="go('{}')">{}</a><script>var a="{}",b="{}"</script><textarea>{}</textarea><p>{}{}</p></body></html>`
	f.Fuzz(func(t *testing.T, a, b string, cut int) {
		ra, rb := []rune(Mark(a)), []rune(Mark(b))
		if cut > 0 && cut < len(ra) {
			ra = ra[:cut]
		}
		doc := template
		for i := range strings.Count(template, "{}") {
			doc = strings.Replace(doc, "{}", string([][]rune{ra, rb}[i%2]), 1)
		}
		out := string(Escape("a.html", []byte(doc)))
		require.False(t, marked(out), "every mark is written out")
		z := html.NewTokenizer(strings.NewReader(out))
		scripts := 0
		for z.Next() != html.ErrorToken {
			tok := z.Token()
			if tok.Type != html.StartTagToken && tok.Type != html.SelfClosingTagToken {
				continue
			}
			if tok.Data == "script" {
				scripts++
			}
			for _, at := range tok.Attr {
				if strings.HasPrefix(at.Key, "on") {
					require.True(t, strings.HasPrefix(at.Val, "go('"), out)
				}
				if urlAttributes[at.Key] {
					require.NotRegexp(t, `^[\x00-\x20]*(?i:j\s*a\s*v\s*a\s*s\s*c\s*r\s*i\s*p\s*t|vbscript|data)\s*:`, at.Val, out)
				}
			}
		}
		require.Equal(t, 1, scripts, out)
	})
}
