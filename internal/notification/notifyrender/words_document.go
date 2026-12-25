package notifyrender

import (
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// bodyLimit is how much of a document's text an email carries when it has a
// link to the rest. Some mail programs cut a longer email at a place of their
// own, and the last lines with it.
const bodyLimit = 60 * 1024

// documentLetter is a document sent to a channel or raised as an alert
// (#1720, #2909). Its title and its text are its writer's.
func documentLetter(n notification.Notification, _ facts) letter {
	p := n.Payload
	title := documentTitle(p)
	l := letter{Subject: cut(oneLine(title), subjectTitle), Heading: title, Button: documentButton(p), Do: documentButton(p)}
	if p.Document != nil {
		l.withBody(p.Document.Body)
		if note := p.Document.SuppressionNote(); note != "" {
			l.After = []string{note}
		}
	}
	return l
}

// documentTitle is a document's own title: a sentence its writer composed for
// this line, so nothing is put before it.
func documentTitle(p notification.Payload) string {
	if p.Document != nil && p.Document.Title != "" {
		return p.Document.Title
	}
	return p.ItemTitle
}

// withBody gives a letter a document's markdown.
func (l *letter) withBody(source string) {
	l.Body, l.BodyHTML = source, markdownHTML(source)
	l.Extra = cut(plainMarkdown(firstParagraph(source)), quoteLength)
	l.Pre = cut(l.Extra, preLength)
}

// shorten leaves the end of a long document to the page it links to.
func (l *letter) shorten() {
	if len(l.Body) <= bodyLimit || l.Link == "" {
		return
	}
	head := l.Body[:bodyLimit]
	if i := strings.LastIndex(head, "\n\n"); i > 0 {
		head = head[:i]
	}
	head = strings.ToValidUTF8(head, "")
	l.Body, l.BodyHTML, l.Rest = head, markdownHTML(head), true
}

// pages are the words of a button by where it leads.
var pages = []struct{ path, words string }{
	{"/portal/admin/storage", "Open Storage"},
	{"/portal/admin/webhooks", "Open Webhooks"},
	{"/portal/admin/api-catalogs", "Open API catalogs"},
	{"/portal/admin/platform-feedback", "Open the feedback"},
	{"/runs/", seeRun},
	{"/portal/assets/", openReport},
	{"/view/", openReport},
}

func documentButton(p notification.Payload) string {
	for _, page := range pages {
		if strings.Contains(p.Link, page.path) {
			return page.words
		}
	}
	return openIt
}

// messageLetter is a message or a report another person sent the reader by
// name (#3044). It says who, with the address, and which automation sent it.
func messageLetter(n notification.Notification, f facts) letter {
	p := n.Payload
	l := documentLetter(n, f)
	l.Person = p.Actor
	people := notification.PeopleMessage{}
	if p.People != nil {
		people = *p.People
	}
	who := f.full(p.Actor)
	if people.SenderName != "" {
		who, l.From = withAddress(user.Shown(people.SenderName, p.Actor), p.Actor), people.SenderName
	}
	switch {
	case people.Automation != "":
		l.Paras = []para{say("Sent by "+who+", by the automation ", bold(people.Automation), ".")}
	case l.Body != "":
		l.Paras = []para{say(who + " wrote:")}
	default:
		l.Paras = []para{say("Sent by " + who + ".")}
	}
	if p.ItemID != "" {
		l.Button = openReport
	}
	l.Do = l.Button
	l.Line = firstOf(l.From, f.who(p.Actor)) + " sent you " + titled(l.Heading, subjectName)
	return l
}

// RenderDocument renders one document with its attachments: files is what
// travels as MIME parts, links what the message names by link instead.
func (r *Renderer) RenderDocument(n notification.Notification, files []notification.File, links []AttachmentLink) (*Email, error) {
	batch := []notification.Notification{n}
	l := r.single(n)
	for _, file := range files {
		l.Files = append(l.Files, fileLine{Name: file.Name, Note: size(len(file.Data))})
	}
	for _, link := range links {
		note := "open it in the portal"
		if link.URL == "" {
			note = "it could not be sent"
		}
		l.Files = append(l.Files, fileLine{Name: link.Name, Note: note, URL: link.URL})
	}
	email, err := r.execute(l, r.closing(batch))
	if err != nil {
		return nil, err
	}
	email.Attachments = files
	applyReplyTo(email, batch)
	return email, nil
}

// AttachmentLink is an attachment a message names by link instead of carrying:
// one over the size a file may be, or one that could not be read.
type AttachmentLink struct {
	Name string
	URL  string
}

// AlertDocument renders a platform alert's payload as the document a channel
// carries: the subject of its email as the title, and the words of the email
// as the body. A failed run's document has the whole error and what the run
// printed, since a channel may be the only place its readers see them.
func AlertDocument(p notification.Payload) notification.Document {
	n := notification.Notification{Payload: p}
	l := compose(n, facts{now: now()})
	if l.Code != "" && p.Recovery == nil {
		l.Code = p.Message
	}
	return notification.Document{Title: l.Subject, Body: l.plainWords(), Link: p.Link}
}
