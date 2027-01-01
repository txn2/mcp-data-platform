package unsubhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyprefs"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/refnumber"
	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Choices keeps the email choices of an address and what they were before.
type Choices interface {
	Choice(ctx context.Context, email string) (notifyprefs.Choice, error)
	Choose(ctx context.Context, email string, change func(*notifyprefs.Choice)) error
}

// UnsubscribeHandler serves GET and POST on
// /portal/notifications/unsubscribe?tok=...&c=<category>, the page behind the
// link in every notification email's footer, which its List-Unsubscribe
// header names too. It needs no sign-in: the reader may have no account.
//
// The category is not signed: the token alone proves that the address's
// mailbox received the email, and its holder may change any of that address's
// email, so a changed category grants nothing the token does not.
type UnsubscribeHandler struct {
	Choices Choices
	// Key signs and verifies the footer tokens; see UnsubToken.
	Key []byte
	// Site is who the page is from.
	Site pageframe.Deployment
	// Daily is when the daily email goes out.
	Daily notification.DailyAt
	// HasAccount reports whether an address belongs to someone who signs in.
	// nil answers yes: then the page names the Inbox, as it always did.
	HasAccount func(ctx context.Context, email string) bool
}

// maxFormBytes bounds the form the page posts: two short words.
const maxFormBytes = 4 << 10

// ServeHTTP routes the endpoint's three cases. GET changes nothing: mail
// security services open the links of an email before its reader does, and the
// token is a bearer credential, so a GET that acted would let a recipient's
// own mail system opt them out (#1022). Only a POST acts: the RFC 8058
// one-click body that a mail provider sends for a press in its own window,
// which stops the email's category alone, or a button of the page.
func (h *UnsubscribeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	email, ok := VerifyUnsubToken(h.Key, r.URL.Query().Get("tok"))
	category := linkCategory(r)
	switch {
	case r.Method == http.MethodPost && r.PostFormValue("List-Unsubscribe") == "One-Click":
		h.oneClick(w, r, email, ok, category)
	case !ok:
		pageframe.Show(w, http.StatusBadRequest, h.Site, pageframe.Card{Heading: "This link is incomplete", Lines: []pageframe.Line{
			pageframe.Say("Your email program may have shortened it. Open the link in the email again, or copy the complete address."),
			pageframe.Say("Your settings were not changed."),
		}})
	case r.Method == http.MethodPost:
		h.press(w, r, email, category)
	default:
		h.open(w, r, email, category)
	}
}

// linkCategory is the category the link names, or "" when it names none a
// person chooses email for: a daily email of several.
func linkCategory(r *http.Request) string {
	if c := r.URL.Query().Get("c"); notification.EmailCategory(c) {
		return c
	}
	return ""
}

// oneClick records an RFC 8058 one-click opt-out. Nobody sees its answer, so
// it has no page.
func (h *UnsubscribeHandler) oneClick(w http.ResponseWriter, r *http.Request, email string, ok bool, category string) {
	if !ok {
		http.Error(w, "invalid unsubscribe token", http.StatusBadRequest)
		return
	}
	if err := h.change(r, email, category, actOne, scope(category)); err != nil {
		refnumber.Fault(r, "an opt-out could not be recorded", err)
		http.Error(w, "opt-out could not be recorded", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *UnsubscribeHandler) change(r *http.Request, email, category, act string, over []string) error {
	return h.Choices.Choose(r.Context(), email, func(c *notifyprefs.Choice) { changes[act](c, over, category) })
}

// open is the page as the link opens it: a question, or what is so already.
func (h *UnsubscribeHandler) open(w http.ResponseWriter, r *http.Request, email, category string) {
	p := h.page(r, email, category)
	c, err := h.Choices.Choice(r.Context(), email)
	if err != nil {
		// Asking still works: what is so already is only good to know.
		refnumber.Fault(r, "email choices could not be read", err)
		pageframe.Show(w, http.StatusOK, h.Site, p.ask())
		return
	}
	switch state(c, scope(category)) {
	case notification.ModeOff:
		pageframe.Show(w, http.StatusOK, h.Site, p.off())
	case notification.ModeDaily:
		pageframe.Show(w, http.StatusOK, h.Site, p.isDaily())
	default:
		pageframe.Show(w, http.StatusOK, h.Site, p.ask())
	}
}

// press does what a button of the page asks for, and says so.
func (h *UnsubscribeHandler) press(w http.ResponseWriter, r *http.Request, email, category string) {
	p := h.page(r, email, category)
	act := r.PostFormValue("act")
	// Everything was stopped from a link about one kind, and is brought back.
	p.fromAll = r.PostFormValue("from") == actAll
	over := scope(category)
	if act == actAll || p.fromAll {
		over = notification.EmailCategories
	}
	if changes[act] == nil {
		h.open(w, r, email, category)
		return
	}
	if err := h.change(r, email, category, act, over); err != nil {
		p.fault = refnumber.Fault(r, "email choices could not be saved", err)
		pageframe.Show(w, http.StatusInternalServerError, h.Site, p.lost(act))
		return
	}
	pageframe.Show(w, http.StatusOK, h.Site, p.done(act, category))
}

// words is a category as a sentence says it.
var words = map[string]string{
	notification.CategoryShare:          "items shared with you",
	notification.CategoryComment:        "feedback on your items",
	notification.CategoryMention:        "mentions of you",
	notification.CategoryChat:           "messages in your chats",
	notification.CategoryAssigned:       "work assigned to you",
	notification.CategoryBudget:         "budgets and goals",
	notification.CategoryApproval:       "requests waiting for your approval",
	notification.CategoryAlert:          "alerts",
	notification.CategoryScriptRun:      "your automations",
	notification.CategoryConnectionAuth: "connections that need you to sign in again",
	notification.CategoryReviewQueue:    "insights waiting for review",
	notification.CategoryVerification:   "content due for verification",
	notification.CategoryChannel:        "messages in channels",
	notification.CategoryMessage:        "messages sent to you",
}

// page writes the cards for one address and one link.
type page struct {
	site     pageframe.Deployment
	me       pageframe.Span
	self     string
	category string
	about    string
	all      bool
	account  bool
	fromAll  bool
	daily    string
	fault    string
}

func (h *UnsubscribeHandler) page(r *http.Request, email, category string) *page {
	next := h.Daily.Next(time.Now())
	zone := h.Daily.Zone
	if zone == nil {
		zone = time.UTC
	}
	return &page{
		site: h.Site, me: pageframe.Bold(email), self: r.URL.RequestURI(), category: category, about: words[category], all: category == "",
		account: h.HasAccount == nil || h.HasAccount(r.Context(), email),
		daily:   timewords.ClockAt(next, zone),
	}
}

const (
	// turnOn is the button that brings back what was stopped.
	turnOn = "Turn on again"
	// fullStop ends a sentence that is put together.
	fullStop = "."
)

// button posts an act back to the same address.
func (p *page) button(act, label string) pageframe.Action {
	a := pageframe.Action{Label: label, Post: p.self, Fields: []pageframe.Field{{Name: "act", Value: act}}}
	if p.fromAll {
		a.Fields = append(a.Fields, pageframe.Field{Name: "from", Value: actAll})
	}
	return a
}

func (p *page) first(act, label string) pageframe.Action {
	a := p.button(act, label)
	a.Primary = true
	return a
}

// inbox says where a kind still arrives. Someone without an account has no
// Inbox, and is not told about one.
func (p *page) inbox() string {
	if p.account {
		return " You will still receive these notifications in your Inbox in " + p.site.Name() + fullStop
	}
	return " Links that were sent to you remain valid."
}

func (p *page) inboxAll() string {
	return "You will still receive all notifications in your Inbox in " + p.site.Name() + fullStop
}

// settings names where every kind is chosen, to someone who can open it.
func (p *page) settings() []pageframe.Line {
	if !p.account {
		return nil
	}
	return []pageframe.Line{pageframe.Say("Sign in to change each type of email in ", pageframe.Link("Settings, Notifications", p.site.Portal+"settings"), ".")}
}

func (p *page) home() []pageframe.Action {
	if !p.account {
		return nil
	}
	return []pageframe.Action{{Label: "Go to " + p.site.Name(), Href: p.site.Portal}}
}

func (p *page) ask() pageframe.Card {
	if p.all {
		tail := p.inbox()
		if p.account {
			tail = " " + p.inboxAll()
		}
		return pageframe.Card{
			Heading: "Stop all emails?", Lines: []pageframe.Line{pageframe.Say("For ", p.me, fullStop+tail)},
			Actions: []pageframe.Action{p.first(actAll, "Stop all emails"), p.button(actDay, "Send one daily email instead")}, More: p.settings(),
		}
	}
	c := pageframe.Card{
		Heading: "Stop emails about " + p.about + "?", Lines: []pageframe.Line{pageframe.Say("For ", p.me, fullStop+p.inbox())},
		Actions: []pageframe.Action{p.first(actOne, "Stop these emails"), p.button(actDay, "Send one daily email instead"), p.button(actAll, "Stop all emails")},
	}
	if p.category == notification.CategoryApproval {
		c.Lines = append(c.Lines, pageframe.Say("Someone may be waiting for your decision. You will not receive reminders by email."))
	}
	return c
}

func (p *page) isDaily() pageframe.Card {
	c := p.ask()
	if p.all {
		line := pageframe.Say(p.me, " receives one daily email.")
		if p.account {
			line = pageframe.Say(p.me, " receives one daily email. "+p.inboxAll())
		}
		c.Lines, c.Actions, c.More = []pageframe.Line{line}, c.Actions[:1], nil
		return c
	}
	c.Lines = []pageframe.Line{pageframe.Say(p.me, " receives these notifications in one daily email."+p.inbox())}
	c.Actions = []pageframe.Action{c.Actions[0], c.Actions[2]}
	return c
}

// keep is what comes although every email is off.
func (p *page) keep() string {
	if p.account {
		return ", except account security emails, links you request yourself and reports sent to a distribution list that includes you."
	}
	return ", except links you request yourself and reports sent to a distribution list that includes you."
}

func (p *page) off() pageframe.Card {
	if p.all {
		return pageframe.Card{
			Heading: "All emails are already turned off", Lines: []pageframe.Line{pageframe.Say(p.me, " does not receive emails from "+p.site.Name()+p.keep())},
			Actions: []pageframe.Action{p.first(actBack, turnOn)}, More: p.settings(),
		}
	}
	return pageframe.Card{
		Heading: "These emails are already turned off", Lines: []pageframe.Line{pageframe.Say(p.me, " does not receive emails about "+p.about+fullStop+p.inbox())},
		Actions: []pageframe.Action{p.first(actBack, turnOn), p.button(actAll, "Stop all other emails too")}, More: p.settings(),
	}
}

// done says what a press did, and offers to take it back.
func (p *page) done(act, category string) pageframe.Card {
	switch act {
	case actOne:
		if p.all {
			break
		}
		return pageframe.Card{
			Heading: "These emails are turned off", Lines: []pageframe.Line{pageframe.Say(p.me, " will no longer receive emails about "+p.about+fullStop+p.inbox())},
			Actions: []pageframe.Action{p.button(actBack, turnOn), p.button(actAll, "Stop all other emails too")}, More: p.settings(),
		}
	case actDay:
		what, stopAll := p.about, p.button(actOne, "Stop these emails")
		if p.all {
			what, stopAll = "everything", p.button(actAll, "Stop these emails")
		}
		return pageframe.Card{
			Heading: "Daily email turned on",
			Lines: []pageframe.Line{
				pageframe.Say(p.me, " will receive "+what+" in one daily email at about "+p.daily+fullStop),
				pageframe.Say("No email is sent on days without updates."),
			},
			Actions: []pageframe.Action{p.button(actUndo, "Undo"), stopAll},
		}
	case actUndo:
		return pageframe.Card{
			Heading: "Previous settings restored", Lines: []pageframe.Line{pageframe.Say(p.me, " receives the same emails as before.")},
			Actions: p.home(), More: []pageframe.Line{pageframe.Say("You can close this page.")},
		}
	case actBack:
		also := fullStop
		if p.fromAll && category != "" {
			also = ", including emails about " + p.about + fullStop
		}
		return pageframe.Card{
			Heading: "Emails are turned on", Lines: []pageframe.Line{pageframe.Say(p.me, " receives the same emails as before"+also)},
			Actions: append([]pageframe.Action{{Label: "Stop emails", Href: p.self}}, p.home()...),
		}
	}
	p.fromAll = true
	c := pageframe.Card{
		Heading: "All emails are turned off", Lines: []pageframe.Line{pageframe.Say(p.me, " will no longer receive emails from "+p.site.Name()+p.keep())},
		Actions: []pageframe.Action{p.button(actBack, turnOn)},
	}
	if p.account {
		c.Lines = append(c.Lines, pageframe.Say(p.inboxAll()))
	}
	return c
}

// lost is a press that could not be saved, with the same press to try again.
func (p *page) lost(act string) pageframe.Card {
	c := pageframe.Card{
		Heading: "Your settings could not be saved",
		Lines:   []pageframe.Line{pageframe.Say("The emails have not been turned off."), pageframe.Say("Try again in a few minutes.")},
		Actions: []pageframe.Action{p.first(act, "Try again"), {Label: "Go back", Href: p.self}},
		More:    []pageframe.Line{p.site.FaultLine(p.fault)},
	}
	if act == actBack || act == actUndo {
		c.Heading, c.Lines[0] = "The emails could not be turned on", pageframe.Say("Your settings were not changed.")
	}
	return c
}
