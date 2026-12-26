// Package sitecards are the pages a site's own address shows a person in
// place of the site (#3535, #3537): to somebody it does not open for, while it
// is closed, and where nothing is.
package sitecards

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/refnumber"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/timewords"
)

// Pages draws them. A nil one draws pages of a deployment without a name.
type Pages struct {
	// From is who the pages are from. Its logo is in the page itself: a site's
	// address loads nothing from the portal's.
	From pageframe.Deployment
	// PortalURL is the portal's address, "" for a deployment that has none.
	PortalURL string
}

// AccountParam is the parameter of a sign-in that is not the one the browser
// has: OtherAccount asks which account to use, and Again reads the same one
// anew.
const (
	AccountParam = "account"
	OtherAccount = "other"
	Again        = "again"
)

// The labels more than one page has.
const (
	tryAgain     = "Try again"
	otherAccount = "Use another account"
	toFirstPage  = "Go to home page"
	ourFault     = "Something went wrong on our side. Try again in a few minutes."
	notYet       = "The site has not been published yet. Try again later or contact the person who sent you the link."
)

// firstPage is the address of the first page of a site or an application.
const firstPage = "/"

func (p *Pages) from() pageframe.Deployment {
	if p == nil {
		return pageframe.Deployment{}
	}
	return p.From
}

// Portal is an address in the portal, "" without one.
func (p *Pages) Portal(path string) string {
	if p == nil || p.PortalURL == "" {
		return ""
	}
	return strings.TrimSuffix(p.PortalURL, "/") + path
}

// Show writes a page.
func (p *Pages) Show(w http.ResponseWriter, status int, c pageframe.Card) {
	pageframe.Show(w, status, p.from(), c)
}

// Refuse answers a browser with a page, and a program with what plain writes.
func (p *Pages) Refuse(w http.ResponseWriter, r *http.Request, status int, c pageframe.Card, plain func()) {
	h := w.Header()
	h.Add("Vary", "Accept")
	h.Add("Vary", "Sec-Fetch-Dest")
	if !pageframe.WantsPage(r) {
		plain()
		return
	}
	h.Set("X-Robots-Tag", "noindex")
	p.Show(w, status, c)
}

// Fault answers what went wrong on the platform's side: a page with a number
// that the log carries too, and to a program what plain writes.
func (p *Pages) Fault(w http.ResponseWriter, r *http.Request, f Failure, plain func()) {
	if !pageframe.WantsPage(r) || reqlog.CallerGone(r, f.Err) {
		reqlog.Failed(r, f.What, f.Err)
		plain()
		return
	}
	p.Show(w, f.Status, pageframe.Card{
		Heading: "This page is temporarily unavailable", At: r.Host, Lines: say(ourFault),
		Actions: again(r), More: []pageframe.Line{p.from().FaultLine(refnumber.Fault(r, f.What, f.Err))},
	})
}

func say(lines ...string) []pageframe.Line {
	out := make([]pageframe.Line, len(lines))
	for i, l := range lines {
		out[i] = pageframe.Say(l)
	}
	return out
}

func again(r *http.Request) []pageframe.Action {
	return []pageframe.Action{{Label: tryAgain, Href: Back(r), Primary: true}}
}

// Back is the address r asked for, to be asked for again: the site's first
// page after something that was sent.
func Back(r *http.Request) string {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return firstPage
	}
	return (&url.URL{Path: firstPage + strings.TrimLeft(r.URL.Path, "/"), RawQuery: r.URL.RawQuery}).String()
}

// SignIn is the way to a sign-in that returns to target; account is
// OtherAccount, Again or "".
func SignIn(path, target, account string) string {
	q := url.Values{"path": {target}}
	if account != "" {
		q.Set(AccountParam, account)
	}
	return path + "?" + q.Encode()
}

// NotSaved is for something sent after the sign-in had ended.
func (*Pages) NotSaved(host, signIn string) pageframe.Card {
	return pageframe.Card{
		Warn:    pageframe.Say(pageframe.Bold("Your entries were not saved"), " because your session had expired."),
		Heading: "Sign in to continue", At: host,
		Lines: say("To keep your entries, go back one page and copy them before you sign in.",
			"Then sign in and submit them again."),
		Actions: []pageframe.Action{{Label: "Sign in", Href: signIn, Primary: true}},
	}
}

// Visitor is somebody signed in whom the site does not open for.
type Visitor struct {
	Host, Email string
	// Target is the page they wanted, and SignInPath and AskPath the site's
	// own addresses for signing in and for asking.
	Target, SignInPath, AskPath string
	// MayAsk offers asking for access.
	MayAsk bool
	// Problem is why what they wrote was not sent.
	Problem string
}

func (v Visitor) other(primary bool) pageframe.Action {
	return pageframe.Action{Label: otherAccount, Href: SignIn(v.SignInPath, v.Target, OtherAccount), Primary: primary}
}

// Asked is what came of asking before.
type Asked struct {
	// Since is when the request that waits was made, nil for none.
	Since *time.Time
	// TooOften is true for somebody who asked as often as a day allows.
	TooOften bool
}

// Refused is what somebody the site does not open for reads: how to ask, or
// what came of asking. just is true on the page after they asked.
func (p *Pages) Refused(v Visitor, before Asked, just bool, now time.Time) pageframe.Card {
	switch {
	case before.Since != nil && just:
		return p.Asked(v)
	case before.Since != nil:
		return p.Waiting(v, *before.Since, now)
	case before.TooOften:
		return p.AskedTooOften(v)
	}
	return p.NoAccess(v)
}

// NoAccess refuses them. It names neither the site nor its owner: only the
// address, which they have.
func (*Pages) NoAccess(v Visitor) pageframe.Card {
	c := pageframe.Card{
		Heading: "You do not have access to this site", At: v.Host, Ask: v.MayAsk,
		Lines: []pageframe.Line{pageframe.Say("You are signed in as ", pageframe.Bold(v.Email), ". The site has not been shared with this account.")},
	}
	if v.Email == "" {
		c.Lines = say("The site has not been shared with the account you are signed in with.")
	}
	if !v.MayAsk {
		c.Lines = append(c.Lines, pageframe.Say("Ask the person who sent you the link to share it with this account."))
	}
	if v.Problem != "" {
		c.Warn = pageframe.Say(v.Problem)
	}
	if v.MayAsk {
		c.Actions = append(c.Actions, pageframe.Action{
			Label: "Request access", Post: v.AskPath, Fields: []pageframe.Field{{Name: "path", Value: v.Target}}, Primary: true,
		})
	}
	c.Actions = append(c.Actions, v.other(!v.MayAsk))
	return c
}

// Asked says that their request was sent.
func (p *Pages) Asked(v Visitor) pageframe.Card {
	c := pageframe.Card{
		Heading: "Request sent", At: v.Host,
		Lines: []pageframe.Line{
			pageframe.Say("The owner of the site has been notified. The decision will be sent to ", pageframe.Bold(v.Email), " and to your Inbox in "+p.from().Name()+"."),
			pageframe.Say("You can close this page."),
		},
	}
	if to := p.Portal("/portal/"); to != "" {
		c.Actions = []pageframe.Action{{Label: "Go to " + p.from().Name(), Href: to}}
	}
	return c
}

// Waiting is a request of theirs that nobody answered yet.
func (p *Pages) Waiting(v Visitor, since, now time.Time) pageframe.Card {
	return pageframe.Card{
		Heading: "Your request is pending", At: v.Host,
		Lines:   []pageframe.Line{pageframe.Say("You requested access "+asked(since, now, p.from().Zone)+" as ", pageframe.Bold(v.Email), ". The owner has not responded yet.")},
		Actions: []pageframe.Action{v.other(false)},
	}
}

// asked is DayWord for a day that passed.
func asked(t, now time.Time, zone *time.Location) string {
	return timewords.DayWord(t, now, zone)
}

// AskedTooOften is for the fourth request of a day.
func (p *Pages) AskedTooOften(v Visitor) pageframe.Card {
	line := pageframe.Say("You can send another request tomorrow.")
	if help := p.from().Brand.Help; help != "" {
		line = pageframe.Say("Try again tomorrow, or write to ", pageframe.Bold(help), ".")
	}
	return pageframe.Card{
		Heading: "Too many requests today", At: v.Host, Lines: []pageframe.Line{line}, Actions: []pageframe.Action{v.other(false)},
	}
}

// Unconfirmed is for somebody whose identity provider has not verified the
// address they signed in with. It does not say whether the site is shared with
// that address, which they have not shown to be theirs.
func (p *Pages) Unconfirmed(v Visitor) pageframe.Card {
	first := pageframe.Say("You signed in with ", pageframe.Bold(v.Email), ", but your organization has not verified this address. Items shared with it are available after verification.")
	if v.Email == "" { // a sign-in from before the address was kept
		first = pageframe.Say("Your organization has not verified the address you signed in with. Items shared with it are available after verification.")
	}
	return pageframe.Card{
		Heading: "Your email address is not verified", At: v.Host,
		Lines: []pageframe.Line{
			first,
			p.from().HelpLine("to have it verified, then sign in again.", "Contact your account administrator to have it verified, then sign in again."),
		},
		Actions: []pageframe.Action{{Label: "Sign in again", Href: SignIn(v.SignInPath, v.Target, Again), Primary: true}, v.other(false)},
	}
}

// SigningOut goes on to next, which ends the portal's own sign-in. The page
// goes there by itself through the Refresh header.
func (p *Pages) SigningOut(w http.ResponseWriter, host, next string) {
	w.Header().Set("Refresh", "1; url="+next)
	p.Show(w, http.StatusOK, pageframe.Card{
		Heading: "Signing you out", At: host,
		Lines: say("You have signed out of this site. You are now being signed out of "+p.from().Name()+".",
			"You are redirected automatically. If nothing happens, select Continue."),
		Actions: []pageframe.Action{{Label: "Continue", Href: next, Primary: true}},
	})
}

// SignedOut is where signing out ends.
func (p *Pages) SignedOut(host, signIn string) pageframe.Card {
	return pageframe.Card{
		Heading: "You have signed out", At: host,
		Lines: []pageframe.Line{
			pageframe.Say("You have signed out of this site and of " + p.from().Name() + ". Other sites that are open in this browser can remain accessible for up to one hour."),
			pageframe.Say(pageframe.Bold("On a shared computer,"), " close the browser as well. You may still be signed in at your organization."),
		},
		Actions: []pageframe.Action{{Label: "Sign in again", Href: signIn}},
	}
}

// AskSignOut is for somebody who opened the address that signs out, which
// changes nothing until they say so.
func (*Pages) AskSignOut(host, path string) pageframe.Card {
	return pageframe.Card{
		Heading: "Sign out of this site?", At: host, Lines: say("You are still signed in."),
		Actions: []pageframe.Action{{Label: "Sign out", Post: path, Primary: true}, {Label: toFirstPage, Href: firstPage}},
	}
}

// TakesNothing is for something sent to a page that is only read.
func (*Pages) TakesNothing(host string) pageframe.Card {
	return pageframe.Card{
		Heading: "Your entries could not be submitted", At: host,
		Lines:   say("This page does not accept submissions. Contact the owner of the site."),
		Actions: []pageframe.Action{{Label: toFirstPage, Href: firstPage}},
	}
}

// Nothing is an address that serves nothing. A mistyped, a renamed and a
// deleted one read the same.
func (p *Pages) Nothing(host string) pageframe.Card {
	c := pageframe.Card{
		Heading: "Site not found", At: host,
		Lines: say("The address may be incorrect, or the site was renamed or deleted.", "Check the address or contact the person who sent it."),
	}
	if to := p.Portal("/portal/sites"); to != "" {
		c.Actions = []pageframe.Action{{Label: "Find sites in " + p.from().Name(), Href: to}}
	}
	return c
}

// NoRelease is a site nothing was put on yet.
func (*Pages) NoRelease(r *http.Request) pageframe.Card {
	return pageframe.Card{Heading: "This site is not available yet", At: r.Host, Lines: say(notYet), Actions: again(r)}
}

// NoPage is an address the site has no page at.
func (*Pages) NoPage(host string) pageframe.Card {
	return pageframe.Card{
		Heading: "Page not found", At: host,
		Lines:   say("The site has no page at this address. The link may be out of date."),
		Actions: []pageframe.Action{{Label: toFirstPage, Href: firstPage, Primary: true}},
	}
}

// Busy is a site with more visitors at once than it answers.
func (*Pages) Busy(r *http.Request) pageframe.Card {
	return pageframe.Card{Heading: "This site is busy", At: r.Host, Lines: say("It is receiving too many requests. Try again in a moment."), Actions: again(r)}
}

// Offline is a site its people closed.
type Offline struct {
	Site, Message string
	BackAt        *time.Time
	Now           time.Time
}

// lookAgain is how often the page of a closed site is loaded again.
const lookAgain = 60

// Closed says so, in their words, and when it is expected back.
func (p *Pages) Closed(r *http.Request, o Offline) pageframe.Card {
	c := pageframe.Card{
		Heading: o.Site + " is temporarily offline", At: r.Host, Quote: o.Message, Actions: again(r),
		More: say("This page checks every minute and opens the site when it is available again."),
	}
	if r.Method == http.MethodGet {
		c.Refresh = &pageframe.Refresh{Seconds: lookAgain}
	}
	if o.Message == "" {
		c.Lines = say("Please try again later.")
	}
	if o.BackAt != nil {
		c.Lines = append(c.Lines, expected(*o.BackAt, o.Now, p.from().Zone))
	}
	return c
}

// expected is when a closed site is expected, or was.
func expected(at, now time.Time, zone *time.Location) pageframe.Line {
	when := timewords.DayWord(at, now, zone) + " at "
	if !at.After(now) {
		return pageframe.Say("The site was expected back " + when + timewords.ClockAt(at, zone) + ". The work is taking longer than planned.")
	}
	place := timewords.Place(zone)
	if place == "UTC" {
		return pageframe.Say(pageframe.Bold("Expected back "+when+timewords.Clock(at, zone)), " UTC.")
	}
	utc := at.UTC()
	other := timewords.Clock(at, time.UTC) + " UTC"
	if local := at.In(zone); local.Day() != utc.Day() {
		other += " on " + timewords.Day(at, now, time.UTC)
	}
	return pageframe.Say(pageframe.Bold("Expected back "+when+timewords.Clock(at, zone)+","), " "+place+" ("+other+").")
}

// OnceMore is a sign-in that was used, is too old, or began in another
// browser.
func (*Pages) OnceMore(host, target string) pageframe.Card {
	return pageframe.Card{
		Heading: "The sign-in was not completed", At: host,
		Lines: say("It may have expired or was already used. Open the page again to sign in.",
			"If this message appears again, allow cookies for this address."),
		Actions: []pageframe.Action{{Label: "Open page", Href: target, Primary: true}},
	}
}

// BadLink is a sign-in link with an address in it that is not one of a site.
// The address is not shown, because anyone can write one into a link.
func (*Pages) BadLink() pageframe.Card {
	return pageframe.Card{Heading: "This link is not valid", Lines: say("Open the site again from its original link.")}
}

// NoSignIn is a private site on a deployment that signs nobody in to sites.
func (p *Pages) NoSignIn(host string) pageframe.Card {
	lead := "The site is private, but sign-in for sites has not been set up in " + p.from().Name() + ". "
	return pageframe.Card{
		Heading: "Sign-in is not available", At: host,
		Lines: []pageframe.Line{append(pageframe.Say(lead), p.from().HelpLine("and include the address above.", "Contact the person who sent you the address.")...)},
	}
}
