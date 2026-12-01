package appidentity

import (
	"html/template"
	"net/http"
	"net/url"
)

// view is one page a person sees on the application's address while signing
// in or out: what happened, in a sentence, and where to go next.
type view struct {
	Host, Heading, Message, LinkText, Link, Note string
}

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Heading}}</title>
<style>body{margin:0;font-family:system-ui,sans-serif;background:#f1f5f9;color:#0f172a}
main{max-width:32rem;margin:12vh auto;background:#fff;border:1px solid #e2e8f0;border-radius:10px;padding:1.5rem}
h1{font-size:1.25rem;margin:0 0 .75rem}p{line-height:1.5}.host,.note{font-size:.8rem;color:#475569}a{color:#1d4ed8}</style>
</head><body><main><p class="host">{{.Host}}</p><h1>{{.Heading}}</h1><p>{{.Message}}</p>
{{if .Link}}<p><a href="{{.Link}}">{{.LinkText}}</a></p>{{end}}{{if .Note}}<p class="note">{{.Note}}</p>{{end}}</main></body></html>`))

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
	_ = pageTemplate.Execute(w, v)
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
