package sitecards

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/refnumber"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// App are the pages an application's own address shows in place of it
// (#3537), under the application's name.
type App struct {
	pages *Pages
	name  string
}

// Of are the pages of the application name. OnceMore and the others of a
// site's address that do not say "site" are drawn under its name too.
func (p *Pages) Of(name string) App {
	c := &Pages{From: p.from().ForApplication(name)}
	if p != nil {
		c.PortalURL = p.PortalURL
	}
	return App{pages: c, name: name}
}

// Refuse answers a browser with a page, and a program with what plain writes.
func (a App) Refuse(w http.ResponseWriter, r *http.Request, status int, c pageframe.Card, plain func()) {
	a.pages.Refuse(w, r, status, c, plain)
}

// Failure is something that went wrong on the platform's side.
type Failure struct {
	// Status is the answer's, and What was being done, for the log.
	Status int
	What   string
	Err    error
}

// Fault answers what went wrong on the platform's side, as Pages.Fault does.
func (a App) Fault(w http.ResponseWriter, r *http.Request, f Failure, plain func()) {
	if !pageframe.WantsPage(r) || reqlog.CallerGone(r, f.Err) {
		reqlog.Failed(r, f.What, f.Err)
		plain()
		return
	}
	a.pages.Show(w, f.Status, pageframe.Card{
		Heading: "This application is temporarily unavailable", At: r.Host, Lines: say(ourFault),
		Actions: again(r), More: []pageframe.Line{a.pages.from().FaultLine(refnumber.Fault(r, f.What, f.Err))},
	})
}

// NoAccess is for somebody signed in whom the application does not admit;
// other is where another account is chosen. An empty email is one that is not
// known here.
func (a App) NoAccess(host, email, other string) pageframe.Card {
	who := pageframe.Say("You are signed in as ", pageframe.Bold(email), ". This account does not have access to "+a.name+".")
	if email == "" {
		who = pageframe.Say("The account you are signed in with does not have access to " + a.name + ".")
	}
	c := pageframe.Card{
		Heading: "You do not have access to this application", At: host,
		Lines: []pageframe.Line{who, pageframe.Say("Contact the person who shared it with you.")},
	}
	if other != "" {
		c.Actions = []pageframe.Action{{Label: otherAccount, Href: other}}
	}
	return c
}

// NoSignIn is an application that signs nobody in.
func (a App) NoSignIn(host string) pageframe.Card {
	return pageframe.Card{
		Heading: "Sign-in is not available", At: host,
		Lines: []pageframe.Line{append(pageframe.Say("Sign-in has not been set up for "+a.name+". "),
			a.pages.from().HelpLine("and include the address above.", "Contact the person who sent you the address.")...)},
	}
}

// OnceMore is a sign-in that did not finish.
func (a App) OnceMore(host, target string) pageframe.Card { return a.pages.OnceMore(host, target) }

// NoPage is an address the application has no page at.
func (App) NoPage(host string) pageframe.Card {
	return pageframe.Card{
		Heading: "Page not found", At: host,
		Lines:   say("The application has no page at this address. The link may be out of date."),
		Actions: []pageframe.Action{{Label: toFirstPage, Href: firstPage, Primary: true}},
	}
}

// Busy is an application asked for more often than it answers.
func (App) Busy(r *http.Request) pageframe.Card {
	return pageframe.Card{Heading: "This application is busy", At: r.Host, Lines: say("It is receiving too many requests. Try again in a moment."), Actions: again(r)}
}

// Seen is what is known of who asked for a page an application does not give.
type Seen struct {
	// Email is who is signed in, "" for nobody, and Other where another
	// account is chosen.
	Email, Other string
	// NoSignIn is a refusal because the application signs nobody in.
	NoSignIn bool
}

// Instead draws the page for a status in place of what a browser asked for, and
// reports false for a status that has none.
func (a App) Instead(w http.ResponseWriter, r *http.Request, status int, why error, seen Seen) bool {
	var c pageframe.Card
	switch host := site.NormalizeHost(r.Host); {
	case seen.NoSignIn:
		c = a.NoSignIn(host)
	case status == http.StatusNotFound:
		c = a.NoPage(host)
	case status == http.StatusForbidden:
		c = a.NoAccess(host, seen.Email, seen.Other)
	case status == http.StatusTooManyRequests:
		c = a.Busy(r)
	case status >= http.StatusInternalServerError:
		a.Fault(w, r, Failure{Status: status, What: "pages: an application's page could not be served", Err: why}, func() {})
		return true
	default:
		return false
	}
	a.Refuse(w, r, status, c, func() {})
	return true
}
