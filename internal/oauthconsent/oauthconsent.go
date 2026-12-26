// Package oauthconsent draws the pages of "Connect an application" (#3532):
// the question whether an application that registered itself may act for the
// person, what the answer did, and what a browser reads when there is nothing
// to answer. Who may answer, and once, is pkg/oauth's.
package oauthconsent

import (
	"cmp"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/refnumber"
	"github.com/txn2/mcp-data-platform/internal/timewords"
)

const (
	// Answerable is how long the question can be answered, and warnAt how
	// long before its end the page says so.
	Answerable = 10 * time.Minute
	warnAt     = 2 * time.Minute

	// onAfter is how many seconds the answer stands before the browser goes
	// back to the application.
	onAfter = 3

	nameLimit = 200
	day       = 24 * time.Hour

	nothing = "The application was not connected"
)

// Reach is what an application could do as the person.
type Reach struct {
	// Known is false where nothing says what the person may do.
	Known bool
	// Read and Change are the connections it could read and change data in.
	Read, Change []string
	// Own is reading and changing the person's assets, resources and
	// projects; Act is starting automations and sending messages.
	Own, Act bool
}

// Empty reports an account that may do nothing here.
func (r Reach) Empty() bool {
	return r.Known && len(r.Read)+len(r.Change) == 0 && !r.Own && !r.Act
}

// Question is one application asking.
type Question struct {
	Person, Client, RedirectURI string
	// ID names the question, Post is where its answer goes and Other where
	// the person signs in with another account.
	ID, Post, Other string
	Asked           time.Time
	Reach           Reach
	// Lasts is how long a connection lives after its last use.
	Lasts time.Duration
}

// Pages draws in the deployment's frame.
type Pages struct {
	Of  pageframe.Deployment
	Now func() time.Time
}

func (p Pages) now() time.Time {
	if p.Now == nil {
		return time.Now()
	}
	return p.Now()
}

// ask is what the question's template draws.
type ask struct {
	Question
	Warn     pageframe.Line
	Client   string
	Back     string
	Examples []string
	Names    []group
	Until    string
	Soon     bool
}

type group struct{ Title, Names string }

// Ask writes the question. The page loads itself again two minutes before the
// question ends, to say so, and once more when it has ended.
func (p Pages) Ask(w http.ResponseWriter, q Question) {
	ends := q.Asked.Add(Answerable)
	left := ends.Sub(p.now())
	name := cleanName(q.Client)
	a := ask{Question: q, Client: name, Back: Destination(q.RedirectURI), Until: until(q.Lasts), Soon: left <= warnAt}
	a.Examples, a.Names = examples(q.Reach)
	next := left - warnAt
	switch {
	case a.Soon:
		next = left
		minutes := max(1, int(left.Round(time.Minute)/time.Minute))
		a.Warn = pageframe.Say("This request expires in " + count(minutes, "minute") + ", at " + timewords.Clock(ends, p.Of.Zone) + ". After that, start again in the application.")
	case p.soundsLikeUs(name):
		ours := p.Of.Name()
		advice := " This does not mean that it belongs to " + ours + ". Allow it only if you started this request yourself."
		if web(q.RedirectURI) {
			advice = " This does not mean that it belongs to " + ours + ". Check the return address."
		}
		a.Warn = pageframe.Say(pageframe.Bold("This name contains “"+ours+"”."), advice)
	}
	w.Header().Set("Refresh", strconv.Itoa(int(next/time.Second)+1)+"; url="+q.Post+"?consent_id="+url.QueryEscape(q.ID))
	question.Serve(w, http.StatusOK, p.Of, pageframe.Page{Title: "Allow this application to access your account?", Body: a})
}

// Answered says what the answer did, and goes on to the application by
// itself: back is its registered address with the answer in it.
func (p Pages) Answered(w http.ResponseWriter, allowed bool, back string) {
	where, by := pageframe.Bold(Destination(back)), "You are redirected automatically. If nothing happens, select Continue."
	on := pageframe.Action{Label: "Continue", Href: back, Primary: true}
	switch {
	case web(back):
	case loopback(back):
		where.Text, where.Bold = "the program on this computer", false
	default:
		where.Text, where.Bold = "the app", false
		by += " If your device asks whether to open the app, allow it."
		on.Href, on.App = "", pageframe.AppLink(back)
	}
	c := pageframe.Card{Heading: "Access not allowed", Lines: []pageframe.Line{
		pageframe.Say("The application was not connected. Returning to ", where, "."), pageframe.Say(by),
	}, Actions: []pageframe.Action{on}}
	if allowed {
		c.Heading = "Access allowed"
		c.Lines[0] = pageframe.Say("Returning to ", where, " to complete the connection.")
		c.More = []pageframe.Line{pageframe.Say("To remove a connection, contact an administrator.")}
		if help := p.Of.Brand.Help; help != "" {
			c.More = []pageframe.Line{pageframe.Say("To remove a connection, write to ", pageframe.Bold(help), ".")}
		}
	}
	w.Header().Set("Refresh", strconv.Itoa(onAfter)+"; url="+back)
	pageframe.Show(w, http.StatusOK, p.Of, c)
}

// Over says that a question can no longer be answered.
func (p Pages) Over(w http.ResponseWriter) {
	p.nothing(w, "This request was already answered, has expired or was opened in another browser.", "Go back to the application and start again there.")
}

// NotSignedIn says that the sign-in did not finish.
func (p Pages) NotSignedIn(w http.ResponseWriter) {
	p.nothing(w, "The sign-in was not completed.", "Go back to the application and start again there.")
}

func (p Pages) nothing(w http.ResponseWriter, lines ...string) {
	c := pageframe.Card{Heading: nothing}
	for _, l := range lines {
		c.Lines = append(c.Lines, pageframe.Say(l))
	}
	pageframe.Show(w, http.StatusBadRequest, p.Of, c)
}

// Wrong says that the application asked in a wrong way, with the reason for
// those who make it.
func (p Pages) Wrong(w http.ResponseWriter, reason string) {
	pageframe.Show(w, http.StatusBadRequest, p.Of, pageframe.Card{Heading: nothing, Lines: []pageframe.Line{
		pageframe.Say("The application sent an invalid request."),
		pageframe.Say("Return to the application and start again. If the problem continues, report this error to its developer: ", pageframe.Span{Text: reason, Bold: true, Mono: true}, "."),
	}})
}

// Withdrawn says that an administrator ended the application's access.
func (p Pages) Withdrawn(w http.ResponseWriter) {
	pageframe.Show(w, http.StatusBadRequest, p.Of, pageframe.Card{Heading: "This connection was removed", Lines: []pageframe.Line{
		pageframe.Say("An administrator removed the connection. The application no longer has access."),
		p.Of.HelpLine("if you still need it.", "Contact an administrator if you still need it."),
	}})
}

// Failed says that the platform could not go on, under a number the log has.
func (p Pages) Failed(w http.ResponseWriter, r *http.Request, err error) {
	pageframe.Show(w, http.StatusInternalServerError, p.Of, pageframe.Card{Heading: "Sign-in could not be started", Lines: []pageframe.Line{
		pageframe.Say("Something went wrong on our side. Return to the application and start again."),
		p.Of.FaultLine(refnumber.Fault(r, "connecting an application", err)),
	}})
}

// soundsLikeUs reports a client's name that holds the deployment's.
func (p Pages) soundsLikeUs(name string) bool {
	ours := letters(p.Of.Name())
	return ours != "" && strings.Contains(letters(name), ours)
}

// letters is a name without its case, spaces and signs.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// cleanName is a client's own name on one line, without the characters that
// would turn or hide what stands around it.
func cleanName(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, name)), " ")
	if long := []rune(name); len(long) > nameLimit {
		name = string(long[:nameLimit]) + "…"
	}
	return name
}

// Destination is where an address leads: a site's name, or what kind of
// program.
func Destination(redirectURI string) string {
	switch u, err := url.Parse(redirectURI); {
	case err != nil:
		return redirectURI
	case loopback(redirectURI):
		return "A program on this computer"
	case web(redirectURI):
		return u.Host
	}
	return "An app on this device"
}

func loopback(address string) bool {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func web(address string) bool {
	u, err := url.Parse(address)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && !loopback(address)
}

// examples are the lines of what the application could do, and the names of
// the connections among them.
func examples(r Reach) (lines []string, names []group) {
	for _, g := range []struct {
		what  string
		names []string
	}{{"Read data in ", r.Read}, {"Change data in ", r.Change}} {
		if len(g.names) > 0 {
			title := g.what + count(len(g.names), "connection")
			lines, names = append(lines, title), append(names, group{title, strings.Join(g.names, ", ")})
		}
	}
	if r.Own {
		lines = append(lines, "Read and change your assets, resources and projects")
	}
	if r.Act {
		lines = append(lines, "Start automations and send messages, where you are allowed to")
	}
	return lines, names
}

func until(lasts time.Duration) string {
	lasts = cmp.Or(lasts, 30*day)
	say := count(int(lasts/day), "day")
	if lasts < day {
		say = count(max(1, int(lasts/time.Hour)), "hour")
	}
	return say + " after its last use, or when an administrator removes it."
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + one + "s"
}

// question is the page of Ask. The two answers look the same, so that nobody
// is pushed, and the one that gives nothing away comes first.
var question = pageframe.New(pageframe.CardParts + `{{if .Warn}}<div class="note" role="alert"><div>{{template "say" .Warn}}</div></div>{{end}}
<h1>Allow this application to access your account?</h1>
<p>You are signed in as <b>{{.Person}}</b>. <a href="{{.Other}}">Use another account</a></p>
<dl class="facts">
<div><dt>Application</dt><dd>{{if .Client}}<b>{{.Client}}</b><span class="quiet">The name was provided by the application and has not been verified.</span>{{else}}<b>No name provided</b>{{end}}</dd></div>
<div><dt>Return address</dt><dd><b>{{.Back}}</b><details class="fold"><summary>Full address</summary><span class="mono">{{.RedirectURI}}</span></details></dd></div>
<div><dt>Permissions</dt><dd>{{if .Reach.Empty}}None at the moment, because your account has no access yet. The application will receive any access your account is given later.{{else}}<p>The application can do everything on your behalf that you can do through an assistant.{{if .Examples}} For example:{{end}}</p>{{if .Examples}}<ul class="plain">{{range .Examples}}<li>{{.}}</li>{{end}}</ul>{{end}}{{if .Names}}<details class="fold"><summary>Names of the connections</summary>{{range .Names}}<span><b>{{.Title}}</b><br>{{.Names}}</span>{{end}}</details>{{end}}{{end}}</dd></div>
<div><dt>Access ends</dt><dd>{{.Until}}</dd></div>
</dl>
<p><b>If you did not start this request</b>, select Do not allow.</p>
<form method="post" action="{{.Post}}"><input type="hidden" name="consent_id" value="{{.ID}}"><div class="actions">
<button class="btn" type="submit" name="decision" value="deny">Do not allow</button>
<button class="btn" type="submit" name="decision" value="allow">Allow</button>
</div></form>
{{if not .Soon}}<p class="quiet">This request expires after 10 minutes.</p>{{end}}`)
