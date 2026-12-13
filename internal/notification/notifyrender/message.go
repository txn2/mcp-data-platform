package notifyrender

import (
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// carriesDocument reports whether a kind's payload is a document, which a
// digest cuts to its first paragraph.
func carriesDocument(kind string) bool {
	switch kind {
	case notification.KindChannel, notification.KindAlert, notification.KindMessage:
		return true
	}
	return false
}

// digestBody is a document's entry in a digest: its first paragraph, under
// the line saying who sent it when a person did.
func digestBody(p notification.Payload) string {
	body := firstParagraph(channelBody(p))
	if p.Kind == notification.KindMessage {
		return messageBody(p, body)
	}
	return body
}

// messageSubject is the line a message from a person is told in (#3044): who
// sent it, by name when the directory holds one, and its title.
func messageSubject(p notification.Payload) string {
	return fmt.Sprintf("%s sent you %s", messageSender(p), channelSubject(p))
}

// messageSender is the sender's name, or their address.
func messageSender(p notification.Payload) string {
	if p.People != nil && p.People.SenderName != "" {
		return p.People.SenderName
	}
	return p.Actor
}

// messageBody opens a message with who it is from: the sender's address, so a
// name alone never stands for a person, and the automation that sent it.
func messageBody(p notification.Payload, body string) string {
	from := "From " + p.Actor
	if name := messageSender(p); name != p.Actor {
		from = fmt.Sprintf("From %s (%s)", plainText(name), p.Actor)
	}
	if p.People != nil && p.People.Automation != "" {
		from += ", from the automation " + plainText(p.People.Automation)
	}
	from += "."
	if body == "" {
		return from
	}
	return from + "\n\n" + body
}

// plainText keeps a name from being read as the markdown around it.
func plainText(s string) string {
	return markdownMarks.Replace(s)
}

// markdownMarks escapes the characters markdown gives a meaning to.
var markdownMarks = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "[", `\[`, "]", `\]`,
	"<", `\<`, "!", `\!`, "~", `\~`, "|", `\|`)

// messageLinkText labels a message's link: the report it published, or
// whatever its sender pointed at.
func messageLinkText(p notification.Payload) string {
	if p.ItemID != "" {
		return "Open report"
	}
	return channelLinkText
}
