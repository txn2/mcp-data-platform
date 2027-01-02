package notifyrender

import (
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// What a share, or a yes to a request, allows (portal.PermissionViewer and
// PermissionEditor as a payload carries them).
const (
	accessViewer = "viewer"
	accessEditor = "editor"
)

// Words of a button, or of a link in the daily email, that several letters use.
const (
	openIt     = "Open"
	openAsset  = "Open asset"
	openReport = "Open report"
	seeIt      = "View"
	seeRun     = "View run"
)

// fullStop ends a sentence that is put together.
const fullStop = "."

// noAccountNeeded is what someone without an account is told of a share.
const noAccountNeeded = "You do not need an account."

// kindEpic is an epic as what a notice is about.
const kindEpic = "epic"

// nouns are what an item is called in a sentence.
var nouns = map[string]string{
	notification.KindAsset: "asset", notification.KindCollection: "collection", notification.KindPrompt: "prompt",
	notification.KindResource: "resource", notification.KindSite: "site", "knowledge_page": "page",
	"project": "project", kindEpic: "epic", "work_item": "work item",
}

// allows says what access lets the reader do, "" when that is not known.
func allows(access, kind string) string {
	many := kind == notification.KindCollection
	switch {
	case access == accessEditor:
		return "You have edit access."
	case access == accessViewer && many:
		return "You have view access."
	case access == accessViewer:
		return "You have view access."
	}
	return ""
}

// shareLetter says what was shared, by whom, and what the reader can do.
func shareLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	with, told := "you", " with you."
	if p.Persona != "" {
		with, told = p.Persona, " with everyone who has the persona "+p.Persona+"."
	}
	first := f.full(p.Actor) + " shared this " + nouns[p.Kind] + told
	if p.Assets > 0 {
		first += " It contains " + count(p.Assets, "asset") + "."
	}
	may := shareAllows(p)
	if may != "" && p.Persona == "" {
		first += " " + may
	}
	l := letter{
		Person: p.Actor, Subject: f.who(p.Actor) + " shared " + sharedItem(p) + " with " + with,
		Pre: firstOf(oneLine(p.Message), may), Heading: p.ItemTitle, Paras: []para{say(first)}, Quote: p.Message, Button: openIt,
	}
	if p.Persona != "" {
		l.Pre = firstOf(oneLine(p.Message), "Shared with your persona.")
	}
	viewed := p.Kind == notification.KindAsset || p.Kind == notification.KindCollection
	if viewed && f.stranger(n.Recipient) {
		l.Pre = firstOf(oneLine(p.Message), noAccountNeeded)
		l.After = []string{noAccountNeeded + " You can request a sign-in link on the page."}
	}
	return l
}

// sharedItem is what was shared, as a subject names it. The name of a file says
// what it is.
func sharedItem(p notification.Payload) string {
	if p.Kind == notification.KindAsset || p.Kind == notification.KindResource {
		return titled(p.ItemTitle, subjectName)
	}
	return "the " + nouns[p.Kind] + " " + titled(p.ItemTitle, shorterName)
}

// shareAllows says what a share lets the reader do. An empty collection has no
// assets to speak of, only itself.
func shareAllows(p notification.Payload) string {
	if p.Assets == 0 {
		return allows(p.Access, "")
	}
	return allows(p.Access, p.Kind)
}

// firstOf is the first text that says something.
func firstOf(texts ...string) string {
	for _, t := range texts {
		if t != "" {
			return t
		}
	}
	return ""
}

// GuestLink is a one-time link that someone without an account asked for on
// the page of something shared with them (#1001).
type GuestLink struct {
	To, URL string
	// StopURL is where that address's other emails are stopped or turned on
	// again; "" leaves the line out.
	StopURL string
	// SharedBy is the name of whoever shared the item, "" for one without, and
	// SharedByEmail their address.
	SharedBy, SharedByEmail string
	// Item is what was shared, and Kind the word for it.
	Item, Kind string
	// Until is when the link stops working.
	Until time.Time
	// Again is true when another was asked for within the hour.
	Again bool
}

// RenderGuestLink renders the email with the link (#3538). It is transactional:
// the reader asked for it, so it bypasses the queue and every preference.
func (r *Renderer) RenderGuestLink(l GuestLink) (*Email, error) {
	f := facts{zone: r.branding.Zone, now: now()}
	who := firstOf(user.Shown(l.SharedBy, l.SharedByEmail), "Someone")
	full := withAddress(who, l.SharedByEmail)
	until := timewords.Clock(l.Until, f.zone)
	words := letter{
		From: l.SharedBy, Subject: "Your link to " + titled(l.Item, subjectName), Heading: l.Item,
		Pre: who + " shared this with you. The link can be used once, until " + until + ".",
		Paras: []para{
			say(full + " shared this " + firstOf(l.Kind, "item") + " with you."),
			say(bold("The link can be used once, until "+until+","), " "+timewords.Place(f.zone)+
				". After opening it, you have access until you close the browser, for up to 12 hours."),
		},
		Button: openIt, Link: l.URL,
		After: []string{"If the link has expired or was already used, open it to request a new one. " +
			"Some email programs open links to check them, which counts as use."},
	}
	if l.Again {
		words.Paras = append(words.Paras, say("You requested more than one link. Each link can be used once."))
	}
	return r.execute(words, closing{
		To: l.To, StopWords: "Manage other emails from this portal",
		UnsubURL: l.StopURL,
		Why: "You are receiving this email because a link was requested for the shared " + firstOf(l.Kind, "item") + ". " +
			"If you did not request it, you can ignore this email.",
	})
}

// budgetLetter says that a percentage of a budget or goal was reached (#3738).
// The percentage is the one an administrator chose, and the figures say how much
// it is by now.
func budgetLetter(n notification.Notification, _ facts) letter {
	p, b := n.Payload, n.Payload.Budget
	if b == nil {
		b = &notification.BudgetMark{}
	}
	subject := budgetOf(p, b) + " has " + reached(b)
	figures := b.Used + " of " + b.Budget
	if b.Left != "" {
		figures += ", " + b.Left + " left"
	}
	if b.Reference != "" && p.ItemTitle != "" {
		figures += ". " + oneLine(p.ItemTitle)
	}
	return letter{Subject: subject, Pre: figures, Heading: subject, Paras: []para{say(figures)}, Extra: figures, Button: openIt, Do: openIt}
}

// assignedLetter says that somebody assigned work to the reader (#3756): which
// item and where, or how many.
func assignedLetter(n notification.Notification, f facts) letter {
	p, a := n.Payload, n.Payload.Assigned
	if a == nil {
		a = &notification.AssignedWork{}
	}
	where := a.Project
	if len(a.Projects) > 1 {
		where = count(len(a.Projects), "project")
	}
	l := letter{Person: p.Actor, Button: "View work item", Do: openIt}
	var what string
	if len(a.Items) > 1 {
		what = count(len(a.Items), "work item")
		l.Subject, l.Heading, l.Button = f.who(p.Actor)+" assigned "+what+" to you", capital(what)+" assigned to you", "View work items"
		l.Extra = "In " + where
	} else {
		what = firstOf(a.Reference, "a work item")
		l.Subject, l.Heading = f.who(p.Actor)+" assigned "+titled(p.ItemTitle, subjectName)+" to you", p.ItemTitle
		l.Extra = a.Reference + " in " + where
	}
	l.Pre = l.Extra
	l.Paras = []para{say(f.full(p.Actor)+" assigned "+what+" in ", bold(where), " to you.")}
	return l
}

// chatLetter says that somebody wrote in a chat (#3602, #3603), and how much is not
// read there. What they wrote is read in the chat alone: nothing here has it.
func chatLetter(n notification.Notification, f facts) letter {
	p, c := n.Payload, n.Payload.Chat
	if c == nil {
		c = &notification.ChatNews{}
	}
	who := f.who(p.Actor)
	l := letter{Person: p.Actor, Button: "Open the chat", Do: openIt}
	in := "the chat of " + titled(p.ItemTitle, subjectName)
	if p.ItemID == libscope.GeneralID {
		in = p.ItemTitle
	}
	switch {
	case p.ItemTitle != "" && c.Named:
		l.Subject = who + " mentioned you in " + in
	case p.ItemTitle != "":
		l.Subject = who + " wrote in " + in
	case c.Named && c.People > pair:
		l.Subject = who + " mentioned you in a chat"
	case c.People > pair:
		l.Subject = who + " wrote in a chat with you"
	default:
		l.Subject = who + " wrote to you"
	}
	l.Heading = l.Subject
	l.Extra = "You have not read it yet."
	if c.Messages > 1 {
		l.Extra = "You have " + count(c.Messages, "message") + " there that you have not read."
	}
	l.Pre = l.Extra
	l.Paras = []para{say(l.Extra + " What is written in a chat is not sent by email.")}
	return l
}

// pair is how many people a chat of two has.
const pair = 2

// budgetOf is what the budget is of, beginning a sentence.
func budgetOf(p notification.Payload, b *notification.BudgetMark) string {
	if b.Reference != "" {
		return b.Reference
	}
	name := cut(oneLine(p.ItemTitle), subjectName)
	if p.About != nil && p.About.Kind == kindEpic {
		return "The epic " + name
	}
	return name
}

// reached is how far it is, a budget being used and a goal reached.
func reached(b *notification.BudgetMark) string {
	percent := strconv.Itoa(b.Percent) + "%"
	if b.Goal {
		return "reached " + percent + " of its goal for " + b.Of
	}
	return "used " + percent + " of its " + b.Of + " budget"
}

// ForAdministrators is a payload as the lists of what was sent show it. One about a
// chat between people (#3603) is without who wrote and without the way to the chat:
// who writes to whom is not the administrators' to read.
func ForAdministrators(p notification.Payload) notification.Payload {
	if p.Kind == notification.KindChat && p.ItemTitle == "" {
		p.Actor, p.Link = "", ""
	}
	return p
}
