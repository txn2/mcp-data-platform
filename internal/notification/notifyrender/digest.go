package notifyrender

import (
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// rowLimit is how many updates of each group a daily email lists. The rest
// are in the Inbox; someone without one is listed everything.
const rowLimit = 10

// weekday is the date a daily email is headed with.
const weekday = "Monday, January 2"

// dailyLetter is the email with a person's updates of a day: what waits for
// them first, then what they may want to know, with the updates about one item
// in one line (#3538).
func dailyLetter(ns []notification.Notification, f facts, inbox string) letter {
	stranger := f.stranger(ns[0].Recipient)
	parts := joined(ns)
	needs, rest := rowsOf(parts, f, stranger)
	channel := oneChannel(ns)
	day := f.now.In(zoneOr(f.zone)).Format(weekday)
	l := letter{Heading: day, Button: "Open Inbox", Link: inbox}
	l.Subject, l.Sub = dailySummary(len(needs), len(rest))
	if len(parts) == 1 && channel == "" && ns[0].Payload.ItemTitle != "" {
		about := updates(len(ns)) + " about "
		l.Subject = about + titled(ns[0].Payload.ItemTitle, lineName)
		l.Sub = about + "one " + nounOf(ns[0].Payload) + "."
		if len(needs) == 0 {
			l.Sub += " No action needed."
		}
	}
	l.Subject += ": " + day
	switch {
	case channel != "":
		posts := slices.Concat(needs, rest)
		l.Sub = toRead(len(posts))
		l.Button, l.Link = "", ""
		l.Groups = []group{{Title: "From the channel " + channel + " (" + number(len(posts)) + ")", Rows: posts}}
	case stranger:
		l.Sub = toRead(len(rest))
		l.Button, l.Link = "", ""
		l.Groups = []group{{Title: "Shared with you (" + number(len(rest)) + ")", Rows: rest}}
		l.After = []string{noAccountNeeded + " If a page asks you to sign in, you can request a sign-in link there."}
	default:
		l.Groups = append(groupOf("Action needed", needs, inbox), groupOf("Updates", rest, inbox)...)
	}
	if len(l.Groups) > 0 {
		l.Pre = l.Groups[0].Rows[0].Text
	}
	return l
}

// rowsOf are the lines of what waits for the reader, and of the rest. Nothing
// waits for a stranger, who cannot open the portal.
func rowsOf(parts [][]notification.Notification, f facts, stranger bool) (needs, rest []row) {
	for _, part := range parts {
		r, waits := rowOf(part, f)
		if waits && !stranger {
			needs = append(needs, r)
		} else {
			rest = append(rest, r)
		}
	}
	return needs, rest
}

func updates(n int) string { return count(n, "update") }

func toRead(n int) string { return updates(n) + " to read." }

// nounOf is what the item of an update is called.
func nounOf(p notification.Payload) string {
	if p.About != nil && nouns[p.About.Kind] != "" {
		return nouns[p.About.Kind]
	}
	return "item"
}

// oneChannel is the channel every update of a batch was posted to, "" for a
// batch that holds anything else. Its readers did not choose a daily email:
// the channel sends one.
func oneChannel(ns []notification.Notification) string {
	for _, n := range ns {
		if n.Channel == "" || n.Channel != ns[0].Channel {
			return ""
		}
	}
	return ns[0].Channel
}

func zoneOr(zone *time.Location) *time.Location {
	if zone == nil {
		return time.UTC
	}
	return zone
}

// dailySummary is the subject without its day, and the line under the heading.
func dailySummary(needs, rest int) (subject, sub string) {
	if needs == 0 {
		return updates(rest), toRead(rest) + " No action needed."
	}
	verb := " need your attention"
	if needs == 1 {
		verb = " needs your attention"
	}
	subject = count(needs, "item") + verb
	if rest > 0 {
		subject += ", " + number(rest) + " more to read"
	}
	return subject, subject + "."
}

// groupOf is one group of a daily email, or none when it is empty.
func groupOf(title string, rows []row, inbox string) []group {
	if len(rows) == 0 {
		return nil
	}
	g := group{Title: title + " (" + number(len(rows)) + ")", Rows: rows, Inbox: inbox}
	if len(rows) > rowLimit && inbox != "" {
		g.Rows, g.Left = rows[:rowLimit], len(rows)-rowLimit
	}
	return []group{g}
}

// joined puts the comments, feedback and mentions about one item together, in
// the place of the first of them. Every other update stands alone.
func joined(ns []notification.Notification) [][]notification.Notification {
	var out [][]notification.Notification
	place := map[string]int{}
	for _, n := range ns {
		key := ""
		if written(n.Payload.Kind) {
			key = aboutKey(n.Payload)
		}
		if i, ok := place[key]; ok && key != "" {
			out[i] = append(out[i], n)
			continue
		}
		place[key] = len(out)
		out = append(out, []notification.Notification{n})
	}
	return out
}

func written(kind string) bool {
	return kind == notification.KindComment || kind == notification.KindFeedback || kind == notification.KindMention
}

// itemOf is the item an update is about: a topic rather than its project, whose
// other topics are other items. Nil for a row that was written before items were
// noted.
func itemOf(p notification.Payload) *notification.About {
	switch {
	case p.About == nil || p.About.ID == "":
		return nil
	case ofTopic(p):
		return &notification.About{Kind: kindTopic, ID: p.ItemID}
	}
	return &notification.About{Kind: p.About.Kind, ID: p.About.ID}
}

// aboutKey names the item an update is about, or the conversation where there is
// none.
func aboutKey(p notification.Payload) string {
	if about := itemOf(p); about != nil {
		return about.Kind + ":" + about.ID
	}
	return p.ItemID
}

// rowOf is the line of one update, or of several about one item, and whether
// it waits for the reader.
func rowOf(part []notification.Notification, f facts) (r row, needs bool) {
	last := part[len(part)-1]
	l := compose(last, f)
	r = row{Text: firstOf(l.Line, l.Subject), Extra: cut(l.Extra, quoteLength), Do: firstOf(l.Do, openIt), Link: last.Payload.Link}
	if written(last.Payload.Kind) && r.Extra != "" {
		r.Extra = quoted(plainMarkdown(r.Extra))
	}
	if len(part) > 1 {
		what := " updates about "
		if all(part, notification.KindComment) {
			what = " comments on "
		}
		r.Text = number(len(part)) + what + titled(last.Payload.ItemTitle, subjectName) + ", latest from " + f.who(last.Payload.Actor)
		r.Do = "View"
	}
	if f.gone[aboutKey(last.Payload)] {
		r.Extra, r.Do, r.Link = "This item has been deleted.", "", ""
		return r, false
	}
	if r.Link == "" {
		r.Do = ""
	}
	return r, l.Needs
}

func all(part []notification.Notification, kind string) bool {
	for _, n := range part {
		if n.Payload.Kind != kind {
			return false
		}
	}
	return true
}

// items are what a batch is about, for the lookup of what was deleted since.
func items(ns []notification.Notification) []notification.About {
	var out []notification.About
	seen := map[string]bool{}
	for _, n := range ns {
		about := itemOf(n.Payload)
		if about == nil || seen[aboutKey(n.Payload)] {
			continue
		}
		seen[aboutKey(n.Payload)] = true
		out = append(out, *about)
	}
	return out
}

// people are the addresses a batch names, for the lookup of their names: who
// did each thing, who it went to, and who a comment mentions.
func people(ns []notification.Notification) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Recipient, n.Payload.Actor)
		if c := n.Payload.Connection; c != nil {
			out = append(out, c.AuthorizedBy)
		}
		if strings.Contains(n.Payload.Message, "@") && written(n.Payload.Kind) {
			out = append(out, mentioned(n.Payload.Message)...)
		}
	}
	seen, kept := map[string]bool{"": true}, out[:0]
	for _, address := range out {
		if address = notification.NormalizeAddress(address); !seen[address] {
			seen[address] = true
			kept = append(kept, address)
		}
	}
	return kept
}
