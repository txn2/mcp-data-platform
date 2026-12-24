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
	bodySize  = "font-size:15px"
	bodyLine  = "line-height:1.5"
	ruleAbove = "border-top:1px solid {border}"
)

// parts are the styles an element can take. A color is named in braces.
var parts = map[string][]string{
	"body":  {"margin:0", "padding:0", "background-color:{background}"},
	"page":  {"background-color:{background}"},
	"card":  {"max-width:600px", "width:100%", "background-color:{card}", "border:1px solid {border}", "border-radius:8px"},
	"head":  {"padding:16px 24px", "border-bottom:1px solid {border}"},
	"brand": {font, "font-size:17px", "font-weight:700", inkColor, "text-decoration:none"},
	"main":  {"padding:22px 24px 10px 24px"},
	"title": {"margin:0 0 12px 0", font, "font-size:19px", "line-height:1.3", "font-weight:700", inkColor},
	"text":  {"margin:0 0 12px 0", font, bodySize, bodyLine, inkColor},
	"quote": {"margin:0 0 14px 0", "padding:2px 0 2px 12px", "border-left:3px solid {input}", font, bodySize, bodyLine, "color:{soft-foreground}"},
	"item":  {"padding:12px 0 6px 0", ruleAbove},
	"button": {
		"display:inline-block", "margin:4px 0 12px 0", "padding:12px 20px", "border-radius:6px", "background-color:{primary}",
		font, bodySize, "line-height:1.4", "font-weight:600", "color:{primary-foreground}", "text-decoration:none",
	},
	"link":  {"color:{link}"},
	"foot":  {"padding:14px 24px 12px 24px", ruleAbove},
	"small": {"margin:0 0 6px 0", font, "font-size:13px", bodyLine, "color:{muted-foreground}"},
	"about": {
		"margin:14px 0 0 0", "padding-top:12px", ruleAbove,
		font, "font-size:13px", bodyLine, "color:{muted-foreground}",
	},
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

// styleSheet holds what an attribute cannot: the dark colors, and the links and
// outer margins of a message a person wrote, whose elements no template draws.
func styleSheet() (string, error) {
	light, _, err := painted("color:{link}", false)
	if err != nil {
		return "", err
	}
	const written = ".mf-text a,.mf-quote a"
	var dark strings.Builder
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		for _, d := range parts[name] {
			css, colored, err := painted(d, true)
			if err != nil {
				return "", err
			}
			if colored {
				_, _ = dark.WriteString(".mf-" + name + "{" + css + "!important}")
			}
		}
	}
	link, _, err := painted("color:{link}", true)
	if err != nil {
		return "", err
	}
	return ":root{color-scheme:light dark;supported-color-schemes:light dark}" + written + "{" + light + "}" +
		".mf-text>:first-child,.mf-quote>:first-child{margin-top:0}.mf-text>:last-child,.mf-quote>:last-child{margin-bottom:0}" +
		"@media (prefers-color-scheme: dark){" + dark.String() + written + "{" + link + "!important}}", nil
}

// Email is one email as it is drawn. Every field but Body is optional.
type Email struct {
	Subject string
	// Name is the deployment's, and URL where it leads.
	Name, URL string
	// LogoCID is the Content-ID of the logo sent with the message. A program
	// that blocks pictures shows Name for it.
	LogoCID string
	// PrefsURL and UnsubURL are where the reader stops these emails.
	PrefsURL, UnsubURL   string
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
