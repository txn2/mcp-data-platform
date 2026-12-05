package notification

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"slices"
	"strings"
)

// Routing is who one of the platform's alerts is sent to (#2909): people by
// address, each member of a persona as resolved when the alert is sent, and
// notification channels. A person, or a persona's member, gets an Inbox row
// and email by their preference for the alert's category; a channel gets a
// post.
type Routing struct {
	People   []string `json:"people"`
	Personas []string `json:"personas"`
	Channels []string `json:"channels"`
}

// Bounds on one alert's routing.
const (
	// MaxRoutingPeople bounds the addresses one alert names: the largest
	// list an alert took before #2909, General feedback's.
	MaxRoutingPeople = 50
	// MaxRoutingPersonas bounds the personas one alert names.
	MaxRoutingPersonas = 20
	// MaxRoutingChannels bounds the channels one alert names.
	MaxRoutingChannels = 10
)

// RoutingInput is the write shape of a routing (#2909): a list left out
// keeps the stored one and an empty list clears it, so a client that sends
// only channels does not clear the people.
type RoutingInput struct {
	People   *[]string `json:"people,omitempty"`
	Personas *[]string `json:"personas,omitempty"`
	Channels *[]string `json:"channels,omitempty"`
}

// Apply returns stored with in's lists written over it, normalized, or the
// first reason one is invalid: more names than an alert takes, or a person
// that is not an email address. Blank entries are dropped. Whether each persona and channel exists is
// for the caller, which holds them. A nil input keeps stored.
func (in *RoutingInput) Apply(stored Routing) (Routing, error) {
	out := stored.Normalized()
	if in == nil {
		return out, nil
	}
	if in.People != nil {
		if err := checkPeople(*in.People); err != nil {
			return out, err
		}
		out.People = *in.People
	}
	if in.Personas != nil {
		out.Personas = *in.Personas
	}
	if in.Channels != nil {
		out.Channels = *in.Channels
	}
	out = out.Normalized()
	switch {
	case len(out.People) > MaxRoutingPeople:
		return out, fmt.Errorf("an alert names at most %d people, not %d", MaxRoutingPeople, len(out.People))
	case len(out.Personas) > MaxRoutingPersonas:
		return out, fmt.Errorf("an alert names at most %d personas, not %d", MaxRoutingPersonas, len(out.Personas))
	case len(out.Channels) > MaxRoutingChannels:
		return out, fmt.Errorf("an alert names at most %d channels, not %d", MaxRoutingChannels, len(out.Channels))
	}
	return out, nil
}

// checkPeople refuses the first entry that is not an email address. A blank
// entry, a form's empty last line, is left for Normalized to drop.
func checkPeople(people []string) error {
	for _, raw := range people {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if _, err := mail.ParseAddress(strings.TrimSpace(raw)); err != nil {
			return fmt.Errorf("the person %q is not an email address", raw)
		}
	}
	return nil
}

// Normalized drops blanks and repeats, puts addresses in their compared
// form, and never leaves a list nil, so a stored routing is the one the
// sender reads and reads back as [] rather than null.
func (r Routing) Normalized() Routing {
	people := make([]string, 0, len(r.People))
	for _, p := range r.People {
		if a := NormalizeAddress(p); a != "" && !slices.Contains(people, a) {
			people = append(people, a)
		}
	}
	return Routing{People: people, Personas: trimmedSet(r.Personas), Channels: trimmedSet(r.Channels)}
}

// MarshalJSON writes a list left nil as [], so a stored or served routing
// never reads null.
func (r Routing) MarshalJSON() ([]byte, error) {
	type plain Routing
	for _, l := range []*[]string{&r.People, &r.Personas, &r.Channels} {
		if *l == nil {
			*l = []string{}
		}
	}
	return json.Marshal(plain(r)) //nolint:wrapcheck // three string lists cannot fail to encode
}

// Empty reports a routing that names no one.
func (r Routing) Empty() bool {
	return len(r.People)+len(r.Personas)+len(r.Channels) == 0
}

// trimmedSet trims each name and drops blanks and repeats, keeping order.
func trimmedSet(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}
