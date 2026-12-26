package appidentity

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/refnumber"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/timewords"
)

// rootPath is where a sign-in that names no page comes back to.
const rootPath = "/"

// queryAccount asks the provider which account to use, when it is
// accountOther.
const (
	queryAccount = "account"
	accountOther = "other"
)

// The codes a help desk is given, which the log carries too (#3536).
const (
	codeNoSignIn   = "SIGNIN-01"
	codeUnusable   = "SIGNIN-09"
	codeNoEmail    = "SIGNIN-11"
	codeSetUpWrong = "SIGNIN-14"
	codeOurs       = "SIGNIN-20"
)

const (
	heading  = "You are not signed in"
	tryAgain = "Try again"
	signIn   = "Sign in"
	later    = "Try again in a few minutes."
)

// kind is why somebody could not be signed in, as far as it changes what they
// can do about it.
type kind int

const (
	refusedThere kind = iota
	unconfirmed
	tooOld
	elsewhere
	ours
	noEmail
	unreachable
	setUpWrong
	unusable
	noSignIn
)

// trouble is one such reason. said is the sentence a program is told, and what
// the log keeps of a reason with a code.
type trouble struct {
	kind  kind
	said  string
	email string
	// issuer is the provider it was at, "" when none is known, and returnTo
	// the page the person comes back to.
	issuer, returnTo string
}

// at names the provider and the page the person came from.
func (t *trouble) at(issuer, returnTo string) *trouble {
	t.issuer, t.returnTo = issuer, returnTo
	return t
}

// words are what a page says about a kind: a says the application's name and
// idp the sign-in service's.
type words struct {
	status int
	code   string
	say    func(a, idp string, t *trouble) []pageframe.Line
	// button is what the page offers, "" for nothing, and other whether it
	// offers another account too.
	button string
	other  bool
}

func lines(l ...string) []pageframe.Line {
	out := make([]pageframe.Line, len(l))
	for i, s := range l {
		out[i] = pageframe.Say(s)
	}
	return out
}

var wordsOf = map[kind]words{
	refusedThere: {status: http.StatusForbidden, button: tryAgain, other: true, say: func(a, idp string, _ *trouble) []pageframe.Line {
		return lines(idp + " did not complete the sign-in. It may have been canceled, or your account may not have access to " + a + ".")
	}},
	unconfirmed: {status: http.StatusForbidden, button: tryAgain, say: func(a, idp string, t *trouble) []pageframe.Line {
		return []pageframe.Line{
			pageframe.Say("Your email address ", pageframe.Bold(t.email), " is not verified at "+idp+". "+a+" requires a verified address."),
			pageframe.Say("Verify the address there, then try again."),
		}
	}},
	tooOld: {status: http.StatusBadRequest, button: signIn, say: func(string, string, *trouble) []pageframe.Line {
		return lines("This sign-in has expired or was already used. A sign-in must be completed within 10 minutes.")
	}},
	elsewhere: {status: http.StatusBadRequest, button: signIn, say: func(string, string, *trouble) []pageframe.Line {
		return lines("This sign-in was started in another browser or at another address.", "Start again here.")
	}},
	ours: {status: http.StatusServiceUnavailable, code: codeOurs, button: tryAgain, say: func(string, string, *trouble) []pageframe.Line {
		return lines("Something went wrong on our side.", later)
	}},
	noEmail: {status: http.StatusForbidden, code: codeNoEmail, other: true, say: func(a, idp string, _ *trouble) []pageframe.Line {
		return lines(idp + " did not provide an email address for your account. " + a + " requires one.")
	}},
	unreachable: {status: http.StatusServiceUnavailable, button: tryAgain, say: func(_, idp string, _ *trouble) []pageframe.Line {
		return lines(idp+" is not responding.", later)
	}},
	setUpWrong: {status: http.StatusForbidden, code: codeSetUpWrong, say: func(a, _ string, _ *trouble) []pageframe.Line {
		return lines("Sign-in to " + a + " is not set up correctly. Contact the person who runs it.")
	}},
	unusable: {status: http.StatusForbidden, code: codeUnusable, button: tryAgain, say: func(a, idp string, _ *trouble) []pageframe.Line {
		return lines(idp + " sent a response that " + a + " could not process. Try again.")
	}},
	noSignIn: {status: http.StatusNotFound, code: codeNoSignIn, say: func(a, _ string, _ *trouble) []pageframe.Line {
		return lines("Sign-in has not been set up for " + a + ".")
	}},
}

// startAgain is StartURL, asking which account to use when other is set.
func startAgain(returnTo string, other bool) string {
	to := StartURL(returnTo)
	if other {
		to += "&" + queryAccount + "=" + accountOther
	}
	return to
}

// notSignedIn answers a person who could not be signed in.
func (s *Service) notSignedIn(w http.ResponseWriter, r *http.Request, t Target, why *trouble) {
	is := wordsOf[why.kind]
	c := pageframe.Card{Heading: heading, At: t.Host, Lines: is.say(named(t), service(why.issuer), why)}
	if is.button != "" {
		c.Actions = append(c.Actions, pageframe.Action{Label: is.button, Href: startAgain(why.returnTo, false), Primary: true})
	}
	if is.other {
		c.Actions = append(c.Actions, pageframe.Action{Label: "Use another account", Href: startAgain(why.returnTo, true)})
	}
	if is.code != "" {
		at := timewords.Stamp(s.now(), s.From.Zone)
		c.CodeLead, c.Code = s.copyLead(is.code), named(t)+", "+at+", "+is.code
		slog.WarnContext(r.Context(), "application sign-in: a person was not signed in",
			"code", is.code, "at", at, "application", logsan.SanitizeForLog(t.Application), "environment", logsan.SanitizeForLog(t.Environment),
			"error", logsan.SanitizeForLog(why.said))
	}
	s.show(w, is.status, t, c)
}

// copyLead says who gets the line under it.
func (s *Service) copyLead(code string) string {
	lead := "Send this information to the person who gave you the address:"
	if help := s.From.Brand.Help; help != "" {
		lead = "Write to " + help + " and include this information:"
	}
	if code == codeOurs {
		lead = "If the problem continues, " + strings.ToLower(lead[:1]) + lead[1:]
	}
	return lead
}

// show draws a card under the application's name: its people know that, and
// not the platform.
func (s *Service) show(w http.ResponseWriter, status int, t Target, c pageframe.Card) {
	pageframe.Show(w, status, s.From.ForApplication(named(t)), c)
}

// named is the application's name, its address for one that has none.
func named(t Target) string { return cmp.Or(t.Application, t.Host) }

// service names a provider by its address.
func service(issuer string) string { return cmp.Or(hostOf(issuer), "The sign-in service") }

// text is one answer: plain for a program, and card for a browser's window.
type text struct {
	status int
	plain  string
	card   pageframe.Card
}

// answer gives a program what it always got, and a browser's window the page.
func (s *Service) answer(w http.ResponseWriter, r *http.Request, t Target, a text) {
	h := w.Header()
	h.Add("Vary", "Accept")
	h.Add("Vary", "Sec-Fetch-Dest")
	if !pageframe.WantsPage(r) {
		http.Error(w, a.plain, a.status)
		return
	}
	s.show(w, a.status, t, a.card)
}

// notFound is one of the sign-in's addresses that nothing answers.
func (s *Service) notFound(w http.ResponseWriter, r *http.Request, t Target) {
	s.answer(w, r, t, text{http.StatusNotFound, "404 page not found", pageframe.Card{
		Heading: "Page not found", At: t.Host,
		Lines:   lines("The application has no page at this address. The link may be out of date."),
		Actions: []pageframe.Action{{Label: "Go to home page", Href: rootPath, Primary: true}},
	}})
}

// Ended answers a form sent to the capture page after one of its two sign-ins
// had ended. Its button opens the page again, which asks for the one missing.
func (s *Service) Ended(w http.ResponseWriter, r *http.Request, t Target) {
	s.answer(w, r, t, text{http.StatusUnauthorized, "your sign-in has ended; open this page again", pageframe.Card{
		Heading: heading, At: t.Host, Lines: lines("Your session has expired. Sign in to return to this page."),
		Actions: []pageframe.Action{{Label: signIn, Href: PathCapture, Primary: true}},
	}})
}

// signedOut says so, and leads to the provider's own sign-out where it has
// one: this application's session was the only one ended.
func (s *Service) signedOut(w http.ResponseWriter, r *http.Request, t Target, p *Provider) {
	c := pageframe.Card{
		Heading: "You have signed out", At: t.Host, Lines: lines("You have signed out of " + named(t) + "."),
		Actions: []pageframe.Action{{Label: "Sign in again", Href: StartURL(rootPath)}},
	}
	if p != nil {
		still, there := pageframe.Say("You may still be signed in at "+service(p.Issuer)+". "), s.signOutThere(r.Context(), p)
		if there != "" {
			still = append(still, pageframe.Bold("On a shared computer,"), pageframe.Span{Text: " sign out there as well."})
			c.Actions = append(c.Actions, pageframe.Action{Label: "Sign out there", Href: there})
		} else {
			still = append(still, pageframe.Bold("On a shared computer,"), pageframe.Span{Text: " close the browser as well."})
		}
		c.Lines = append(c.Lines, still)
	}
	s.show(w, http.StatusOK, t, c)
}

// describeWait bounds reading a provider's description for a page that is
// complete without it.
const describeWait = 3 * time.Second

// signOutThere is the provider's sign-out page, "" for one that names none.
func (s *Service) signOutThere(ctx context.Context, p *Provider) string {
	ctx, cancel := context.WithTimeout(ctx, describeWait)
	defer cancel()
	doc, err := s.keys.document(ctx, p.Issuer)
	if err != nil {
		return ""
	}
	u, err := url.Parse(doc.EndSessionEndpoint)
	if err != nil || u.Host == "" || !web(u) {
		return ""
	}
	q := u.Query()
	q.Set(paramClientID, p.ClientID)
	u.RawQuery = q.Encode()
	return u.String()
}

// captureView is what the capture page shows.
type captureView struct {
	Target                        Target
	Person, Issuer, User, Account string
	Confirmed, Changed            bool
}

func (s *Service) capturePage(w http.ResponseWriter, status int, v captureView) {
	// A window the site's own page opened cannot read or press this one.
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	a, n, back := named(v.Target), s.From.Name(), s.portalPage(v.Target)
	c := pageframe.Card{
		Heading: "Use this account for screenshots?", At: v.Target.Host,
		Lines: lines("Screenshots of " + a + " taken by you or your assistant will show the content this account can see. Anyone you share a screenshot with can see it too."),
		Facts: []pageframe.Fact{
			{Name: "In " + a, Value: v.Person, Note: "Signed in through " + v.Issuer},
			{Name: "In " + n, Value: v.User},
		},
	}
	if v.Changed {
		c.Warn = pageframe.Say("The account in " + a + " has changed since you opened this page. Your choice was not saved. Check the account and try again.")
	}
	if v.Confirmed {
		c.Heading, c.Lines = "Screenshots now use this account", lines("This applies while you are signed in to "+a+" with this account.")
		stop := pageframe.Span{Text: "Stop using this account", Href: back}
		c.More = []pageframe.Line{pageframe.Say("To turn this off, select ", stop, " on the screenshot page in "+n+".")}
	} else {
		c.Actions = []pageframe.Action{{
			Label: "Use this account", Post: PathCapture, Fields: []pageframe.Field{{Name: fieldAccount, Value: v.Account}}, Primary: true,
		}}
	}
	if back != "" {
		label := "Not now"
		if v.Confirmed {
			label = "Back to " + n
		}
		c.Actions = append(c.Actions, pageframe.Action{Label: label, Href: back, Primary: v.Confirmed})
	}
	s.show(w, status, v.Target, c)
}

// portalPage is where in the portal a page of the site t is part of is
// captured, "" for a deployment whose portal has no address of its own.
func (s *Service) portalPage(t Target) string {
	if s.From.Portal == "" || t.SiteID == "" {
		return s.From.Portal
	}
	return s.From.Portal + "sites/" + url.PathEscape(t.SiteID)
}

// notStored answers a person whose account could not be kept.
func (s *Service) notStored(w http.ResponseWriter, r *http.Request, t Target, err error) {
	const what, plain = "application sign-in: confirming a capture account failed", "the account could not be confirmed; try again in a moment"
	if !pageframe.WantsPage(r) {
		reqlog.Failed(r, what, err)
		http.Error(w, plain, http.StatusServiceUnavailable)
		return
	}
	s.show(w, http.StatusServiceUnavailable, t, pageframe.Card{
		Heading: "Your choice could not be saved", At: t.Host, Lines: lines("Something went wrong on our side. " + later),
		Actions: []pageframe.Action{{Label: tryAgain, Href: PathCapture, Primary: true}},
		More:    []pageframe.Line{s.From.FaultLine(refnumber.Fault(r, what, err))},
	})
}
