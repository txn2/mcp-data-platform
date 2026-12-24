package appidentity

import (
	"net/http"
	"net/url"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
)

// view is one page a person sees on the application's address while signing
// in or out: what happened, in a sentence, and where to go next.
type view struct {
	Host, Heading, Message, LinkText, Link string
}

var viewPage = pageframe.New(`<h1>{{.Heading}}</h1>
<p>{{.Message}}</p>
{{if .Link}}<div class="actions"><a class="btn" href="{{.Link}}">{{.LinkText}}</a></div>{{end}}
`)

// pagePolicy lets the page draw itself and nothing else.
const pagePolicy = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// rootPath is where a link back to the site starts a sign-in from.
const rootPath = "/"

func page(w http.ResponseWriter, status int, v view) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", pagePolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = viewPage.Execute(w, pageframe.Page{Title: v.Heading, Brand: pageframe.Brand{Name: v.Host}, Body: v})
}

func viewRefused(message string, t Target) view {
	return view{Host: t.Host, Heading: "You could not be signed in", Message: message, LinkText: "Try again", Link: StartURL(rootPath)}
}

func viewInvalidLink(t Target) view {
	return view{
		Host: t.Host, Heading: "This sign-in link is no longer valid",
		Message: "It expired or was already used. Start again from the site.", LinkText: "Sign in", Link: StartURL(rootPath),
	}
}

func viewSignedOut(t Target) view {
	return view{
		Host: t.Host, Heading: "You are signed out", Message: "You may still be signed in at your organization's sign-in page.",
		LinkText: "Sign in again", Link: StartURL(rootPath),
	}
}

func viewNoProvider(t Target) view {
	return view{
		Host: t.Host, Heading: "Sign-in is not set up here",
		Message: "This address's application environment names no identity provider.",
	}
}

func viewUnreachable(issuer string) view {
	msg := "The identity provider could not be reached. Try again in a moment."
	if u, err := url.Parse(issuer); err == nil && u.Host != "" {
		msg = u.Host + " could not be reached. Try again in a moment."
	}
	return view{Heading: "You could not be signed in", Message: msg, LinkText: "Try again", Link: StartURL(rootPath)}
}
