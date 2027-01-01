package notifyrender

import (
	htmltemplate "html/template"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// letter is what one notification says (#3538). Every kind fills one in, and
// both parts of the email, the Inbox and a chat channel are written from it.
type letter struct {
	// Person is the address of whoever did it, and From their name.
	Person, From string
	Subject      string
	// Pre is what a mail program shows after the subject. It adds something
	// the subject does not say.
	Pre     string
	Heading string
	Sub     string
	Paras   []para
	// Quote is what a person wrote. QuoteHTML draws it when it is markdown.
	Quote     string
	QuoteHTML htmltemplate.HTML
	// Code is an error, a few lines of it.
	Code string
	More []para
	// Body is a document's markdown, and BodyHTML the same drawn.
	Body     string
	BodyHTML htmltemplate.HTML
	// Rest is true when the document goes on at Link.
	Rest   bool
	Groups []group
	Files  []fileLine
	// Button is the one thing to press, and Link where it leads.
	Button, Link string
	After        []string
	// Line is the update in the daily email, Extra what it adds, and Do the
	// words of its link. Needs marks one that waits for the reader.
	Line, Extra, Do string
	Needs           bool
}

// group is one part of the daily email. Left is how many of it the Inbox
// holds beyond the rows.
type group struct {
	Title string
	Rows  []row
	Left  int
	Inbox string
}

// row is one update in the daily email.
type row struct {
	Text, Extra string
	ExtraHTML   htmltemplate.HTML
	Do, Link    string
}

// fileLine is a file that came with a message, or a link to one that did not.
type fileLine struct{ Name, Note, URL string }

// span is a piece of a paragraph, and para a paragraph.
type (
	span struct {
		Text string
		Bold bool
	}
	para []span
	bold string
)

// say writes a paragraph of strings and bold strings.
func say(parts ...any) para {
	out := make(para, 0, len(parts))
	for _, p := range parts {
		switch v := p.(type) {
		case string:
			out = append(out, span{Text: v})
		case bold:
			out = append(out, span{Text: string(v), Bold: true})
		}
	}
	return out
}

func (p para) String() string {
	var b strings.Builder
	for _, s := range p {
		_, _ = b.WriteString(s.Text)
	}
	return b.String()
}

// facts are what a letter's words depend on beside the notification.
type facts struct {
	// people are the names of the addresses that have an account, "" for one
	// without a name. Nil when they were not read.
	people map[string]string
	gone   map[string]bool
	zone   *time.Location
	now    time.Time
	help   string
}

// name is a person's name, or "" when none is known.
func (f facts) name(address string) string { return f.people[notification.NormalizeAddress(address)] }

// who is a person's name, or their address.
func (f facts) who(address string) string {
	if user.Unconfirmed(address) {
		return user.Shown(f.name(address), address)
	}
	if n := f.name(address); n != "" {
		return n
	}
	if address == "" {
		return "Someone"
	}
	return address
}

// full is a person's name with the address, so that the reader can check it.
func (f facts) full(address string) string {
	return withAddress(f.who(address), address)
}

// withAddress is a name with the address behind it, when there is one to check.
func withAddress(name, address string) string {
	if name == address || address == "" || user.Unconfirmed(address) {
		return name
	}
	return name + " (" + address + ")"
}

// stranger reports whether an address is known to have no account.
func (f facts) stranger(address string) bool {
	if f.people == nil {
		return false
	}
	_, known := f.people[notification.NormalizeAddress(address)]
	return !known
}

// at is a moment in the past or ahead: "today at 2:00 AM, Chicago time".
func (f facts) at(t time.Time) string {
	return timewords.DayWord(t, f.now, f.zone) + " at " + timewords.ClockAt(t, f.zone)
}

// on is a moment with its date: "on December 19 at 9:15 AM, Chicago time".
func (f facts) on(t time.Time) string {
	return "on " + timewords.Day(t, f.now, f.zone) + " at " + timewords.ClockAt(t, f.zone)
}

func (f facts) day(t time.Time) string { return timewords.Day(t, f.now, f.zone) }

// Lengths, in characters.
const (
	subjectName  = 70
	shorterName  = 60
	subjectTitle = 120
	quoteLength  = 240
	lineName     = 50
	preLength    = 140
	alertTitle   = 100
)

// cut shortens text to limit characters at the last space before it, and
// marks the cut.
func cut(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	short := string(runes[:limit])
	if i := strings.LastIndexAny(short, " \n\t"); i > len(short)/2 {
		short = short[:i]
	}
	return strings.TrimRight(short, " \n\t.,;:") + "…"
}

// oneLine is text with each line break a space.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// quoted puts a name in quotation marks.
func quoted(name string) string { return "“" + name + "”" }

// titled is the name a subject carries, cut and in quotation marks.
func titled(name string, limit int) string { return quoted(cut(oneLine(name), limit)) }

// capital is text beginning with a capital letter.
func capital(text string) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return ""
	}
	return strings.ToUpper(string(runes[:1])) + string(runes[1:])
}

// count is a number and what is counted, "1 file" or "3 files".
func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return number(n) + " " + one + "s"
}

// number writes a whole number with a comma at the thousands.
func number(n int) string {
	const group = 3
	s := strconv.Itoa(n)
	for i := len(s) - group; i > 0; i -= group {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// size is a file's size as people read it.
func size(bytes int) string {
	const step, whole, float64Bits = 1024, 10, 64
	if bytes < step {
		return count(bytes, "byte")
	}
	v, unit := float64(bytes)/step, "KB"
	if v >= step {
		v, unit = v/step, "MB"
	}
	digits := 1
	if v >= whole {
		digits = 0
	}
	return strings.TrimSuffix(strconv.FormatFloat(v, 'f', digits, float64Bits), ".0") + " " + unit
}

// plainWords are what the letter says, without the heading: what a channel
// carries, and what an Inbox row quotes the start of.
func (l letter) plainWords() string {
	var parts []string
	for _, p := range l.Paras {
		parts = append(parts, p.String())
	}
	if l.Quote != "" {
		parts = append(parts, l.Quote)
	}
	if l.Code != "" {
		parts = append(parts, l.Code)
	}
	for _, p := range l.More {
		parts = append(parts, p.String())
	}
	if l.Body != "" {
		parts = append(parts, l.Body)
	}
	return strings.Join(append(parts, l.After...), "\n\n")
}

// since is a moment something began: "December 19 at 2:00 AM".
func (f facts) since(t time.Time) string { return f.day(t) + " at " + timewords.Clock(t, f.zone) }

// nextRun is when an automation runs next, the zero time when that is not
// known.
func nextRun(p notification.Payload) time.Time {
	if p.Run == nil {
		return time.Time{}
	}
	return p.Run.NextAt
}

// QuotedText is the quote as a plain text email marks one.
func (l letter) QuotedText() string { return marked(l.Quote, "> ") }

// CodeText is the error with each line set in.
func (l letter) CodeText() string { return marked(l.Code, "    ") }

func marked(text, mark string) string { return mark + strings.ReplaceAll(text, "\n", "\n"+mark) }

// FilesTitle is "1 file" or "3 files".
func (l letter) FilesTitle() string { return count(len(l.Files), "file") }
