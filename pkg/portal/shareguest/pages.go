package shareguest

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/refnumber"
	"github.com/txn2/mcp-data-platform/internal/timewords"
)

// Person is someone signed in to the platform. A share guest is none.
type Person struct {
	UserID, Email string
	Roles         []string
	// MayAsk is true for someone the portal admits, who may ask for access
	// there too.
	MayAsk bool
	// Stated is the address the identity provider stated and has not verified.
	// It is what the page calls them, and Email is then one nobody knows.
	Stated string
	// FormToken proves that a form of theirs came from a page made for them,
	// as the portal's own calls do with a header; "" for someone who did not
	// sign in with a browser.
	FormToken string
}

// Denial describes one refused share request for rendering. The portal's
// share gate builds it from the share and verdict it already holds.
type Denial struct {
	// Status is the HTTP status of the refusal: 403 or 410.
	Status int
	// Message is what a program is answered.
	Message string
	Share   ShareInfo
	// Viewer is who is signed in, nil for nobody.
	Viewer *Person
}

// InfoOf is the part of a share this package reads.
func InfoOf(s *portaldomain.Share, now time.Time) ShareInfo {
	return ShareInfo{
		ID: s.ID, Token: s.Token, AssetID: s.AssetID, CollectionID: s.CollectionID,
		SharedBy: s.CreatedBy, RecipientEmail: s.SharedWithEmail,
		Public: s.AccessMode == portaldomain.AccessModePublic, Revoked: s.Revoked,
		Expired: s.ExpiresAt != nil && s.ExpiresAt.Before(now), ExpiresAt: s.ExpiresAt, HideExpiration: s.HideExpiration,
	}
}

// What just happened, in the query of the page a button leads back to. The
// address decides only which words are shown: the counts and the requests are
// read again.
const (
	stepParam = "link"
	stepUsed  = "invalid"
	stepSent  = "sent"
	stepAgain = "again"
	stepMany  = "many"
	stepAsked = "asked"
	stepOften = "often"
)

// Deny writes the refusal for a gated share request: a page to a browser
// window, and to everything else (the content and thumbnail subresources a
// page fetches, a program) the plain text it always was.
func (s *Service) Deny(w http.ResponseWriter, r *http.Request, d Denial) {
	if !pageframe.WantsPage(r) {
		http.Error(w, d.Message, d.Status)
		return
	}
	pageframe.Show(w, d.Status, s.site, s.denial(r, d))
}

// Unknown answers a token that names no share, and never says whether one
// was there.
func (s *Service) Unknown(w http.ResponseWriter, r *http.Request) {
	s.Nowhere(w, r, http.StatusNotFound, "404 page not found")
}

// Nowhere answers an address that leads to nothing, with status and message
// for a program.
func (s *Service) Nowhere(w http.ResponseWriter, r *http.Request, status int, message string) {
	if s == nil || !pageframe.WantsPage(r) {
		http.Error(w, message, status)
		return
	}
	pageframe.Show(w, status, s.site, pageframe.Card{Heading: "This link does not open anything", Lines: []pageframe.Line{
		pageframe.Say("A part of the address may be missing."),
		pageframe.Say("Copy the whole link from the message you got. If that does not help, ask the person who sent it."),
	}})
}

// Site is who the pages are from.
func (s *Service) Site() pageframe.Deployment {
	if s == nil {
		return pageframe.Deployment{}
	}
	return s.site
}

// NameOf is the name of whoever shared something, "" for someone without one.
func (s *Service) NameOf(ctx context.Context, email string) string {
	if s == nil || s.nameOf == nil {
		return ""
	}
	return s.nameOf(ctx, email)
}

// Failed answers a fault of the platform's: message and status to a program,
// and to a person a page with a number to quote, which the log carries too.
func (s *Service) Failed(w http.ResponseWriter, r *http.Request, status int, message string, err error) {
	if s == nil || !pageframe.WantsPage(r) {
		http.Error(w, message, status)
		return
	}
	c := pageframe.Card{
		Heading: "This page is temporarily unavailable",
		Lines:   []pageframe.Line{pageframe.Say("Something went wrong on our side. Your link is still valid."), pageframe.Say("Try again in a few minutes.")},
		Actions: []pageframe.Action{{Label: "Try again", Href: r.URL.RequestURI(), Primary: true}},
		More:    []pageframe.Line{s.site.FaultLine(refnumber.Fault(r, message, err))},
	}
	pageframe.Show(w, status, s.site, c)
}

// Deleted answers a share whose item is certainly gone.
func (s *Service) Deleted(w http.ResponseWriter, r *http.Request, status int, message, sharedBy string) {
	if s == nil || !pageframe.WantsPage(r) {
		http.Error(w, message, status)
		return
	}
	by := s.sharer(r.Context(), sharedBy)
	pageframe.Show(w, status, s.site, pageframe.Card{Heading: "This item was deleted", Lines: []pageframe.Line{
		pageframe.Say(by.start + " shared an item with you that has since been deleted."),
		pageframe.Say("Contact " + by.mid + " if you still need it."),
	}})
}

// NotInCollection answers an item the shared collection does not hold.
func (s *Service) NotInCollection(w http.ResponseWriter, r *http.Request, token, message string) {
	if s == nil || !pageframe.WantsPage(r) {
		http.Error(w, message, http.StatusForbidden)
		return
	}
	pageframe.Show(w, http.StatusForbidden, s.site, pageframe.Card{
		Heading: "Item not found in this collection",
		Lines:   []pageframe.Line{pageframe.Say("It may have been removed, or the address is not correct.")},
		Actions: []pageframe.Action{{Label: "Open collection", Href: viewPath(token), Primary: true}},
	})
}

// viewPath is where a share opens.
func viewPath(token string) string { return viewRoot + url.PathEscape(token) }

const viewRoot = "/portal/view/"

// sharerWords are how a page names whoever shared the item, at the start of a
// sentence and in the middle: by name, and never by address.
type sharerWords struct{ start, mid string }

func (s *Service) sharer(ctx context.Context, email string) sharerWords {
	if name := s.NameOf(ctx, email); name != "" {
		return sharerWords{name, name}
	}
	return sharerWords{"Someone", "the person who sent you the link"}
}

// denied is what the cards of one refusal are written from.
type denied struct {
	Denial
	by   sharerWords
	path string
	step string
	name string
	zone *time.Location
	now  time.Time
}

func (d *denied) signIn(label string, primary bool) pageframe.Action {
	return pageframe.Action{Label: label, Href: "/portal/auth/login?return_to=" + url.QueryEscape(d.path), Primary: primary}
}

// another starts a sign-in that offers a choice of accounts.
func (d *denied) another() pageframe.Action {
	return pageframe.Action{Label: "Use another account", Href: "/portal/auth/login?prompt=select_account&return_to=" + url.QueryEscape(d.path)}
}

func (d *denied) home() pageframe.Action {
	return pageframe.Action{Label: "Go to " + d.name, Href: "/portal/"}
}

func (d *denied) send(label string, again, primary bool) pageframe.Action {
	a := pageframe.Action{Label: label, Post: d.path + "/request-link", Primary: primary}
	if again {
		a.Fields = []pageframe.Field{{Name: "again", Value: "1"}}
	}
	return a
}

// denial is the card of one refusal.
func (s *Service) denial(r *http.Request, d Denial) pageframe.Card {
	v := &denied{
		Denial: d, by: s.sharer(r.Context(), d.Share.SharedBy), path: viewPath(d.Share.Token),
		step: r.URL.Query().Get(stepParam), name: s.site.Name(), zone: s.site.Zone, now: s.now(),
	}
	if d.Viewer != nil {
		return s.signedInCard(r.Context(), v)
	}
	switch {
	case d.Status == http.StatusGone:
		c := v.endedCard()
		c.Lines = append(c.Lines, pageframe.Say("Contact "+v.by.mid+" for a new link. If you have an account, sign in to request access."))
		c.Actions = []pageframe.Action{v.signIn(signInLabel, false)}
		return c
	case d.Share.RecipientEmail == "":
		return s.accountOnlyCard(v)
	case !s.linksEnabled():
		return pageframe.Card{
			Heading: v.by.start + sharedWithYou, Lines: []pageframe.Line{pageframe.Say("Sign in to view it.")},
			Actions: []pageframe.Action{v.signIn(signInLabel, true)},
		}
	}
	return s.linkCard(r.Context(), v)
}

// endedCard says that a link was good once, and since when it is not. Only
// somebody who holds the real link is told.
func (d *denied) endedCard() pageframe.Card {
	switch {
	case d.Share.Revoked:
		return pageframe.Card{Heading: "This link is no longer active", Lines: []pageframe.Line{pageframe.Say(d.by.start + sharedWithYou + ", but the link has been turned off.")}}
	case d.Share.HideExpiration || d.Share.ExpiresAt == nil:
		return pageframe.Card{Heading: "This link has expired", Lines: []pageframe.Line{pageframe.Say(d.by.start + sharedWithYou + " for a limited time.")}}
	}
	return pageframe.Card{
		Heading: "This link expired " + timewords.DayWord(*d.Share.ExpiresAt, d.now, d.zone),
		Lines:   []pageframe.Line{pageframe.Say(d.by.start + sharedWithYou + " until that day.")},
	}
}

// accountOnlyCard is a share for a persona, or for anyone with an account.
func (s *Service) accountOnlyCard(d *denied) pageframe.Card {
	c := pageframe.Card{
		Heading: d.by.start + sharedWithYou, Lines: []pageframe.Line{pageframe.Say("Sign in to view it.")},
		Actions: []pageframe.Action{d.signIn(signInLabel, true)},
	}
	if s.linksEnabled() {
		c.More = []pageframe.Line{pageframe.Say("If you do not have an account, ask " + d.by.mid + " to share it with your email address.")}
	}
	return c
}

// The words more than one card says.
const (
	signInLabel   = "Sign in"
	sharedWithYou = " shared an item with you"

	onItsWay = "If the item was shared with your address and you do not have an account, you will receive a link within a few minutes. Check your spam folder as well."
	worksFor = "The link can be used once and expires after 15 minutes. After opening it, you have access until you close the browser, for up to 12 hours."
)

// linkCard is a share for an address, opened by nobody the platform knows. It
// never says whether the address has an account, or what the address is.
func (s *Service) linkCard(ctx context.Context, d *denied) pageframe.Card {
	signIn := pageframe.Link("sign in", d.signIn("", false).Href)
	switch d.step {
	case stepSent:
		return pageframe.Card{
			Heading: "Check your email", Lines: []pageframe.Line{pageframe.Say(onItsWay), pageframe.Say(worksFor)},
			Actions: []pageframe.Action{d.send("Resend link", true, false)},
			More:    []pageframe.Line{pageframe.Say("If you do not receive an email, the item may have been shared with another address, or you may have an account: ", signIn, ". You can also contact "+d.by.mid+".")},
		}
	case stepAgain:
		return pageframe.Card{
			News: pageframe.Say("The link was sent again. Use the latest email."), Heading: "Check your email",
			Lines:   []pageframe.Line{pageframe.Say(onItsWay), pageframe.Say(worksFor)},
			Actions: []pageframe.Action{d.send("Resend link", true, false)},
			More:    []pageframe.Line{pageframe.Say("If you still do not receive an email, ask "+d.by.mid+" which address was used, or ", signIn, ".")},
		}
	case stepMany:
		if free, full := s.nextAsk(ctx, d.Share.ID); full {
			return pageframe.Card{
				Heading: "Too many links requested",
				Lines: []pageframe.Line{
					pageframe.Say("You can request up to five links per hour."),
					pageframe.Say("Use the link in the latest email, or try again after " + timewords.ClockAt(free, d.zone) + "."),
				},
				Actions: []pageframe.Action{d.signIn(signInLabel, false), {Label: "Back", Href: d.path}},
				More:    []pageframe.Line{pageframe.Say("If you need access sooner, contact " + d.by.mid + ".")},
			}
		}
	case stepUsed:
		return pageframe.Card{
			Warn:    pageframe.Say("This link has expired or was already used. Links can be used once and expire after 15 minutes. Some email programs open links to check them, which counts as use."),
			Heading: d.by.start + sharedWithYou, Lines: []pageframe.Line{pageframe.Say("Request a new link or sign in.")},
			Actions: []pageframe.Action{d.send("Email me a new link", false, true), d.signIn(signInLabel, false)},
		}
	}
	return pageframe.Card{
		Heading: d.by.start + sharedWithYou, Lines: []pageframe.Line{pageframe.Say("To view it, please confirm your identity.")},
		Ways: []pageframe.Way{
			{Heading: "If you have an account at " + d.name, Actions: []pageframe.Action{d.signIn(signInLabel, true)}},
			{
				Heading: "If you do not have an account",
				Lines:   []pageframe.Line{pageframe.Say("We will send a link to the email address the item was shared with. " + worksFor)},
				Actions: []pageframe.Action{d.send("Email me a link", false, false)},
			},
		},
	}
}

// signedInCard is for someone whose account the share does not admit.
func (s *Service) signedInCard(ctx context.Context, d *denied) pageframe.Card {
	me := pageframe.Bold(cmp.Or(d.Viewer.Stated, d.Viewer.Email))
	if d.Viewer.Stated != "" && d.Status == http.StatusForbidden {
		return s.unconfirmedCard(d)
	}
	may := s.mayAsk(d.Viewer, d.Share)
	if may {
		if asked, ok := s.requests.Pending(ctx, d.Share, d.Viewer); ok {
			d.by = s.sharer(ctx, asked.Owner)
			return d.pendingCard(me, asked.At)
		}
	}
	if d.step == stepOften {
		return pageframe.Card{
			Heading: "Too many requests today",
			Lines:   []pageframe.Line{s.site.HelpLine("if you need access sooner, or try again tomorrow.", "You can send another request tomorrow.")},
			Actions: []pageframe.Action{d.home(), d.another()},
		}
	}
	return d.withWays(d.refusedCard(me), me, may)
}

// withWays adds to c what somebody it refuses can do: ask, when they may, or use
// another account.
func (d *denied) withWays(c pageframe.Card, me pageframe.Span, may bool) pageframe.Card {
	ask := pageframe.Action{Label: "Request access", Post: d.path + "/ask", Primary: true, Fields: []pageframe.Field{{Name: formTokenField, Value: d.Viewer.FormToken}}}
	switch {
	case d.Status == http.StatusGone && may:
		ask.Label = "Request a new link"
		c.Ask, c.Actions = true, []pageframe.Action{ask}
	case d.Status == http.StatusGone:
		c.Lines = append(c.Lines, pageframe.Say("Contact "+d.by.mid+" for a new link."))
		c.Actions = []pageframe.Action{d.home()}
	case may:
		c.Ask, c.Actions = true, []pageframe.Action{ask, d.another()}
	default:
		c.Lines = append(c.Lines[:1], pageframe.Say("If you have another account, switch to it. Otherwise ask "+d.by.mid+" to share it with ", me, "."))
		c.Actions = []pageframe.Action{d.another(), d.home()}
	}
	return c
}

// unconfirmedCard is for somebody whose identity provider has not verified the
// address they signed in with, in the words a site uses. It does not say
// whether the item is shared with that address.
func (s *Service) unconfirmedCard(d *denied) pageframe.Card {
	return pageframe.Card{
		Heading: "Your email address is not verified",
		Lines: []pageframe.Line{
			pageframe.Say("You signed in with ", pageframe.Bold(d.Viewer.Stated), ", but your organization has not verified this address. Items shared with it are available after verification."),
			s.site.HelpLine("to have it verified, then sign in again.", "Contact your account administrator to have it verified, then sign in again."),
		},
		Actions: []pageframe.Action{d.signIn("Sign in again", true), d.another()},
	}
}

// pendingCard is what someone sees who has asked: at once, and when they come
// back before the answer.
func (d *denied) pendingCard(me pageframe.Span, since time.Time) pageframe.Card {
	if d.step == stepAsked {
		return pageframe.Card{
			Heading: "Request sent",
			Lines: []pageframe.Line{
				pageframe.Say(d.by.start+" has been notified. The decision will be sent to ", me, " and to your Inbox in "+d.name+"."),
				pageframe.Say("You can close this page."),
			},
			Actions: []pageframe.Action{d.home()},
		}
	}
	return pageframe.Card{
		Heading: "Your request is pending",
		Lines:   []pageframe.Line{pageframe.Say("You requested access "+timewords.DayWord(since, d.now, d.zone)+" as ", me, ". "+d.by.start+" has not responded yet.")},
		Actions: []pageframe.Action{d.home(), d.another()},
	}
}

// refusedCard says why this account does not open the item.
func (d *denied) refusedCard(me pageframe.Span) pageframe.Card {
	switch {
	case d.Status == http.StatusGone:
		return d.endedCard()
	case d.Share.RecipientEmail != "":
		return pageframe.Card{Heading: "This item was shared with another account", Lines: []pageframe.Line{
			pageframe.Say("You are signed in as ", me, ". "+d.by.start+" shared this item with a different address."),
			pageframe.Say("If you have another account, switch to it. Otherwise request access."),
		}}
	}
	return pageframe.Card{Heading: "You do not have access to this item", Lines: []pageframe.Line{
		pageframe.Say("You are signed in as ", me, ". "+d.by.start+" has not shared it with this account."),
	}}
}
