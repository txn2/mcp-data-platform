package pageframe

import (
	"html/template"
	"net/url"
	"slices"
	"strings"
)

// Card is a page that says one thing and offers the next step: a refusal, a
// question, an answer, a fault. Everything in it is text, escaped as it is
// drawn, so a card can name a person or a file without care. A page that needs
// more brings a template of its own to New.
type Card struct {
	// Warn and News are what just happened, above the heading.
	Warn, News Line
	Heading    string
	// At is the address the person is at, under the heading.
	At string
	// Quote is someone's own words, its line breaks kept.
	Quote string
	Lines []Line
	// Facts are names and values.
	Facts []Fact
	// Ways are separate ways on, each with its own heading and buttons.
	Ways []Way
	// Ask offers a message with the first of Actions that posts.
	Ask     bool
	Actions []Action
	// Code is a line to copy into a message, under its lead.
	CodeLead, Code string
	// More is what matters less, under the buttons.
	More []Line
	// Refresh loads an address by itself after some seconds, with no script.
	Refresh *Refresh
}

// Span is a piece of a line.
type Span struct {
	Text       string
	Bold, Mono bool
	Href       string
}

// Line is a sentence.
type Line []Span

// Say makes a line of strings and Spans.
func Say(parts ...any) Line {
	line := make(Line, 0, len(parts))
	for _, p := range parts {
		switch p := p.(type) {
		case Span:
			line = append(line, p)
		case string:
			line = append(line, Span{Text: p})
		}
	}
	return line
}

// Bold is a piece that stands out: a name, an address.
func Bold(text string) Span { return Span{Text: text, Bold: true} }

// Link is a piece that leads somewhere.
func Link(text, href string) Span { return Span{Text: text, Href: href} }

// Fact is a name and its value.
type Fact struct {
	Name  string
	Value string
	// Note is the smaller line under the value.
	Note string
}

// Way is one way on.
type Way struct {
	Heading string
	Lines   []Line
	Actions []Action
}

// Field is a hidden value a button posts.
type Field struct{ Name, Value string }

// Action is a button: a link to Href, or a form that posts Fields to Post.
type Action struct {
	Label string
	Href  string
	// App is an address of a program on this device, which Href does not
	// admit (AppLink).
	App     template.URL
	Post    string
	Fields  []Field
	Primary bool
}

// AppLink is an address with a scheme of its own, such as
// com.example.app://callback, for a button that opens a program on this
// device. The caller has checked who registered it. A scheme that would run
// or show something in this page is none.
func AppLink(address string) template.URL {
	u, err := url.Parse(address)
	if err != nil || u.Scheme == "" || slices.Contains([]string{"javascript", "vbscript", "data", "blob", "file", "about"}, strings.ToLower(u.Scheme)) {
		return ""
	}
	return template.URL(u.String()) // #nosec G203 -- a registered address, and no scheme that runs in the page
}

// Refresh is where a page goes by itself, and after how many seconds. An
// empty URL is the page itself.
type Refresh struct {
	Seconds int
	URL     string
}

// AskField is the name the message of Card.Ask is posted under, and
// AskLimit the most characters the page lets it hold.
const (
	AskField = "message"
	AskLimit = 1000
)

// AskLimit is the limit for the template.
func (Card) AskLimit() int { return AskLimit }

// AskField is the field's name for the template.
func (Card) AskField() string { return AskField }

// actions are what the "actions" template draws: Form names the form the
// message belongs to.
type actions struct {
	List []Action
	Ask  bool
}

// Buttons are the card's own buttons.
func (c Card) Buttons() any { return actions{List: c.Actions, Ask: c.Ask} }

// Buttons are the way's buttons.
func (w Way) Buttons() any { return actions{List: w.Actions} }

// CardParts are the templates "say", for a Line, and "actions", for a card's own
// source.
const CardParts = `{{define "say"}}{{range .}}{{if .Href}}<a href="{{.Href}}">{{.Text}}</a>{{else if .Bold}}<b{{if .Mono}} class="mono"{{end}}>{{.Text}}</b>{{else}}{{.Text}}{{end}}{{end}}{{end}}` +
	`{{define "actions"}}{{$ask := .Ask}}{{if .List}}<div class="actions">{{range $i, $a := .List}}{{if $a.Post}}<form method="post" action="{{$a.Post}}"{{if and $ask (eq $i 0)}} id="ask"{{end}}>{{range $a.Fields}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<button type="submit" class="btn{{if $a.Primary}} primary{{end}}">{{$a.Label}}</button></form>` +
	`{{else}}<a class="btn{{if $a.Primary}} primary{{end}}" href="{{if $a.App}}{{$a.App}}{{else}}{{$a.Href}}{{end}}">{{$a.Label}}</a>{{end}}{{end}}</div>{{end}}{{end}}`

const cardHTML = `{{define "head"}}{{with .Refresh}}{{if .URL}}<meta http-equiv="refresh" content="{{.Seconds}};url={{.URL}}">{{else}}<meta http-equiv="refresh" content="{{.Seconds}}">{{end}}{{end}}{{end}}` + CardParts +
	`{{if .Warn}}<div class="note" role="alert"><div>{{template "say" .Warn}}</div></div>{{end}}
{{if .News}}<div class="note info" role="status"><div>{{template "say" .News}}</div></div>{{end}}
<h1>{{.Heading}}</h1>
{{if .At}}<p class="at">{{.At}}</p>{{end}}
{{if .Quote}}<p class="lines">{{.Quote}}</p>{{end}}
{{range .Lines}}<p>{{template "say" .}}</p>
{{end}}{{if .Facts}}<dl class="facts">{{range .Facts}}<div><dt>{{.Name}}</dt><dd><b>{{.Value}}</b>{{if .Note}}<span class="quiet">{{.Note}}</span>{{end}}</dd></div>{{end}}</dl>
{{end}}{{range .Ways}}<div class="way"><h2>{{.Heading}}</h2>{{range .Lines}}<p>{{template "say" .}}</p>{{end}}{{template "actions" .Buttons}}</div>
{{end}}{{if .Ask}}<div class="field"><label for="ask-message">Message <span class="quiet">Optional</span></label><textarea id="ask-message" form="ask" name="{{.AskField}}" rows="3" maxlength="{{.AskLimit}}" aria-describedby="ask-hint"></textarea><span class="quiet" id="ask-hint">Say what you need it for. Up to 1,000 characters.</span></div>
{{end}}{{if .Code}}<p class="copy"><b>{{.CodeLead}}</b><span class="mono">{{.Code}}</span></p>
{{end}}{{template "actions" .Buttons}}
{{range .More}}<p class="quiet">{{template "say" .}}</p>
{{end}}`

// Cards draws a Card.
var Cards = New(cardHTML)
