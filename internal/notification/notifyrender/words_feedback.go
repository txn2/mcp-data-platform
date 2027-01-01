package notifyrender

import (
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/portal/mention"
)

// The names of two buttons that several emails have.
const (
	viewFeedback = "View feedback"
	review       = "Review"
)

// feedbackPage is the button that leads to a conversation the reader began.
const feedbackPage = "View your feedback"

// writtenLetter is a comment, feedback or a mention: who wrote it, and the
// start of what they wrote.
func writtenLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	l := letter{Person: p.Actor, Heading: p.ItemTitle, Do: "View"}
	quote := cut(mentions(p.Message, f), quoteLength)
	l.Quote, l.QuoteHTML = quote, markdownHTML(quote)
	l.Pre, l.Extra = oneLine(quote), oneLine(quote)
	if ofTopic(p) {
		return topicLetter(n, f, l)
	}
	var did, first string
	switch p.Kind {
	case notification.KindMention:
		did, first, l.Button = " mentioned you on ", " mentioned you:", "View comment"
		l.Pre = firstOf(l.Pre, "Open the comment to read it.")
	case notification.KindFeedback:
		did, first, l.Button = " left feedback on ", " left feedback"+onItem(n)+".", viewFeedback
		l.Pre = firstOf(l.Pre, "Open the feedback to read it.")
	default:
		did, first, l.Button = " commented on ", " wrote:", "View comment"
		l.Pre = firstOf(l.Pre, "Open the comment to read it.")
	}
	l.Subject = f.who(p.Actor) + did + titled(p.ItemTitle, subjectName)
	l.Paras = []para{say(f.full(p.Actor) + first)}
	return l
}

// kindTopic is a topic of a project as what a notice is about, which says only
// the project itself (#3597).
const (
	kindTopic   = "topic"
	kindProject = "project"
)

// ofTopic reports a notice of what was written in a topic of a project.
func ofTopic(p notification.Payload) bool {
	return p.About != nil && p.About.Kind == kindProject && notification.IsThreadKind(p.Kind)
}

// topicLetter is a new topic, a reply in one, or a message in one that names the
// reader.
func topicLetter(n notification.Notification, f facts, l letter) letter {
	p := n.Payload
	did, first := " replied in ", " replied:"
	switch {
	case p.Kind == notification.KindMention:
		did, first = " mentioned you in ", " mentioned you:"
	case p.Opened:
		did, first = " started the topic ", " started a topic:"
	}
	l.Subject, l.Button = f.who(p.Actor)+did+titled(p.ItemTitle, subjectName), "View topic"
	l.Pre = firstOf(l.Pre, "Open the topic to read it.")
	l.Paras = []para{say(f.full(p.Actor) + first)}
	return l
}

// onItem names what feedback is about: " on this asset", and that it is the
// reader's when it is.
func onItem(n notification.Notification) string {
	about := n.Payload.About
	if about == nil || nouns[about.Kind] == "" {
		return ""
	}
	if mine(about.Owner, n.Recipient) {
		return " on your " + nouns[about.Kind]
	}
	return " on this " + nouns[about.Kind]
}

// mine reports whether owner is the recipient.
func mine(owner, recipient string) bool {
	owner = notification.NormalizeAddress(owner)
	return owner != "" && owner == notification.NormalizeAddress(recipient)
}

// mentions writes each @local(domain) token as the person it names, so that
// the reader sees a name or an address and markdown does not read its
// parentheses as a link (#2214). The tokens are read by the platform's one
// mention grammar, pkg/portal/mention.
func mentions(source string, f facts) string {
	for _, m := range mention.Scan(source) {
		source = strings.ReplaceAll(source, m.Raw, "@"+plainText(f.who(m.Email)))
	}
	return source
}

// receivedLetter is what the author of a General post is told (#2603). It
// never says who was told.
func receivedLetter(n notification.Notification, _ facts) letter {
	const heading, later = "Your feedback was received", "You will receive an email when someone replies."
	return letter{
		Subject: heading + ": " + cut(oneLine(n.Payload.ItemTitle), shorterName), Pre: later, Heading: heading,
		Paras:  []para{say(bold(n.Payload.ItemTitle)), say("It was sent to the feedback team. " + later)},
		Button: feedbackPage, Do: seeIt,
	}
}

// statusWords are what a change to a conversation is told as: the word that
// opens the subject, what the reader's own email is headed, what someone
// else's is, what the change is in a sentence, and the line after the subject.
type statusWords struct{ subject, yours, theirs, marked, pre string }

var statuses = map[string]statusWords{
	"resolved": {
		"Resolved", "Your feedback was resolved", "The feedback was resolved", "as resolved", " marked it as resolved.",
	},
	"open": {"Reopened", "Your feedback was reopened", "The feedback was reopened", "", " reopened it."},
	"wont_fix": {
		"Won’t fix", "Your feedback was closed", "The feedback was closed", "as Won’t fix", " marked it as Won’t fix.",
	},
	"answered": {
		"Answered", "Your feedback was answered", "The feedback was answered", "as answered", " marked it as answered.",
	},
	"acknowledged": {
		"Acknowledged", "Your feedback was acknowledged", "The feedback was acknowledged", "as acknowledged", " acknowledged it.",
	},
}

// statusLetter is a change to a conversation (#2908), in one form for the
// person whose feedback it is and in another for the others who take part.
func statusLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	w, known := statuses[p.Status]
	if !known {
		w = statusWords{"Updated", "Your feedback was updated", "The feedback was updated", "", " updated it."}
	}
	whose, heading, button := "your feedback", w.yours, feedbackPage
	if !p.Yours {
		whose, heading, button = "the feedback", w.theirs, viewFeedback
	}
	l := letter{
		Person: p.Actor, Subject: w.subject + ": " + whose + " on " + titled(p.ItemTitle, subjectName),
		Pre: f.who(p.Actor) + w.pre, Heading: heading, Button: button, Do: seeIt,
	}
	verb, tail := " marked ", " "+w.marked+"."
	switch {
	case p.Status == "open":
		verb, tail = " reopened ", "."
	case !known:
		verb, tail = " updated ", fullStop
	}
	switch {
	case !p.Yours:
		tail += " You are part of this conversation."
	case p.Status == "acknowledged":
		tail += " It is still open."
	}
	l.Paras = []para{say(f.full(p.Actor)+verb+whose+" on ", bold(p.ItemTitle), tail)}
	if p.Yours && p.Status == "resolved" {
		l.Paras = append(l.Paras, say("If the issue is not resolved, open the feedback and reply."))
	}
	return l
}

// checkLetter asks the author of feedback whether it is solved (#2908).
func checkLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	return letter{
		Person: p.Actor, Subject: "Please confirm: your feedback on " + titled(p.ItemTitle, subjectName),
		Pre: "Please check whether your feedback has been resolved.", Heading: "Has your feedback been resolved?",
		Paras: []para{
			say(f.full(p.Actor)+" has addressed your feedback on ", bold(p.ItemTitle), " and asks you to confirm that it is resolved."),
			say("If it is not resolved, the feedback will be reopened."),
		},
		Button: review, Do: review, Needs: true,
	}
}

// checkedLetter is the answer to that, for whoever asked (#3306).
func checkedLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	l := letter{
		Person: p.Actor, Subject: "Confirmed as resolved: feedback on " + titled(p.ItemTitle, subjectName),
		Pre: f.who(p.Actor) + " confirmed that it is resolved.", Heading: "Feedback confirmed as resolved",
		Paras:  []para{say(f.full(p.Actor)+" confirmed that the feedback on ", bold(p.ItemTitle), " is resolved.")},
		Button: viewFeedback, Do: seeIt,
	}
	if p.Status == "disputed" {
		quote := cut(p.Message, quoteLength)
		l.Subject = "Not resolved: feedback on " + titled(p.ItemTitle, subjectName)
		l.Pre, l.Heading = firstOf(oneLine(quote), f.who(p.Actor)+" reported that it is not resolved."), "Feedback not resolved"
		l.Paras = []para{say(f.full(p.Actor)+" reported that the feedback on ", bold(p.ItemTitle), " is not resolved. The feedback was reopened.")}
		l.Quote, l.Extra, l.Needs = quote, oneLine(quote), true
	}
	return l
}

// mentioned are the addresses a comment mentions.
func mentioned(source string) []string {
	found := mention.Scan(source)
	out := make([]string, 0, len(found))
	for _, m := range found {
		out = append(out, m.Email)
	}
	return out
}
