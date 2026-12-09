package siteescape

import (
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// urlAttributes are the attributes a browser follows as an address.
var urlAttributes = set("href", "src", "action", "formaction", "poster", "data", "cite", "background", "xlink:href", "ping", "manifest", "srcset", "imagesrcset")

// allowed are the elements a record's HTML keeps, each with the attributes it
// keeps beside the common ones. Nothing here runs, loads a document, takes
// input or styles the page around it.
var allowed = map[string]map[string]bool{
	"a": set("href", "target", "rel", "name"), "img": set("src", "srcset", "sizes", "alt", "width", "height", "loading", "decoding"),
	"source": set("src", "srcset", "sizes", "type", "media"), "video": set("src", "poster", "controls", "width", "height", "muted", "loop", "playsinline", "preload"),
	"audio": set("src", "controls", "loop", "muted", "preload"), "track": set("src", "kind", "srclang", "label", "default"),
	"td": set("colspan", "rowspan", "headers"), "th": set("colspan", "rowspan", "headers", "scope"),
	"ol": set("start", "reversed", "type"), "li": set("value"), "time": set("datetime"), "del": set("datetime"), "ins": set("datetime"),
	"blockquote": set("cite"), "q": set("cite"), "details": set("open"), "col": set("span"), "colgroup": set("span"),
}

var common = set("class", "id", "title", "lang", "dir", "role")

func init() {
	for name := range strings.FieldsSeq(`abbr address article aside b bdi bdo br caption cite code dd dfn div dl dt em figcaption figure
		footer h1 h2 h3 h4 h5 h6 header hr i kbd main mark p picture pre rp rt ruby s samp section small span strong sub summary sup
		table tbody tfoot thead tr u ul var wbr`) {
		allowed[name] = nil
	}
}

func set(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

// Sanitize is a fragment of HTML with only what is allowed. An element that
// carries code, such as a script or a style, goes with everything in it; any
// other goes and leaves its text.
func Sanitize(fragment string) string {
	var c cleaner
	z := html.NewTokenizer(strings.NewReader(fragment))
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		t := z.Token()
		if c.skipping == "" {
			c.take(kind, t)
		} else if kind == html.EndTagToken && t.Data == c.skipping {
			c.skipping = ""
		}
	}
	c.closeTo("")
	return c.out.String()
}

// cleaner is a fragment being sanitized: the elements open in it, and the one
// being left out with everything in it.
type cleaner struct {
	out      strings.Builder
	open     []string
	skipping string
}

func (c *cleaner) take(kind html.TokenType, t html.Token) {
	switch kind {
	case html.TextToken:
		_, _ = c.out.WriteString(html.EscapeString(t.Data))
	case html.StartTagToken, html.SelfClosingTagToken:
		c.start(kind, t)
	case html.EndTagToken:
		c.closeTo(t.Data)
	}
}

func (c *cleaner) start(kind html.TokenType, t html.Token) {
	if opaque[t.Data] {
		if kind == html.StartTagToken {
			c.skipping = t.Data
		}
		return
	}
	tag := safeTag(t)
	_, _ = c.out.WriteString(tag)
	if tag != "" && !void[t.Data] {
		c.open = append(c.open, t.Data)
	}
}

var (
	opaque = set("script", "style", "iframe", "object", "noscript", "noembed", "noframes", "template", "svg", "math", "textarea", "title", "xmp", "plaintext", "select")
	void   = set("br", "col", "hr", "img", "source", "track", "wbr")
)

// closeTo writes the end tags down to name's, every one for "". An end tag
// with nothing open is dropped, so a record cannot close what its template
// opened.
func (c *cleaner) closeTo(name string) {
	at := 0
	if name != "" {
		if at = lastIndex(c.open, name); at < 0 {
			return
		}
	}
	for i := len(c.open) - 1; i >= at; i-- {
		_, _ = c.out.WriteString("</" + c.open[i] + ">")
	}
	c.open = c.open[:at]
}

func lastIndex(names []string, name string) int {
	for i, n := range slices.Backward(names) {
		if n == name {
			return i
		}
	}
	return -1
}

// sanitizeTag is one tag on its own, "" for one that is not allowed.
func sanitizeTag(raw string) string {
	z := html.NewTokenizer(strings.NewReader(raw))
	kind := z.Next()
	if kind == html.ErrorToken {
		return ""
	}
	t := z.Token()
	_, ok := allowed[t.Data]
	switch {
	case kind == html.EndTagToken && ok:
		return "</" + t.Data + ">"
	case kind == html.StartTagToken || kind == html.SelfClosingTagToken:
		return safeTag(t)
	}
	return ""
}

func safeTag(t html.Token) string {
	extra, ok := allowed[t.Data]
	if !ok {
		return ""
	}
	var b strings.Builder
	_, _ = b.WriteString("<" + t.Data)
	for _, a := range t.Attr {
		if !safeAttribute(a, extra) {
			continue
		}
		_, _ = b.WriteString(" " + a.Key + `="` + html.EscapeString(a.Val) + `"`)
	}
	if t.Data == "a" && strings.Contains(b.String(), ` target="`) && !strings.Contains(b.String(), ` rel="`) {
		_, _ = b.WriteString(` rel="noopener"`)
	}
	_, _ = b.WriteString(">")
	return b.String()
}

// safeAttribute reports an attribute a record's HTML keeps, extra being the
// ones its element does.
func safeAttribute(a html.Attribute, extra map[string]bool) bool {
	known := common[a.Key] || extra[a.Key] || strings.HasPrefix(a.Key, "aria-")
	return known && a.Namespace == "" && attributeName.MatchString(a.Key) && (!urlAttributes[a.Key] || safeURL(a.Val))
}

var attributeName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// codeAttribute is an attribute whose value is run: an event handler, or a
// browser framework's.
var codeAttribute = regexp.MustCompile(`^(?:on|@|:|\[|\(|\*|x-|v-|ng-|hx-on|data-ng-|data-hx-on)`)

var anyScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.\-]*:`)

// safeURL reports an address that runs nothing: one with a known scheme, or
// with none. A browser ignores spaces and control characters in a scheme.
func safeURL(raw string) bool {
	u := strings.Map(func(r rune) rune {
		if r <= ' ' || r == 0x7f {
			return -1
		}
		return r
	}, raw)
	return !anyScheme.MatchString(u) || knownScheme.MatchString(u)
}

// startTag is a start tag with the marks in its attributes escaped. One with
// none is left exactly as written.
func startTag(raw string, t html.Token, kind html.TokenType) string {
	if !marked(raw) {
		return raw
	}
	var b strings.Builder
	_, _ = b.WriteString("<" + drop(t.Data))
	for _, a := range t.Attr {
		if key := drop(a.Key); key == a.Key {
			_, _ = b.WriteString(" " + key + `="` + attribute(key, a.Val) + `"`)
		}
	}
	if kind == html.SelfClosingTagToken {
		_, _ = b.WriteString("/")
	}
	_, _ = b.WriteString(">")
	return b.String()
}

// attribute is an attribute's value, its entities already read, escaped to be
// written between double quotes.
func attribute(key, value string) string {
	if !marked(value) {
		return html.EscapeString(value)
	}
	switch {
	case codeAttribute.MatchString(key):
		value = scriptText(value)
	case key == "style":
		value = styleText(value)
	case key == "srcdoc":
		value = page(value) // a document of its own
	default:
		value = html.UnescapeString(Plain(StripTags(value)))
		if urlAttributes[key] && !safeURL(value) {
			value = "#"
		}
	}
	return html.EscapeString(value)
}
