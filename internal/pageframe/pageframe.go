// Package pageframe draws the pages the server serves to people who may have
// no account: a shared link's sign-in, a refusal, an application's consent,
// stopping emails, a site's sign-in and offline page (#3289). It holds the
// frame, the message card, the small parts a card is built from, and the
// colors and type of the portal (ui/src/theme.css), which the emails, the
// public viewers and the form page take from here too.
//
// A page needs no script to be read or used, and asks no other host for
// anything but the deployment's own logos. Its Content-Security-Policy stays
// with the package that serves it, because each page's differs. Every value a
// page is given is escaped by html/template, except the logo markup in Brand,
// which is the operator's own.
//
// What a card's template can use:
//
//	h1, p              the message; class "quiet" for what matters less,
//	                   "mono" for an address, "lines" to keep line breaks
//	.note, .note.info  a warning, or news, about what just happened
//	.at                the address the person is at, under the heading
//	dl.facts           names and values, each pair in a div
//	details.fold       something to open in place, under its summary
//	.way               one of several ways on, with an h2
//	.field             a label, its input and a hint
//	.actions           the buttons, which may each be in a form of their own
//	.btn, .btn.primary a button or a link that acts; at most one is primary
package pageframe

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"strings"
)

//go:embed frame.html
var frameHTML string

//go:embed frame.css
var frameCSS string

//go:embed card.css
var cardCSS string

// Brand is who a page is from. Every field is optional; a page with no name
// and no logo has no header.
type Brand struct {
	// Name is the deployment's name, or the address a page is served on.
	Name string
	// URL is where the name leads.
	URL string
	// Logo is the operator's logo markup, from Markup.
	Logo template.HTML
	// LogoLight and LogoDark are the addresses of a logo for each theme, used
	// when Logo is empty.
	LogoLight, LogoDark string
	// RunBy names who runs the deployment, in the footer.
	RunBy     string
	RunByURL  string
	RunByLogo template.HTML
	// Help is an email address or a web address to ask for help at.
	Help       string
	TermsURL   string
	PrivacyURL string
}

// HasFoot reports whether the brand has anything for the footer.
func (b Brand) HasFoot() bool {
	return b.RunBy != "" || b.RunByLogo != "" || b.Help != "" || b.TermsURL != "" || b.PrivacyURL != ""
}

// longName is the most characters of a name the header shows at once; a longer
// one is folded.
const longName = 70

// ShortName is the start of a name too long for the header, "" for one that
// is not.
func (b Brand) ShortName() string {
	const shown = 60
	r := []rune(b.Name)
	if len(r) <= longName {
		return ""
	}
	return strings.TrimRight(string(r[:shown]), " ,") + "…"
}

// HelpHref is where Help leads.
func (b Brand) HelpHref() string { return ContactHref(b.Help) }

// ContactHref is the link for a help contact: mailto: for an address, the URL
// itself for http(s), and "" for anything else, which is shown as text.
func ContactHref(contact string) string {
	if strings.HasPrefix(contact, "http://") || strings.HasPrefix(contact, "https://") {
		return contact
	}
	if strings.Contains(contact, "@") {
		return "mailto:" + contact
	}
	return ""
}

// Markup marks an operator's logo markup as HTML, the one value of a page
// that is not escaped. It takes markup from the deployment's configuration
// and must never be given anything a request or a person's record holds.
func Markup(operatorLogo string) template.HTML {
	return template.HTML(operatorLogo) // #nosec G203 -- operator-provided logo markup from config, not user input
}

// CardCSS is the look of a card and what stands in it, for a page that has a
// card beside parts of its own.
func CardCSS() string { return cardCSS }

// WithTheme defines the template "theme", ThemeCSS, for a page that draws its
// own document: a viewer or a form. It is included in a style element.
func WithTheme(t *template.Template) *template.Template {
	template.Must(t.New("theme").Parse(ThemeCSS()))
	return t
}

// Page is one page as it is served.
type Page struct {
	// Title is the whole browser title.
	Title string
	Brand Brand
	// Body is what the card's template is executed with.
	Body any
}

// Frame is a page's parsed template.
type Frame struct {
	tmpl *template.Template
	// style is the policy source of its style element.
	style string
}

// New parses a page whose card is the html/template source card. The source
// may define a template named "head" for elements of its own in the document's
// head. It panics when the source does not parse, as template.Must does: it is
// meant for a package variable.
func New(card string) *Frame {
	return parse(`<section class="card">{{template "card" .}}</section>`, card, ThemeCSS()+frameCSS+cardCSS)
}

// NewWide parses a page that fills the frame with its own content, main, and
// brings its own style for it: a shared asset, a collection. main may define
// "head" as a card may, and "bar" for what stands at the end of the header.
func NewWide(main string) *Frame { return parse(main, "", ThemeCSS()+frameCSS) }

func parse(main, card, css string) *Frame {
	t := template.Must(template.New("frame").Parse(frameHTML))
	for _, slot := range []string{"head", "bar"} {
		template.Must(t.New(slot).Parse(""))
	}
	template.Must(t.New("css").Parse(css))
	template.Must(t.New("card").Parse(card))
	template.Must(t.New("main").Parse(main))
	return &Frame{tmpl: t, style: styleSource(css)}
}

// Execute writes the page.
func (f *Frame) Execute(w io.Writer, p Page) error {
	if err := f.tmpl.Execute(w, p); err != nil {
		return fmt.Errorf("drawing the page: %w", err)
	}
	return nil
}
