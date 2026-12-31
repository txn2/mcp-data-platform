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

// approvalLetter asks the reader to approve something (#2437). Their own
// assistant or automation may have asked for it (#3600): the letter says so
// rather than name them to themselves.
func approvalLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	what := capital(p.ItemTitle)
	waits, until := "The request is waiting for you or another approver", "Waiting for approval."
	if !p.Until.IsZero() {
		waits += ". It expires on " + f.day(p.Until)
		until = "Expires on " + f.day(p.Until) + fullStop
	}
	subject, asks := f.who(p.Actor)+" requests your approval: ", f.full(p.Actor)+" requests approval. "
	if mine(p.Actor, n.Recipient) {
		subject, asks = "Your approval is needed: ", "Your assistant or one of your automations requests approval. "
	}
	return letter{
		Person: p.Actor, Subject: subject + cut(oneLine(what), shorterName),
		Pre: until, Heading: what, Paras: []para{say(asks + waits + fullStop)},
		Quote: cut(p.Message, quoteLength), Button: "Review request", Do: review, Extra: quotedIf(oneLine(p.Message)), Needs: true,
	}
}

// handedLetter says that somebody handed the reader a waiting request (#3710).
func handedLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	what := capital(p.ItemTitle)
	first := f.full(p.Actor) + " handed this request to you"
	if p.Message != "" {
		first += " with this message:"
	} else {
		first += fullStop
	}
	return letter{
		Person: p.Actor, Subject: f.who(p.Actor) + " handed you a request: " + cut(oneLine(what), shorterName),
		Pre: "It is waiting for your decision.", Heading: what, Paras: []para{say(first)},
		Quote: cut(p.Message, quoteLength), Button: "Review request", Do: review, Extra: quotedIf(oneLine(p.Message)), Needs: true,
	}
}

// reminderLetter reminds the reader of a request that waits on them (#3710).
func reminderLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	what := capital(p.ItemTitle)
	first := "This request is still waiting for your decision."
	if p.Actor != "" {
		first = f.full(p.Actor) + " reminds you of this request. It is waiting for your decision."
	}
	return letter{
		Person: p.Actor, Subject: "Reminder: " + cut(oneLine(what), subjectName), Pre: "It is waiting for your decision.",
		Heading: what, Paras: []para{say(first)}, Button: "Review request", Do: review, Needs: true,
	}
}

// approvedLetter is how a request for approval ended.
func approvedLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	what, who := capital(p.ItemTitle), f.who(p.Actor)
	l := letter{Person: p.Actor, Button: openIt, Quote: cut(p.Message, quoteLength), Do: seeIt}
	wrote := fullStop
	if l.Quote != "" {
		wrote = " with this comment:"
	}
	name := cut(oneLine(what), subjectName)
	switch p.Status {
	case answerApproved:
		l.Subject, l.Pre, l.Heading = "Approved: "+name, "Approved by "+who+fullStop, "Your request was approved"
		l.Paras = []para{say(f.full(p.Actor)+" approved ", bold(what), wrote)}
	case answerDenied:
		l.Subject, l.Pre, l.Heading = "Declined: "+name, "Declined by "+who+fullStop, "Your request was declined"
		l.Paras = []para{say(f.full(p.Actor)+" declined ", bold(what), wrote)}
	case answerExpired:
		l.Person = ""
		l.Subject, l.Pre, l.Heading = "Expired: "+name, "Your request has expired.", "Your request has expired"
		l.Paras = []para{
			say("Your request “", bold(what), "” expired because it was not answered in time. No changes were made."),
			say("If you still need it, run the automation again and contact an approver."),
		}
		l.Quote = ""
	default:
		l.Subject, l.Pre, l.Heading = "Update: "+name, who+" responded to your request.", "Update on your request"
		l.Paras, l.Quote = []para{say(p.Message)}, ""
	}
	return l
}

// accessLetter asks an owner, or an administrator, to let someone in (#2090).
func accessLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	verb := " requests access to "
	if p.Access == accessEditor {
		verb = " requests edit access to "
	}
	first := f.full(p.Actor) + " requests access"
	if p.About != nil && nouns[p.About.Kind] != "" {
		first += " to this " + nouns[p.About.Kind]
	}
	first += fullStop
	if p.About != nil && mine(p.About.Owner, n.Recipient) {
		first += " You receive this request because you are the owner."
	}
	quote, heading := cut(p.Message, quoteLength), p.ItemTitle
	if itemName(p, 0) == wholePortal {
		heading = capital(wholePortal)
	}
	return letter{
		Person: p.Actor, Subject: f.who(p.Actor) + verb + itemName(p, subjectName),
		Pre: firstOf(quotedIf(oneLine(quote)), "Approve or decline this request."), Heading: heading, Paras: []para{say(first)},
		Quote: quote, Button: "Review request", Do: review, Extra: quotedIf(oneLine(quote)), Needs: true,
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
		first := f.full(p.Actor) + " approved your request."
		if may := allows(p.Access, ""); may != "" {
			first += " " + may
		}
		l.Subject, l.Pre, l.Heading = "Access granted: "+name, "Approved by "+who+fullStop, "You now have access to "+itemName(p, 0)
		l.Paras, l.Button = []para{say(first)}, openIt
	case answerDeclined:
		l.Subject, l.Pre, l.Heading = "Access declined: "+name, "Declined by "+who+fullStop, "Access to "+itemName(p, 0)+" was declined"
		l.Quote = cut(p.Message, quoteLength)
		first := " declined your request."
		if l.Quote != "" {
			first = " declined your request with this comment:"
		}
		l.Paras = []para{say(f.full(p.Actor) + first)}
		l.More = []para{say("If you still need access, contact them.")}
	case answerPending:
		l.Subject, l.Heading = "Pending again: your request for "+name, "Your request is pending again"
		l.Pre = who + " withdrew the decision."
		l.Paras = []para{say(f.full(p.Actor)+" withdrew the decision on your request for access to ", bold(p.ItemTitle), ". The request is pending again.")}
	default:
		l.Subject, l.Pre, l.Heading = "Update: your request for "+name, who+" responded to it.", "Update on your request"
		l.Paras, l.Button = []para{say(p.Message)}, openIt
	}
	return l
}

// waitingLetter is a queue that has waited too long: requests for an answer
// (#2437) or insights for a review (#803).
func waitingLetter(q *notification.ReviewQueue, one, forWhat, more, button string) letter {
	l := letter{Subject: capital(one) + "s waiting" + forWhat, Button: button, Do: button, Needs: true}
	if q != nil && q.Pending > 0 {
		waits := " waiting"
		l.Subject = count(q.Pending, one) + waits + forWhat
	}
	l.Heading = l.Subject
	if q != nil && q.OldestAgeDays > 0 {
		l.Pre = "The oldest has been waiting for " + count(q.OldestAgeDays, "day") + fullStop
		first := l.Pre
		if q.StaleCount > 1 && q.StaleAfterDays > 0 {
			first += " " + number(q.StaleCount) + " have been waiting for " + count(q.StaleAfterDays, "day") + " or more."
		}
		l.Paras = append(l.Paras, say(first))
	}
	if more != "" {
		l.Paras = append(l.Paras, say(more))
	}
	return l
}

func approvalsLetter(n notification.Notification, _ facts) letter {
	return waitingLetter(n.Payload.Review, "request", " for a decision", "", "Open Approvals")
}

func insightsLetter(n notification.Notification, _ facts) letter {
	return waitingLetter(n.Payload.Review, "insight", " for review",
		"Approved insights can be added to the shared knowledge.", "Review insights")
}

// insightLetter is what a reviewer decided about an insight (#3339).
func insightLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	quote := cut(p.Message, quoteLength)
	l := letter{Person: p.Actor, Quote: quote, Button: "View insight", Do: seeIt}
	name := titled(p.ItemTitle, subjectName)
	verb, tail := " marked your insight “", "” as outdated."
	var more string
	switch p.Status {
	case answerApproved:
		l.Subject, l.Heading = "Approved: your insight "+name, "Your insight was approved"
		verb, tail = " approved your insight “", "”."
		more = "It will be available to everyone after it has been added to a page or the catalog."
	case answerDeclined:
		l.Subject, l.Heading = "Declined: your insight "+name, "Your insight was declined"
		verb, tail = " declined your insight “", "”."
		more = "Your assistant no longer uses it. You can edit it and submit it again."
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
		Subject: "Verification expires soon: " + titled(p.ItemTitle, subjectName), Pre: "The Verified badge will be removed when the verification expires.",
		Heading: p.ItemTitle, Paras: []para{say(firstOf(p.Message, "The verification of this asset expires soon."))},
		Button: openAsset, Do: "Verify", Needs: true,
	}
	if !p.Until.IsZero() {
		day := f.day(p.Until)
		l.Subject = "Verification expires on " + day + ": " + titled(p.ItemTitle, subjectName)
		l.Paras = []para{say("The verification of this asset expires on " + day + ". The Verified badge will then be removed.")}
	}
	l.More = []para{say("If the content is still correct, verify it again.")}
	return l
}

// goneLetter says that something an asset of the reader's uses was deleted
// (#3364).
func goneLetter(n notification.Notification, _ facts) letter {
	p := n.Payload
	return letter{
		Subject: "An item used by " + titled(p.ItemTitle, shorterName) + " was deleted", Pre: oneLine(p.Message),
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
	tell := " Contact an administrator to have it removed."
	if f.help != "" {
		tell = " Contact an administrator or write to " + f.help + " to have it removed."
	}
	return letter{
		Subject: heading, Pre: "If you did not expect this, contact an administrator.", Heading: heading,
		Paras: []para{
			say(f.full(p.Actor)+", an administrator, added ", bold(p.ItemTitle), when),
			say("Anyone who signs in with this address has access to your account, including everything you own, " +
				"everything shared with you and your personas."),
			say(bold("If you do not recognize this address:"), tell),
		},
	}
}

// libraryLetter says that a library the reader's automations load is no
// longer trusted (#2880).
func libraryLetter(n notification.Notification, _ facts) letter {
	p := n.Payload
	names := strings.Split(p.Message, ", ")
	subject, use := number(len(names))+" of your automations use", "Your automations that use it: "
	if len(names) == 1 {
		subject, use = "1 of your automations uses", "Your automation that uses it: "
	}
	return letter{
		Subject: subject + " a library that is no longer trusted", Pre: "They continue to run with their current version.",
		Heading: "The library " + quoted(p.ItemTitle) + " is no longer trusted",
		Paras: []para{
			say(use, bold(p.Message), fullStop),
			say("They continue to run with their current version. They cannot be updated to a newer version until an administrator trusts the library again."),
		},
		Button: "Open automation", Do: "Open automation",
	}
}
