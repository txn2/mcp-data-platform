package connoauthapi

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/connsignin"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/pkg/authevents"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/pkcestore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// outcome is how a sign-in at another service ended (#3478).
type outcome string

const (
	signedIn        outcome = "worked"
	refusedThere    outcome = "refused"       // canceled, or not allowed, at the service
	serviceError    outcome = "service_error" // the service answered with another error
	otherIssuer     outcome = "other_service" // the answer names another service
	tooSlow         outcome = "too_late"
	notOpen         outcome = "not_open" // finished already, or never started
	clientRefused   outcome = "client_refused"
	noAnswer        outcome = "no_answer"
	notStored       outcome = "not_stored"
	incomplete      outcome = "incomplete"
	settingsChanged outcome = "settings_changed"
	connectionGone  outcome = "connection_gone"
	notSetUp        outcome = "not_set_up"
)

// maxSaid bounds the text of the other service on the page.
const maxSaid = 2000

// maxErrorCode is the longest text that is taken for an error code.
const maxErrorCode = 64

// result is one end of a sign-in, for the page and the connection's history.
type result struct {
	outcome outcome
	started connsignin.Started
	state   string
	// said is the other service's own text, untrusted.
	said string
	// tokens is what a sign-in that worked gave.
	tokens *connoauth.ExchangeResult
}

// errSettingsChanged and errNotStored tell two ends of an exchange apart.
var (
	errSettingsChanged = errors.New("the connection was changed since this sign-in started")
	errNotStored       = errors.New("the sign-in could not be stored")
)

// outcomeOf reads how an exchange failed.
func outcomeOf(err error) (end outcome, said string) {
	refused, answered := errors.AsType[*connoauth.RefusedError](err)
	switch {
	case answered && refused.Client():
		return clientRefused, refused.Said
	case answered:
		return serviceError, refused.Said
	case errors.Is(err, connoauth.ErrServiceUnreachable):
		return noAnswer, ""
	case errors.Is(err, platform.ErrConnectionNotFound):
		return connectionGone, ""
	case errors.Is(err, errSettingsChanged):
		return settingsChanged, ""
	case errors.Is(err, errNotStored):
		return notStored, ""
	}
	return serviceError, ""
}

// startedOf is what a pending sign-in tells of itself, for a platform that
// kept no record of it.
func startedOf(p *pkcestore.State) connsignin.Started {
	return connsignin.Started{Kind: p.Kind, Name: p.Connection, By: p.StartedBy, ReturnURL: p.ReturnURL, At: p.CreatedAt}
}

// record is the sign-in as it was kept when it started, with what p knows
// where it was not.
func (h *handler) record(ctx context.Context, state string, p *pkcestore.State) connsignin.Started {
	if kept, err := h.cfg.SignIns.Find(ctx, state); err == nil {
		return kept
	}
	return startedOf(p)
}

// unknown is the end of an answer whose sign-in is not open: late when it was
// started and never finished, else finished or made up. The connection is
// named only to someone who brings the sign-in's own code.
func (h *handler) unknown(ctx context.Context, state string) result {
	kept, err := h.cfg.SignIns.Find(ctx, state)
	if err != nil || kept.Outcome != "" || time.Since(kept.At) < pkcestore.TTL {
		return result{outcome: notOpen}
	}
	return result{outcome: tooSlow, started: kept, state: state}
}

// finish keeps how a sign-in ended and answers the browser that came back.
func (h *handler) finish(w http.ResponseWriter, r *http.Request, res result) {
	ctx := r.Context()
	if res.state != "" {
		if err := h.cfg.SignIns.End(ctx, res.state, string(res.outcome)); err != nil {
			slog.WarnContext(ctx, "oauth-callback: how the sign-in ended was not kept", logKeyError, logsan.SanitizeForLog(err.Error()))
		}
	}
	if res.outcome != signedIn && res.started.Name != "" && res.outcome != connectionGone {
		h.cfg.AuthEvents.ConnectFailed(ctx, res.started.Kind, res.started.Name, res.started.By, res.started.Service,
			res.outcome == refusedThere, authevents.ConnectFailedDetail{Reason: string(res.outcome), IDPErrorCode: errorCode(res.said)})
	}
	if res.outcome == signedIn && !res.started.OwnWindow {
		// #nosec G710 -- safeReturnURL constrains the address to a path of this origin
		http.Redirect(w, r, withMark(safeReturnURL(res.started.ReturnURL)), http.StatusFound) // nosemgrep: go.lang.security.injection.open-redirect.open-redirect
		return
	}
	status := http.StatusBadRequest
	if res.outcome == signedIn {
		status = http.StatusOK
	}
	site := pageframe.Deployment{}
	if h.cfg.Outside != nil {
		site = h.cfg.Outside()
	}
	pageframe.Show(w, status, site, res.card(site.Zone))
}

// markSignedIn is on the address a good sign-in goes back to, so the page says
// that it worked.
const markSignedIn = "signed_in"

func withMark(path string) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	q := u.Query()
	q.Set(markSignedIn, "1")
	u.RawQuery = q.Encode()
	return u.String()
}

// errorCode is the RFC 6749 error code at the start of what a service said,
// "" where it does not start with one.
func errorCode(said string) string {
	code, _, _ := strings.Cut(said, ":")
	if len(code) > maxErrorCode || strings.ContainsFunc(code, func(r rune) bool { return (r < 'a' || r > 'z') && r != '_' }) {
		return ""
	}
	return code
}

// clip is the other service's text without control characters, at most maxSaid
// characters.
func clip(said string) string {
	said = strings.Map(func(r rune) rune {
		if r < ' ' || r == utf8.RuneError || r == 0x7f {
			return ' '
		}
		return r
	}, strings.TrimSpace(said))
	if runes := []rune(said); len(runes) > maxSaid {
		return string(runes[:maxSaid]) + "…"
	}
	return said
}

const connectionsPath = "/portal/admin/connections"

// pagePath is the connection's page in the portal.
func pagePath(s connsignin.Started, query string) string {
	path := connectionsPath + "/" + url.PathEscape(s.Kind) + "/" + url.PathEscape(s.Name)
	if query != "" {
		path += "?" + query
	}
	return path
}

// step is a way on from the page.
type step int

const (
	again step = iota
	openSettings
	openConnection
	openList
)

func (res result) action(s step, primary bool) pageframe.Action {
	switch s {
	case again:
		return pageframe.Action{Label: "Try again", Primary: primary, Href: pagePath(res.started, url.Values{"sign_in_again": {res.state}}.Encode())}
	case openSettings:
		return pageframe.Action{Label: "Open the settings", Primary: primary, Href: pagePath(res.started, "tab=settings")}
	case openConnection:
		return pageframe.Action{Label: "Open the connection", Primary: primary, Href: pagePath(res.started, "")}
	}
	return pageframe.Action{Label: "Open Connections", Primary: primary, Href: connectionsPath}
}

// asItWas closes each page of a sign-in that did not work.
const asItWas = "Nothing was changed. If the connection was signed in before, that sign-in is as it was."

// words are what the page of an outcome says, and what it offers.
type words struct {
	heading string
	steps   []step
	lines   []pageframe.Line
}

// wordsOf are the words of a sign-in to name at service that did not work.
func (res result) wordsOf(name, service pageframe.Span) words {
	say := pageframe.Say
	known := map[outcome]words{
		refusedThere: {"The sign-in was not finished", []step{again, openConnection}, []pageframe.Line{
			say(service, " says that it was refused. This also happens when someone presses Cancel there."),
			say("Try again and agree to what is asked. If your account there does not have the rights, use another one. " + asItWas),
		}},
		otherIssuer: {"The answer came from another service", []step{again, openSettings}, []pageframe.Line{
			say(name, " signs in at ", service, ", but the answer names another service. So the portal did not accept it, and nothing was stored."),
			say("Try again. If it happens again, check the sign-in address in the settings."),
		}},
		tooSlow: {"It took too long", []step{again, openConnection}, []pageframe.Line{say("The sign-in for ", name, " has to be finished within 10 minutes. After that the portal does not accept it."), say(asItWas)}},
		clientRefused: {"The service does not accept the portal", []step{openSettings, again}, []pageframe.Line{
			say("You signed in, but then ", service, " refused the client ID or the client secret of ", name, "."),
			say("Compare both with what is registered there. " + asItWas),
		}},
		noAnswer: {"The service does not answer the portal", []step{again, openSettings}, []pageframe.Line{
			say("You signed in, but then the portal could not reach ", service, " to finish it."),
			say("Try again in a few minutes. If it stays like this, check the token address in the settings. " + asItWas),
		}},
		notStored: {"The sign-in could not be stored", []step{again, openConnection}, []pageframe.Line{
			say("You signed in at ", service, ", but the portal could not store it. This is a problem here, not there."),
			say("Try again in a few minutes. " + asItWas),
		}},
		incomplete: {"The answer was not complete", []step{again, openConnection}, []pageframe.Line{say("You came back from ", service, ", but its answer had neither a sign-in nor a reason."), say(asItWas)}},
		settingsChanged: {"The settings were changed in the meantime", []step{again, openSettings}, []pageframe.Line{
			say(name, " does not sign in the way it did when you started. Nothing was stored."),
			say("Look at the settings, then sign in again."),
		}},
		connectionGone: {"The connection does not exist any more", []step{openList}, []pageframe.Line{say("Someone deleted ", name, " while you were signing in. Nothing was stored.")}},
		notSetUp:       {"The portal cannot sign in to other services", []step{openList}, []pageframe.Line{say("It was not set up for this. The people who run it have to change that, you did nothing wrong.")}},
		serviceError: {"The sign-in failed", []step{openSettings, again}, []pageframe.Line{
			say(service, " answered with an error. The reason is often in the settings of ", name,
				": the client ID, the rights that are asked for, or the address to come back to, which has to be registered there."),
			say(asItWas),
		}},
	}
	if w, ok := known[res.outcome]; ok {
		return w
	}
	return words{"This sign-in is not open any more", []step{openList}, []pageframe.Line{
		say("It was already finished, or it was started too long ago. That happens when someone goes back in the browser or loads the page again."),
		say("The list of connections shows which ones are signed in."),
	}}
}

// card is the page. zone is where its times are read.
func (res result) card(zone *time.Location) pageframe.Card {
	if res.outcome == signedIn {
		return res.good(zone)
	}
	w := res.wordsOf(pageframe.Bold(res.started.Name), pageframe.Bold(cmp.Or(res.started.Service, "the service")))
	c := pageframe.Card{Heading: w.heading, Lines: w.lines}
	for i, s := range w.steps {
		if s == again && res.state == "" {
			continue
		}
		c.Actions = append(c.Actions, res.action(s, i == 0))
	}
	if said := clip(res.said); said != "" {
		c.CodeLead, c.Code = "What the service said:", said
	}
	if res.started.OwnWindow {
		c.More = []pageframe.Line{pageframe.Say("You can also close this window. The page where you started is still open.")}
	}
	return c
}

// good is the page of a sign-in that worked in a window of its own.
func (res result) good(zone *time.Location) pageframe.Card {
	facts := []pageframe.Fact{{Name: "Connection", Value: res.started.Name}, {Name: "Service", Value: res.started.Service}}
	if res.started.By != "" {
		facts = append(facts, pageframe.Fact{Name: "Signed in by", Value: res.started.By})
	}
	c := pageframe.Card{
		Heading: "You are signed in",
		Lines: []pageframe.Line{pageframe.Say("The connection ", pageframe.Bold(res.started.Name),
			" can be used now. You can close this window: the page where you started shows it in a few seconds.")},
		Actions: []pageframe.Action{res.action(openConnection, true)},
		More: []pageframe.Line{pageframe.Say("The portal can now do there what the account that you used may do. " +
			"The service does not tell the portal which account that was.")},
	}
	if t := res.tokens; t != nil {
		switch {
		case t.RefreshToken == "" && !t.ExpiresAt.IsZero():
			facts = append(facts, pageframe.Fact{Name: "Ends", Value: timewords.Stamp(t.ExpiresAt, zone), Note: "The service does not let the portal renew it. After that someone has to sign in again."})
		case !t.RefreshExpiresAt.IsZero():
			facts = append(facts, pageframe.Fact{Name: "Ends", Value: timewords.Stamp(t.RefreshExpiresAt, zone), Note: "Then someone has to sign in again."})
		}
	}
	c.Facts = facts
	return c
}
