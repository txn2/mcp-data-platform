package notifyrender

import (
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// How a request was answered, as a payload's Status carries it
// (approval.Status*, accessreq.Status*).
const (
	answerApproved = "approved"
	answerDenied   = "denied"
	answerDeclined = "declined"
	answerExpired  = "expired"
	answerPending  = "pending"
)

// approvalLetter asks the reader to approve something (#2437).
func approvalLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	what := capital(p.ItemTitle)
	waits, until := "It waits until you or someone else answers", "It waits until someone answers."
	if !p.Until.IsZero() {
		waits += ", until " + f.day(p.Until) + " at the latest"
		until = "It waits until " + f.day(p.Until) + fullStop
	}
	return letter{
		Person: p.Actor, Subject: f.who(p.Actor) + " needs your approval: " + cut(oneLine(what), shorterName),
		Pre: until, Heading: what, Paras: []para{say(f.full(p.Actor) + " asks for approval of this. " + waits + fullStop)},
		Quote: cut(p.Message, quoteLength), Button: "Look at it and answer", Do: "Answer", Extra: quotedIf(oneLine(p.Message)), Needs: true,
	}
}

// approvedLetter is how a request for approval ended.
func approvedLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	what, who := capital(p.ItemTitle), f.who(p.Actor)
	l := letter{Person: p.Actor, Button: openIt, Quote: cut(p.Message, quoteLength), Do: seeIt}
	wrote := fullStop
	if l.Quote != "" {
		wrote = ", and wrote:"
	}
	name := cut(oneLine(what), subjectName)
	switch p.Status {
	case answerApproved:
		l.Subject, l.Pre, l.Heading = "Approved: "+name, who+" said yes.", "Your request was approved"
		l.Paras = []para{say(f.full(p.Actor)+" approved ", bold(what), wrote)}
	case answerDenied:
		l.Subject, l.Pre, l.Heading = "Not approved: "+name, who+" said no.", "Your request was not approved"
		l.Paras = []para{say(f.full(p.Actor)+" did not approve ", bold(what), wrote)}
	case answerExpired:
		l.Person = ""
		l.Subject, l.Pre, l.Heading = "Nobody answered: "+name, "Your request has ended.", "Nobody answered your request"
		l.Paras = []para{
			say("Your request “", bold(what), "” has ended, because nobody answered it in time. What you asked for was not done."),
			say("Do you still need it? Run the automation again, and tell someone who can answer."),
		}
		l.Quote = ""
	default:
		l.Subject, l.Pre, l.Heading = "Answered: "+name, who+" answered your request.", "Your request was answered"
		l.Paras, l.Quote = []para{say(p.Message)}, ""
	}
	return l
}

// accessLetter asks an owner, or an administrator, to let someone in (#2090).
func accessLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	verb := " wants to open "
	if p.Access == accessEditor {
		verb = " wants to change "
	}
	first := f.full(p.Actor) + " asks for access"
	if p.About != nil && nouns[p.About.Kind] != "" {
		first += " to this " + nouns[p.About.Kind]
	}
	first += fullStop
	if p.About != nil && mine(p.About.Owner, n.Recipient) {
		first += " It is yours, so you decide."
	}
	quote, heading := cut(p.Message, quoteLength), p.ItemTitle
	if itemName(p, 0) == wholePortal {
		heading = capital(wholePortal)
	}
	return letter{
		Person: p.Actor, Subject: f.who(p.Actor) + verb + itemName(p, subjectName),
		Pre: firstOf(quotedIf(oneLine(quote)), "Answer yes or no."), Heading: heading, Paras: []para{say(first)},
		Quote: quote, Button: "Answer the request", Do: "Answer", Extra: quotedIf(oneLine(quote)), Needs: true,
	}
}

// wholePortal is what a request for the portal itself is called
// (accessreq.TargetPortal), which has no name to put in quotation marks.
const wholePortal = "the portal"

// itemName is what a request is for, as a sentence names it, cut to limit
// unless that is zero.
func itemName(p notification.Payload, limit int) string {
	switch {
	case p.About == nil && p.ItemTitle == wholePortal:
		return wholePortal
	case limit == 0:
		return quoted(p.ItemTitle)
	}
	return titled(p.ItemTitle, limit)
}

func quotedIf(text string) string {
	if text == "" {
		return ""
	}
	return quoted(text)
}

// admittedLetter is the answer to a request for access.
func admittedLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	name, who := itemName(p, subjectName), f.who(p.Actor)
	l := letter{Person: p.Actor, Do: openIt}
	switch p.Status {
	case answerApproved:
		first := f.full(p.Actor) + " said yes to your request."
		if may := allows(p.Access, ""); may != "" {
			first += " " + may
		}
		l.Subject, l.Pre, l.Heading = "Yes: you can open "+name, who+" said yes.", "You can open "+itemName(p, 0)
		l.Paras, l.Button = []para{say(first)}, openIt
	case answerDeclined:
		l.Subject, l.Pre, l.Heading = "No: you cannot open "+name, who+" said no.", "You cannot open "+itemName(p, 0)
		l.Quote = cut(p.Message, quoteLength)
		first := " said no to your request."
		if l.Quote != "" {
			first = " said no to your request, and wrote:"
		}
		l.Paras = []para{say(f.full(p.Actor) + first)}
		l.More = []para{say("Do you still need it? Write to them.")}
	case answerPending:
		l.Subject, l.Heading = "Waiting again: your request to open "+name, "Your request waits again"
		l.Pre = who + " took the answer back."
		l.Paras = []para{say(f.full(p.Actor)+" took back the answer to your request to open ", bold(p.ItemTitle), ". It waits again.")}
	default:
		l.Subject, l.Pre, l.Heading = "Answered: your request to open "+name, who+" answered it.", "Your request was answered"
		l.Paras, l.Button = []para{say(p.Message)}, openIt
	}
	return l
}

// waitingLetter is a queue that has waited too long: requests for an answer
// (#2437) or insights for a review (#803).
func waitingLetter(q *notification.ReviewQueue, one, forWhat, more, button string) letter {
	l := letter{Subject: capital(one) + "s wait" + forWhat, Button: button, Do: button, Needs: true}
	if q != nil && q.Pending > 0 {
		waits := " wait"
		if q.Pending == 1 {
			waits = " waits"
		}
		l.Subject = count(q.Pending, one) + waits + forWhat
	}
	l.Heading = l.Subject
	if q != nil && q.OldestAgeDays > 0 {
		l.Pre = "The oldest has waited for " + count(q.OldestAgeDays, "day") + fullStop
		first := l.Pre
		if q.StaleCount > 1 && q.StaleAfterDays > 0 {
			first += " " + number(q.StaleCount) + " have waited for " + count(q.StaleAfterDays, "day") + " or more."
		}
		l.Paras = append(l.Paras, say(first))
	}
	if more != "" {
		l.Paras = append(l.Paras, say(more))
	}
	return l
}

func approvalsLetter(n notification.Notification, _ facts) letter {
	return waitingLetter(n.Payload.Review, "request", " for an answer", "", "Open Approvals")
}

func insightsLetter(n notification.Notification, _ facts) letter {
	return waitingLetter(n.Payload.Review, "insight", " for review",
		"They become part of the shared knowledge when someone has reviewed them.", "Review them")
}

// insightLetter is what a reviewer decided about an insight (#3339).
func insightLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	quote := cut(p.Message, quoteLength)
	l := letter{Person: p.Actor, Quote: quote, Button: "Open the insight", Do: seeIt}
	name := titled(p.ItemTitle, subjectName)
	verb, tail := " marked your insight “", "” as outdated."
	var more string
	switch p.Status {
	case answerApproved:
		l.Subject, l.Heading = "Approved: your insight "+name, "Your insight was approved"
		verb, tail = " approved your insight “", "”."
		more = "A reviewer agrees that it is true. After it is added to a page or the catalog, everyone can find it."
	case answerDeclined:
		l.Subject, l.Heading = "Not approved: your insight "+name, "Your insight was not approved"
		verb, tail = " did not approve your insight “", "”."
		more = "Your assistant no longer uses it. You can correct it and send it again."
	default:
		l.Subject, l.Heading = "Outdated: your insight "+name, "Your insight is outdated"
		more = "It no longer appears in search."
	}
	l.Pre = firstOf(oneLine(quote), more)
	l.Paras, l.More = []para{say(f.full(p.Actor)+verb, bold(p.ItemTitle), tail)}, []para{say(more)}
	return l
}

// verifyLetter says that an asset's Verified badge ends (#2503).
func verifyLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	l := letter{
		Subject: "Verify again soon: " + titled(p.ItemTitle, subjectName), Pre: "After that it loses its Verified badge.",
		Heading: p.ItemTitle, Paras: []para{say(firstOf(p.Message, "This asset loses its Verified badge soon."))},
		Button: openAsset, Do: "Verify it again", Needs: true,
	}
	if !p.Until.IsZero() {
		day := f.day(p.Until)
		l.Subject = "Verify again before " + day + ": " + titled(p.ItemTitle, subjectName)
		l.Paras = []para{say("This asset loses its Verified badge on " + day + fullStop)}
	}
	l.More = []para{say("Is it still right? Then verify it again.")}
	return l
}

// goneLetter says that something an asset of the reader's uses was deleted
// (#3364).
func goneLetter(n notification.Notification, _ facts) letter {
	p := n.Payload
	return letter{
		Subject: "Something was deleted that " + titled(p.ItemTitle, shorterName) + " uses", Pre: oneLine(p.Message),
		Heading: p.ItemTitle, Paras: []para{say(p.Message)}, Button: openAsset, Extra: oneLine(p.Message), Do: openAsset,
	}
}

// addressLetter says that an administrator added an address to the reader's
// account (#2883). It is always sent, so that one nobody asked for is seen.
func addressLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	const heading = "An address was added to your account"
	when := fullStop
	if !n.CreatedAt.IsZero() {
		when = " " + f.on(n.CreatedAt) + fullStop
	}
	tell := " Tell an administrator now. They can remove it."
	if f.help != "" {
		tell = " Tell an administrator now, or write to " + f.help + ". They can remove it."
	}
	return letter{
		Subject: heading, Pre: "If this was not expected, tell an administrator now.", Heading: heading,
		Paras: []para{
			say(f.full(p.Actor)+", an administrator, added ", bold(p.ItemTitle), when),
			say("Whoever signs in with that address now opens your account: everything you own, " +
				"everything that was shared with you, and your personas."),
			say(bold("You do not know this address?"), tell),
		},
	}
}

// libraryLetter says that a library the reader's automations load is no
// longer trusted (#2880).
func libraryLetter(n notification.Notification, _ facts) letter {
	p := n.Payload
	names := strings.Split(p.Message, ", ")
	subject, use := number(len(names))+" of your automations use", "These automations of yours use it: "
	if len(names) == 1 {
		subject, use = "1 of your automations uses", "This automation of yours uses it: "
	}
	return letter{
		Subject: subject + " a library that is no longer trusted", Pre: "They still run, with the versions they have.",
		Heading: "The library " + quoted(p.ItemTitle) + " is no longer trusted",
		Paras: []para{
			say(use, bold(p.Message), fullStop),
			say("They still run, with the versions they have. They cannot take a newer version until an administrator trusts the library again."),
		},
		Button: "Open the automation", Do: "Open the automation",
	}
}
