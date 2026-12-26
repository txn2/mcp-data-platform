package epformpage

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/refnumber"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// What is served in place of a form (#3537): a page for a browser, in a frame
// too, and for a program the text it always got.

// from is who the pages are from.
func (h *Handler) from() pageframe.Deployment {
	if h.From == nil {
		return pageframe.Deployment{Portal: "/portal/"}
	}
	return h.From()
}

// instead answers with card, or with text where no browser asked. A frame gets
// the card alone, which any page may show: it names nothing and leads nowhere
// but back to the form.
func (h *Handler) instead(w http.ResponseWriter, r *http.Request, status int, text string, card func(d pageframe.Deployment) pageframe.Card) {
	d := h.from()
	switch {
	case pageframe.WantsPage(r):
		pageframe.Show(w, status, d, card(d))
	case framed(r) && strings.Contains(r.Header.Get("Accept"), "text/html"):
		c := card(d)
		var buf bytes.Buffer
		if err := pageframe.Cards.Execute(&buf, pageframe.Page{Title: c.Heading, Body: c}); err != nil {
			http.Error(w, text, status)
			return
		}
		h.head(w, r, nil)
		w.WriteHeader(status)
		// #nosec G705 -- the frame's own template, executed with html/template
		_, _ = w.Write(buf.Bytes())
	default:
		http.Error(w, text, status)
	}
}

// noForm answers for an address with no form. A form that was turned off reads
// the same as one that never was.
func (h *Handler) noForm(w http.ResponseWriter, r *http.Request) {
	h.instead(w, r, http.StatusNotFound, "No form answers at this address.", func(pageframe.Deployment) pageframe.Card {
		return pageframe.Card{Heading: "Form not found", Lines: []pageframe.Line{
			pageframe.Say("It may be closed, or the address is not correct."), pageframe.Say("Contact the person who sent you the link."),
		}}
	})
}

// noPreview answers for a preview that ended or never was.
func (h *Handler) noPreview(w http.ResponseWriter, r *http.Request) {
	h.instead(w, r, http.StatusNotFound, "This preview does not exist or has expired. Open a new one from the script's page.", func(d pageframe.Deployment) pageframe.Card {
		return pageframe.Card{
			Heading: "This preview has expired",
			Lines:   []pageframe.Line{pageframe.Say("Previews are available for a short time only."), pageframe.Say("Open a new preview from the page of the automation.")},
			Actions: []pageframe.Action{{Label: "Go to Automations", Href: d.Portal + automationsPath, Primary: true}},
		}
	})
}

// broken answers for a form the platform could not read or show.
func (h *Handler) broken(w http.ResponseWriter, r *http.Request, text string, err error) {
	reqlog.Failed(r, "form page: "+text, err)
	h.instead(w, r, http.StatusInternalServerError, text, func(d pageframe.Deployment) pageframe.Card {
		return pageframe.Card{
			Heading: "This form is temporarily unavailable",
			Lines:   []pageframe.Line{pageframe.Say("Something went wrong on our side."), pageframe.Say("Try again in a few minutes.")},
			Actions: []pageframe.Action{{Label: "Try again", Href: r.URL.RequestURI(), Primary: true}},
			More:    []pageframe.Line{d.FaultLine(refnumber.Fault(r, text, err))},
		}
	})
}
