// Package whtry checks a request pasted as an example against the settings of a
// webhook source, before they are saved (#3491): whether the source would
// accept it, which events it would make, and, when its signature does not fit
// the settings, the settings it does fit. Nothing is stored, sent or counted.
package whtry

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/webhook/whauth"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsetup"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// What a try found.
const (
	StateAccepted = "accepted"
	StateRefused  = "refused"
	// StateNoSecret is an example whose sender cannot be checked, because
	// there is no secret to check it with.
	StateNoSecret = "no_secret"
	// StateSetup is a sender's check of the address, which is answered and
	// makes no event.
	StateSetup = "setup_check"
)

// maxEvents is how many of the example's events are shown.
const maxEvents = 20

const lineBreak = "\n"

// Result is what became of the example.
type Result struct {
	State string `json:"state" enums:"accepted,refused,no_secret,setup_check" example:"accepted"`
	// Reason is why it was refused.
	Reason string `json:"reason,omitempty" example:"the signature does not match"`
	// Fits are the settings the example's signature fits, when it does not
	// fit the ones that were tried.
	Fits *Fit `json:"fits,omitempty"`
	// Events are the events it makes, at most 20, and Total how many in all.
	// They are what the sender wrote: text to show, never to run or to open.
	Events []Event `json:"events"`
	Total  int     `json:"total" example:"1"`
	// EventsError is why no events could be made of its body.
	EventsError string `json:"events_error,omitempty"`
	// AgeChecked is always false: an example is older than a real request is
	// allowed to be, so its age is left out.
	AgeChecked bool `json:"age_checked"`
}

// Event is one event the example makes.
type Event struct {
	ID      string          `json:"event_id" example:"evt_1"`
	Type    string          `json:"event_type" example:"order.created"`
	Key     string          `json:"key" example:"A-1001"`
	Payload json.RawMessage `json:"payload" swaggertype:"object"`
}

// Example is a pasted request taken apart.
type Example struct {
	Header http.Header
	// Token is the last part of a path /hooks/{name}/{token}, and Query what
	// follows a question mark.
	Token string
	Query url.Values
	Body  []byte
}

// Read takes a pasted request apart: an optional first line with the method
// and the path, headers, an empty line, and the body. A text that begins with
// the body alone is all body.
func Read(text string) Example {
	ex := Example{Header: http.Header{}}
	text = strings.TrimLeft(strings.ReplaceAll(text, "\r\n", lineBreak), lineBreak)
	head, body, split := strings.Cut(text, "\n\n")
	lines := strings.Split(head, lineBreak)
	if ex.path(lines[0]) {
		lines = lines[1:]
	}
	header := http.Header{}
	for _, line := range lines {
		name, value, ok := strings.Cut(line, ":")
		if !ok || !headerName(name) {
			// The first part is no list of headers, so all of it is the body.
			return Example{Header: http.Header{}, Query: ex.Query, Token: ex.Token, Body: []byte(text)}
		}
		header.Add(name, strings.TrimSpace(value))
	}
	ex.Header = header
	if split {
		ex.Body = []byte(body)
	}
	return ex
}

// path reads a request line, "POST /hooks/name/token HTTP/1.1".
func (ex *Example) path(line string) bool {
	parts := strings.Fields(line)
	if len(parts) < 2 || parts[0] != http.MethodPost {
		return false
	}
	u, err := url.Parse(parts[1])
	if err != nil {
		return false
	}
	ex.Query = u.Query()
	if _, rest, ok := strings.Cut(u.Path, "/hooks/"); ok {
		_, ex.Token, _ = strings.Cut(rest, "/")
	}
	return true
}

func headerName(s string) bool {
	for _, r := range s {
		if !inHeaderName(r) {
			return false
		}
	}
	return s != ""
}

func inHeaderName(r rune) bool {
	return r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// Request checks ex against src at now, which has the defaults of its preset.
// An error is settings that cannot be read at all, in words for the person who
// wrote them.
func Request(src whsource.Source, ex Example, now time.Time) (Result, error) {
	src = src.WithDefaults()
	src.Auth.ToleranceSeconds = math.MaxInt32 // the example's age is not checked
	verifier, err := whauth.Compile(src)
	if err != nil {
		return Result{}, whsource.Refusal("%s", err.Error())
	}
	paths, err := whevent.ParsePaths(src.Config)
	if err != nil {
		return Result{}, whsource.Refusal("%s", err.Error())
	}
	out := Result{State: StateRefused, Events: []Event{}}
	if int64(len(ex.Body)) > src.Config.MaxBodyBytes {
		out.Reason = "the body is larger than max_body_bytes"
		return out, nil
	}
	if _, ok := whsetup.FromQuery(src, ex.Query); ok {
		out.State = StateSetup
		return out, nil
	}
	if _, ok := whsetup.BeforeVerification(src, ex.Body); ok {
		out.State = StateSetup
		return out, nil
	}
	out.signed(src, verifier, &ex, now)
	if _, ok := whsetup.AfterVerification(src, ex.Body); ok && out.State == StateAccepted {
		out.State = StateSetup
		return out, nil
	}
	paths.Redact = func(doc any) { verifier.Redact(doc, now) }
	out.make(ex, paths, now)
	return out, nil
}

// signed checks where the example came from. A pasted body often gained or lost
// its last line break, so both are tried, and the one that fits is kept.
func (out *Result) signed(src whsource.Source, v *whauth.Verifier, ex *Example, now time.Time) {
	if src.Auth.Secret == "" {
		out.State = StateNoSecret
		return
	}
	var first error
	for _, body := range bodies(ex.Body) {
		err := v.Verify(whauth.Request{Header: ex.Header, PathToken: ex.Token, Body: body}, now)
		if err == nil || errors.Is(err, whauth.ErrExpiredToken) {
			out.State, ex.Body = StateAccepted, body
			return
		}
		if first == nil {
			first = err
		}
	}
	out.Reason = first.Error()
	if src.Auth.Mode == whsource.AuthHMAC {
		out.Fits = find(src, *ex, now)
	}
}

func bodies(body []byte) [][]byte {
	bare := bytes.TrimRight(body, lineBreak)
	return [][]byte{body, bare, append(bytes.Clone(bare), '\n')}
}

// make lists the example's events.
func (out *Result) make(ex Example, paths whevent.Paths, now time.Time) {
	if len(bytes.TrimSpace(ex.Body)) == 0 {
		out.refuse("the example has no body")
		return
	}
	doc, err := whevent.JSONBody(ex.Header.Get("Content-Type"), ex.Body)
	if err != nil {
		out.refuse(err.Error())
		return
	}
	events, err := whevent.Build(doc, paths, now, "")
	if err != nil {
		out.refuse(err.Error())
		return
	}
	out.Total = len(events)
	for _, e := range events[:min(len(events), maxEvents)] {
		out.Events = append(out.Events, Event{ID: e.EventID, Type: e.EventType, Key: e.Key, Payload: json.RawMessage(e.Payload)})
	}
}

// refuse says why the body makes no events, which also refuses a request whose
// sender was right.
func (out *Result) refuse(why string) {
	out.EventsError = why
	if out.State == StateAccepted {
		out.State, out.Reason = StateRefused, why
	}
}
