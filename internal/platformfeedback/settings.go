// Package platformfeedback is what agents report the platform could not do
// for them (#2820), delivered to whoever runs the platform.
//
// The audit records that a call failed, not what the agent wanted. An agent
// knows at the moment it is blocked what it needed, and that knowledge was
// lost with the session; the only record of intent in three production
// deployments was a handful of tool-finding queries. A post here keeps it:
// what the agent was trying to do, what blocked it, the tool, a suggestion,
// and the calls involved by reference.
//
// Every text field passes the content secret check (internal/secretscan)
// before anything is written, posts are bounded per session and per persona,
// a repeat of an open post is counted on it, and nothing is sent until an
// administrator turns the feature on and names the channels.
package platformfeedback

import (
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// SectionName is the platform_settings section the settings are kept in.
const SectionName = "platform_feedback"

// Defaults for the limits.
const (
	DefaultSessionLimit      = 5
	DefaultPersonaDailyLimit = 50
	maxSessionLimit          = 100
	maxPersonaDailyLimit     = 10000
)

// Settings is how platform feedback is configured in Admin > Settings.
type Settings struct {
	// Enabled lets agents post. Off by default.
	Enabled bool `json:"enabled"`
	// Recipients is who a new post is sent to (#2909): people, each member
	// of a persona when it is sent, and notification channels. The settings
	// are written whole, so a list left out is empty.
	Recipients notification.Routing `json:"recipients"`
	// Personas may post; empty is every persona except service accounts.
	Personas []string `json:"personas"`
	// SessionLimit is the most posts one session may make.
	SessionLimit int `json:"session_limit"`
	// PersonaDailyLimit is the most posts one persona may make in a day.
	PersonaDailyLimit int `json:"persona_daily_limit"`
}

// DefaultSettings is what applies until an administrator saves the section.
func DefaultSettings() Settings { return Settings{}.withDefaults() }

// withDefaults fills unset limits and empty lists.
func (s Settings) withDefaults() Settings {
	if s.SessionLimit <= 0 {
		s.SessionLimit = DefaultSessionLimit
	}
	if s.PersonaDailyLimit <= 0 {
		s.PersonaDailyLimit = DefaultPersonaDailyLimit
	}
	s.Recipients = s.Recipients.Normalized()
	if s.Personas == nil {
		s.Personas = []string{}
	}
	return s
}

// validate refuses settings a save may not store.
func (s Settings) validate(knownPersona func(string) bool, channels func([]string) error) error {
	if s.SessionLimit < 0 || s.SessionLimit > maxSessionLimit {
		return &InvalidError{Msg: fmt.Sprintf("session_limit: between 1 and %d", maxSessionLimit)}
	}
	if s.PersonaDailyLimit < 0 || s.PersonaDailyLimit > maxPersonaDailyLimit {
		return &InvalidError{Msg: fmt.Sprintf("persona_daily_limit: between 1 and %d", maxPersonaDailyLimit)}
	}
	if err := allKnown(s.Personas, knownPersona, "personas: no persona %q"); err != nil {
		return err
	}
	r := s.Recipients
	if _, err := (&notification.RoutingInput{People: &r.People, Personas: &r.Personas, Channels: &r.Channels}).Apply(notification.Routing{}); err != nil {
		return &InvalidError{Msg: "recipients: " + err.Error()}
	}
	if err := allKnown(r.Personas, knownPersona, "The persona %s was deleted, so nobody is told through it. Take it out and save again."); err != nil {
		return err
	}
	err := channels(r.Channels)
	if refused, ok := errors.AsType[*notifyalert.RefusedError](err); ok {
		return &InvalidError{Msg: refused.Msg}
	}
	return err
}

// allKnown refuses the first name known does not know; a nil known checks
// nothing.
func allKnown(names []string, known func(string) bool, refusal string) error {
	if known == nil {
		return nil
	}
	for _, n := range names {
		if !known(n) {
			return &InvalidError{Msg: fmt.Sprintf(refusal, n)}
		}
	}
	return nil
}

// InvalidError is a settings save refused for what it holds.
type InvalidError struct{ Msg string }

func (e *InvalidError) Error() string { return e.Msg }

// Codes a post is refused with.
const (
	CodeOff     = "platform_feedback_off"
	CodePersona = "platform_feedback_persona"
	CodeLimit   = "platform_feedback_limit"
	CodeSecret  = "platform_feedback_secret"
	CodeInvalid = "platform_feedback_invalid"
	// CodeShipped refuses a repeat of a post already shipped, naming the
	// release (#2885).
	CodeShipped = "platform_feedback_shipped"
	// CodeDeclined refuses a repeat of a post already declined, naming the
	// reason (#2885).
	CodeDeclined = "platform_feedback_declined"
)

// RefusedError is a post refused, with the code a caller branches on. Its
// message never repeats a field's content.
type RefusedError struct {
	Code string
	Msg  string
}

func (e *RefusedError) Error() string { return e.Msg }

func refused(code, format string, args ...any) *RefusedError {
	return &RefusedError{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// Field limits.
const (
	maxTryingTo   = 500
	maxBlockedBy  = 2000
	maxTool       = 100
	maxSuggestion = 2000
	maxCalls      = 20
	maxCallBytes  = 100
	callPrefix    = refscheme.Call
)

// The post's field names, as a refusal, the secret check and a channel's data
// name them.
const (
	fieldTryingTo   = "trying_to"
	fieldBlockedBy  = "blocked_by"
	fieldTool       = "tool"
	fieldSuggestion = "suggestion"
	fieldCalls      = "calls"
)

// Post is one report as an agent writes it: a block (what it was trying to
// do and what stopped it) or, since #2885, an improvement (what was slow or
// awkward, the change that would remove it, and what that would buy).
type Post struct {
	// Kind is KindBlocked (the default) or KindImprovement.
	Kind       string   `json:"kind,omitempty"`
	TryingTo   string   `json:"trying_to"`
	BlockedBy  string   `json:"blocked_by"`
	Tool       string   `json:"tool,omitempty"`
	Suggestion string   `json:"suggestion,omitempty"`
	Calls      []string `json:"calls,omitempty"`
	Improvement
}

// normalized trims every field.
func (p Post) normalized() Post {
	p.Kind = strings.ToLower(strings.TrimSpace(p.Kind))
	if p.Kind == "" {
		p.Kind = KindBlocked
	}
	p.TryingTo, p.BlockedBy = strings.TrimSpace(p.TryingTo), strings.TrimSpace(p.BlockedBy)
	p.Tool, p.Suggestion = strings.TrimSpace(p.Tool), strings.TrimSpace(p.Suggestion)
	p.Improvement = p.Improvement.normalized()
	calls := make([]string, 0, len(p.Calls))
	for _, c := range p.Calls {
		if c = strings.TrimSpace(c); c != "" {
			calls = append(calls, c)
		}
	}
	p.Calls = calls
	return p
}

// check refuses a post whose fields are missing, too long, or name calls by
// anything but their reference.
func (p Post) check() error {
	if err := p.checkKind(); err != nil {
		return err
	}
	for _, f := range []struct {
		name  string
		value string
		max   int
	}{
		{fieldTryingTo, p.TryingTo, maxTryingTo},
		{fieldBlockedBy, p.BlockedBy, maxBlockedBy},
		{fieldTool, p.Tool, maxTool},
		{fieldSuggestion, p.Suggestion, maxSuggestion},
		{fieldObserved, p.Observed, maxObserved},
		{fieldProposal, p.Proposal, maxProposal},
		{fieldBenefit, p.Benefit, maxBenefit},
	} {
		if len(f.value) > f.max {
			return refused(CodeInvalid, "%s: at most %d bytes", f.name, f.max)
		}
	}
	if len(p.Calls) > maxCalls {
		return refused(CodeInvalid, "calls: at most %d references", maxCalls)
	}
	for _, c := range p.Calls {
		if !strings.HasPrefix(c, callPrefix) || len(c) > maxCallBytes || strings.ContainsAny(c, " \n\t") {
			return refused(CodeInvalid, "calls: each is a call reference (%s<id>), never data a tool returned", callPrefix)
		}
	}
	return nil
}

// text is the post's words, for duplicate folding: a block's what and why,
// an improvement's observation and proposal.
func (p Post) text() string {
	if p.Kind == KindImprovement {
		return strings.Join([]string{p.Observed, p.Proposal, p.Tool}, "\n")
	}
	return strings.Join([]string{p.TryingTo, p.BlockedBy, p.Tool}, "\n")
}
