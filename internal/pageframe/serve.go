package pageframe

import (
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Deployment is who the pages are from and where their times are read.
type Deployment struct {
	Brand Brand
	// Images are the sources a page's policy admits under img-src for the
	// brand's logos (branding.ImageSources).
	Images []string
	// Zone is the deployment's time zone; nil is UTC.
	Zone *time.Location
	// Portal is where the portal opens: a path, or its whole address for a
	// page served at another one.
	Portal string
}

// Name is the deployment's name, or the platform's where it has none.
func (d Deployment) Name() string {
	if d.Brand.Name == "" {
		return DefaultName
	}
	return d.Brand.Name
}

// DefaultName is what a deployment without a name is called.
const DefaultName = "MCP Data Platform"

// ForApplication is the deployment as the pages of an application's own
// address show it: its readers know the application, not the platform, so its
// name stands where the logo is elsewhere, and only the help line is under it.
func (d Deployment) ForApplication(name string) Deployment {
	return Deployment{Brand: Brand{Name: name, Help: d.Brand.Help}, Zone: d.Zone, Portal: d.Portal}
}

// HelpLine is "Write to <help> <then>", or otherwise when the deployment names
// nobody to ask.
func (d Deployment) HelpLine(then, otherwise string) Line {
	if d.Brand.Help == "" {
		return Say(otherwise)
	}
	return Say("Write to ", Bold(d.Brand.Help), " "+then)
}

// FaultLine asks for the number of a fault, which the log carries too
// (internal/refnumber).
func (d Deployment) FaultLine(number string) Line {
	n := Span{Text: number, Bold: true, Mono: true}
	if d.Brand.Help == "" {
		return Say("If the problem continues, contact support with this reference number: ", n, ".")
	}
	return Say("If the problem continues, contact us with this reference number: ", n, ".")
}

// WantsPage reports whether a browser opened the address in a window, which is
// answered with a page. A program, and a picture or a file that a page loads,
// gets what it always got.
func WantsPage(r *http.Request) bool {
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return false
	}
	dest := r.Header.Get("Sec-Fetch-Dest")
	return dest == "" || dest == "document"
}

// Policy is what a page may do beyond drawing itself.
type Policy struct {
	// Images are sources of pictures, and Forms where its forms may lead,
	// 'self' among them when they post here.
	Images, Forms []string
}

// selfSource is this origin in a policy.
const selfSource = "'self'"

// CSP is the page's Content-Security-Policy: its own style, by its hash, no
// script, no frame around it, and what p adds.
func (f *Frame) CSP(p Policy) string {
	forms := "'none'"
	if len(p.Forms) > 0 {
		forms = strings.Join(p.Forms, " ")
	}
	return "default-src 'none'; style-src " + f.style + "; img-src " + strings.Join(append([]string{"data:"}, p.Images...), " ") +
		"; form-action " + forms + "; base-uri 'none'; frame-ancestors 'none'"
}

// styleSource is the policy's source for the frame's style element.
func styleSource(css string) string {
	sum := sha256.Sum256([]byte(css))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// markupStyles reports whether a logo's markup carries a style of its own,
// which a hash does not admit.
func markupStyles(b Brand) bool {
	for _, m := range []string{string(b.Logo), string(b.RunByLogo)} {
		if strings.Contains(m, "style") {
			return true
		}
	}
	return false
}

// Serve writes p, in the brand of d and with its name after the title, with the
// headers every one of these pages has: nothing stores it, frames it or learns
// its address. forms are what its forms may lead to beside this origin.
func (f *Frame) Serve(w http.ResponseWriter, status int, d Deployment, p Page, forms ...string) {
	policy := f.CSP(Policy{Images: d.Images, Forms: slices.Concat([]string{selfSource}, forms)})
	if markupStyles(d.Brand) {
		policy = strings.Replace(policy, f.style, "'unsafe-inline'", 1)
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", policy)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	// Not no-referrer: a form's Origin would be null, and its own check of
	// where it came from would refuse it.
	h.Set("Referrer-Policy", "same-origin")
	p.Brand = d.Brand
	if p.Brand.Name == "" && p.Brand.Logo == "" && p.Brand.LogoLight == "" {
		p.Brand.Name = DefaultName
	}
	if name := p.Brand.Name; name != "" {
		p.Title += " - " + name
	}
	w.WriteHeader(status)
	if err := f.Execute(w, p); err != nil {
		slog.Warn("drawing a page failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}

// Show writes a card.
func Show(w http.ResponseWriter, status int, d Deployment, c Card) {
	Cards.Serve(w, status, d, Page{Title: c.Heading, Body: c})
}
