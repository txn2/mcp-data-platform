package notifyrender

import (
	"time"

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
	openIt     = "Open it"
	openAsset  = "Open the asset"
	openReport = "Open the report"
	seeIt      = "See it"
	seeRun     = "See the run"
)

// fullStop ends a sentence that is put together.
const fullStop = "."

// noAccountNeeded is what someone without an account is told of a share.
const noAccountNeeded = "You do not need an account."

// nouns are what an item is called in a sentence.
var nouns = map[string]string{
	notification.KindAsset: "asset", notification.KindCollection: "collection", notification.KindPrompt: "prompt",
	notification.KindResource: "resource", notification.KindSite: "site", "knowledge_page": "page",
}

// allows says what access lets the reader do, "" when that is not known.
func allows(access, kind string) string {
	many := kind == notification.KindCollection
	switch {
	case access == accessEditor:
		return "You can change it."
	case access == accessViewer && many:
		return "You can look at them, not change them."
	case access == accessViewer:
		return "You can look at it, not change it."
	}
	return ""
}

// shareLetter says what was shared, by whom, and what the reader can do.
func shareLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	with, told := "you", " with you."
	if p.Persona != "" {
		with, told = p.Persona, " with everyone who has the persona "+p.Persona+". You have it."
	}
	first := f.full(p.Actor) + " shared this " + nouns[p.Kind] + told
	if p.Assets > 0 {
		first += " It has " + count(p.Assets, "asset") + "."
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
		l.Pre = firstOf(oneLine(p.Message), "You are one of them.")
	}
	viewed := p.Kind == notification.KindAsset || p.Kind == notification.KindCollection
	if viewed && f.stranger(n.Recipient) {
		l.Pre = firstOf(oneLine(p.Message), noAccountNeeded)
		l.After = []string{noAccountNeeded + " On the page you can ask for a link that lets you in."}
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
		Pre: who + " shared it. The link works once, until " + until + ".",
		Paras: []para{
			say(full + " shared this " + firstOf(l.Kind, "item") + " with you. This link opens it."),
			say(bold("It works once, until "+until+","), " "+timewords.Place(f.zone)+
				". After you have opened it, you can read it until you close the browser, 12 hours at most."),
		},
		Button: openIt, Link: l.URL,
		After: []string{"Too late, or used already? Press it anyway: there you can ask for a new link. " +
			"Some mail programs open links to check them, and then the link counts as used."},
	}
	if l.Again {
		words.Paras = append(words.Paras, say("You asked for more than one link. Each one works, once."))
	}
	return r.execute(words, closing{
		To: l.To, StopWords: "Stop other emails from here, or turn them on again",
		UnsubURL: l.StopURL,
		Why: "You get this because someone asked for it on the page of the shared " + firstOf(l.Kind, "item") + ". " +
			"If it was not you, do nothing. Without this email nobody else can use the link.",
	})
}
