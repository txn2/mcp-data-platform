// Package emailframe draws the HTML of every email the platform sends
// (#3289): the deployment's name and logo, one message, and the footer that
// says why it came. It takes its colors from internal/pageframe, so an email
// and the page it leads to look like one product.
//
// It is apart from pageframe because a mail program is not a browser: many
// drop a style sheet, none is certain to read a custom property, and layout
// is by tables. Each part's style is therefore written on the element itself.
// The dark colors are in a style sheet, so a program that drops it shows the
// light ones.
//
// A template names a part in double square brackets where an element's
// attributes go: <p [[text]]>. The parts are listed in parts.
package emailframe

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

//go:embed frame.html
var frameHTML string

// Styles several parts share.
const (
	font      = "font-family:Helvetica,Arial,sans-serif"
	inkColor  = "color:{foreground}"
	softColor = "color:{soft-foreground}"
	bodySize  = "font-size:15px"
	bodyLine  = "line-height:1.5"
	ruleAbove = "border-top:1px solid {border}"
	smallSize = "font-size:13px"
	mono      = "font-family:Consolas,Menlo,monospace"
	wraps     = "overflow-wrap:anywhere"
	headLine  = "line-height:1.3"
	quoteRule = "border-left:3px solid {input}"
	mutedFill = "background-color:{muted}"
	blockGap  = "margin:0 0 14px 0"
	quotePad  = "padding:2px 0 2px 12px" // below a quote, an error and a table
)

// parts are the styles an element can take. A color is named in braces.
var parts = map[string][]string{
	"body":  {"margin:0", "padding:0", "background-color:{background}"},
	"page":  {"background-color:{background}"},
	"card":  {"max-width:600px", "width:100%", "background-color:{card}", "border:1px solid {border}", "border-radius:8px"},
	"head":  {"padding:16px 24px", "border-bottom:1px solid {border}"},
	"brand": {font, "font-size:17px", "font-weight:700", inkColor, "text-decoration:none"},
	"main":  {"padding:22px 24px 10px 24px"},
	"title": {"margin:0 0 12px 0", font, "font-size:19px", headLine, "font-weight:700", inkColor, wraps},
	"group": {"margin:18px 0 6px 0", font, bodySize, headLine, "font-weight:700", inkColor},
	"text":  {"margin:0 0 12px 0", font, bodySize, bodyLine, inkColor, wraps},
	"quote": {blockGap, quotePad, quoteRule, font, bodySize, bodyLine, softColor, wraps},
	"typed": {
		blockGap, quotePad, quoteRule, font, bodySize, bodyLine,
		softColor, wraps, "white-space:pre-line",
	},
	"code": {
		blockGap, "padding:10px 12px", mutedFill, "border:1px solid {border}", "border-radius:4px",
		mono, smallSize, bodyLine, inkColor, "white-space:pre-wrap", wraps,
	},
	"item":  {"padding:9px 0", ruleAbove},
	"row":   {"margin:0", "padding:2px 0", font, bodySize, bodyLine, inkColor, wraps},
	"extra": {"margin:0", font, bodySize, bodyLine, softColor, wraps},
	"note":  {smallSize, "color:{muted-foreground}"},
	"press": {"margin:18px 0"},
	// Outlook leaves out the padding of a link, so the cell round it says it.
	"plate": {"border-radius:6px", "background-color:{primary}", "mso-padding-alt:11px 20px"},
	"button": {
		"display:inline-block", "padding:11px 20px", "border-radius:6px", "background-color:{primary}",
		font, bodySize, bodyLine, "font-weight:600", "color:{primary-foreground}", "text-decoration:none",
	},
	"link":  {"color:{link}"},
	"foot":  {"padding:14px 24px 16px 24px", ruleAbove},
	"small": {"margin:0 0 6px 0", font, smallSize, bodyLine, "color:{muted-foreground}", wraps},
}

var (
	partName  = regexp.MustCompile(`\[\[([a-z]+)\]\]`)
	colorName = regexp.MustCompile(`\{([a-z-]+)\}`)
)

// painted writes a declaration with its colors, and reports whether it has any.
func painted(declaration string, dark bool) (css string, colored bool, err error) {
	css = colorName.ReplaceAllStringFunc(declaration, func(m string) string {
		colored = true
		name := m[1 : len(m)-1]
		for _, c := range pageframe.Colors() {
			if c.Name != name {
				continue
			}
			value := c.Light
			if dark {
				value = c.Dark
			}
			hex, badColor := hex(value)
			if badColor != nil {
				err = badColor
			}
			return hex
		}
		err = fmt.Errorf("the portal has no color %q", name)
		return m
	})
	return css, colored, err
}

// attributes are the attributes of an element that is the named part.
func attributes(name string) (string, error) {
	declarations, ok := parts[name]
	if !ok {
		return "", fmt.Errorf("an email has no part %q", name)
	}
	var b strings.Builder
	for _, d := range declarations {
		css, _, err := painted(d, false)
		if err != nil {
			return "", err
		}
		_, _ = b.WriteString(css + ";")
	}
	return `style="` + b.String() + `" class="mf-` + name + `"`, nil
}

// expand writes each part a template source names as its attributes.
func expand(source string) (string, error) {
	var failed error
	out := partName.ReplaceAllStringFunc(source, func(m string) string {
		attrs, err := attributes(m[2 : len(m)-2])
		if err != nil {
			failed = err
		}
		return attrs
	})
	return out, failed
}

// written are the elements of a message a person wrote in markdown, which no
// template draws: their styles are in the style sheet alone.
var written = []struct {
	of           string
	declarations []string
}{
	{".mf-text a,.mf-quote a", []string{"color:{link}"}},
	{".mf-text table", []string{"border-collapse:collapse", "width:100%", blockGap, "font-size:14px"}},
	{".mf-text th,.mf-text td", []string{"padding:6px 10px", "border:1px solid {border}", "text-align:left"}},
	{".mf-text th", []string{mutedFill}},
	{".mf-text pre", []string{"padding:10px 12px", mutedFill, "border:1px solid {border}", "white-space:pre-wrap", smallSize}},
	{".mf-text blockquote", []string{blockGap, quotePad, quoteRule, softColor}},
	{".mf-text h1,.mf-text h2,.mf-text h3", []string{"margin:18px 0 6px 0", "font-size:16px", headLine}},
}

// phone is how an email is drawn on a narrow screen.
const phone = "@media (max-width:599px){.mf-head,.mf-main,.mf-foot{padding-left:16px!important;padding-right:16px!important}" +
	".mf-press{width:100%}.mf-button{display:block!important;text-align:center}.mf-code,.mf-text pre{font-size:14px!important}" +
	".mf-row a,.mf-brand{display:inline-block!important;padding:12px 0!important}.mf-small{line-height:1.7!important}}"

// styleSheet holds what an attribute cannot: the dark colors, the elements of a
// written message, and a narrow screen.
func styleSheet() (string, error) {
	var light, dark strings.Builder
	add := func(selector string, declarations []string, inline bool) error {
		var plain strings.Builder
		for _, d := range declarations {
			css, colored, err := painted(d, false)
			if err != nil {
				return err
			}
			_, _ = plain.WriteString(css + ";")
			if !colored {
				continue
			}
			if css, _, err = painted(d, true); err != nil {
				return err
			}
			_, _ = dark.WriteString(selector + "{" + css + "!important}")
		}
		if !inline {
			_, _ = light.WriteString(selector + "{" + strings.TrimSuffix(plain.String(), ";") + "}")
		}
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		if err := add(".mf-"+name, parts[name], true); err != nil {
			return "", err
		}
	}
	for _, w := range written {
		if err := add(w.of, w.declarations, false); err != nil {
			return "", err
		}
	}
	return ":root{color-scheme:light dark;supported-color-schemes:light dark}" + light.String() +
		".mf-quote p{margin:0 0 8px 0}" +
		".mf-text>:first-child,.mf-quote>:first-child{margin-top:0}.mf-text>:last-child,.mf-quote>:last-child{margin-bottom:0}" +
		phone + "@media (prefers-color-scheme: dark){" + dark.String() + "}", nil
}

// Email is one email as it is drawn. Every field but Body is optional.
type Email struct {
	Subject string
	// Pre is what a mail program shows after the subject in its list.
	Pre string
	// Name is the deployment's, and URL where it leads.
	Name, URL string
	// LogoCID is the Content-ID of the logo sent with the message. A program
	// that blocks pictures shows Name for it.
	LogoCID string
	// Why says why the reader gets the email. PrefsURL and UnsubURL are where
	// they stop it, and StopWords the words of the second when it stands alone.
	Why                  string
	PrefsURL, UnsubURL   string
	StopWords            string
	TermsURL, PrivacyURL string
	// About describes the platform, and Help is whom to ask.
	About, Help string
	// RunBy names who provides the deployment.
	RunBy, RunByURL string
	// Body is what the message's template is executed with.
	Body any
}

// HelpHref is where Help leads.
func (e Email) HelpHref() string { return pageframe.ContactHref(e.Help) }

// Frame is an email's parsed template.
type Frame struct{ tmpl *template.Template }

// Parse reads an email whose message is the html/template source body.
func Parse(body string) (*Frame, error) {
	css, err := styleSheet()
	if err != nil {
		return nil, err
	}
	t := template.New("email")
	for _, part := range []struct{ name, source string }{{"frame", frameHTML}, {"css", css}, {"body", body}} {
		source, err := expand(part.source)
		if err != nil {
			return nil, fmt.Errorf("reading the %s of an email: %w", part.name, err)
		}
		if _, err := t.New(part.name).Parse(source); err != nil {
			return nil, fmt.Errorf("reading the %s of an email: %w", part.name, err)
		}
	}
	return &Frame{tmpl: t.Lookup("frame")}, nil
}

// Execute writes the email's HTML.
func (f *Frame) Execute(w io.Writer, e Email) error {
	if err := f.tmpl.Execute(w, e); err != nil {
		return fmt.Errorf("drawing the email: %w", err)
	}
	return nil
}

// The arithmetic of a hue, a saturation and a lightness: twelve steps round the
// hue, and where on them each of a color's three parts starts.
const (
	percent    = 100
	hueDegrees = 30
	hueSteps   = 12
	redStep    = 0
	greenStep  = 8
	blueStep   = 4
)

// hex writes a color of the portal as #rrggbb, which every mail program reads.
func hex(hsl string) (string, error) {
	var h, s, l float64
	if _, err := fmt.Sscanf(hsl, "%f %f%% %f%%", &h, &s, &l); err != nil {
		return "", fmt.Errorf("reading the color %q: %w", hsl, err)
	}
	s, l = s/percent, l/percent
	reach := s * math.Min(l, 1-l)
	channel := func(n float64) int {
		k := math.Mod(n+h/hueDegrees, hueSteps)
		return int(math.Round(255 * (l - reach*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1)))))
	}
	return fmt.Sprintf("#%02x%02x%02x", channel(redStep), channel(greenStep), channel(blueStep)), nil
}
