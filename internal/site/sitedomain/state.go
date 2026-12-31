// Package sitedomain is what a person is told about a domain and can do with
// it (#3397, #3453): why it does not work yet, the DNS record it needs, moving
// it to another environment, and taking a change back.
package sitedomain

import (
	"cmp"
	"time"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// The states of a domain, the most serious first. A domain has one: the first
// of these that holds.
const (
	StateExpired   = "expired"
	StateRouting   = "routing_failed"
	StatePrivate   = "private_address"
	StateElsewhere = "other_server"
	StateNoRecord  = "no_record"
	StateUnchecked = "not_checked"
	StateNoCert    = "no_certificate"
	StateExpiring  = "expiring"
	StateOK        = "ok"
)

// States are the states in their order.
func States() []string {
	return []string{StateExpired, StateRouting, StatePrivate, StateElsewhere, StateNoRecord, StateUnchecked, StateNoCert, StateExpiring, StateOK}
}

// State is how a domain stands.
type State struct {
	Kind string `json:"kind" enums:"expired,routing_failed,private_address,other_server,no_record,not_checked,no_certificate,expiring,ok"`
	// Works is whether people reach the website at the domain now.
	Works bool `json:"works"`
	// Addresses are what the name resolved to at the last check.
	Addresses []string `json:"addresses"`
	// Detail is what the last check, or the script that connects domains,
	// said, absent when all is well.
	Detail string `json:"detail,omitempty"`
	// CertificateUntil and DaysLeft are of the certificate last read.
	CertificateUntil *time.Time `json:"certificate_until,omitempty"`
	DaysLeft         *int       `json:"days_left,omitempty"`
	CheckedAt        *time.Time `json:"checked_at,omitempty"`
	// CheckAgainAt is when another check may be asked for, absent for now.
	CheckAgainAt *time.Time `json:"check_again_at,omitempty"`
	// WaitingSince is when the script that connects domains first said that
	// this one is not ready yet, absent once it says anything else. Kind is
	// then never ok: no_certificate where nothing else is missing, and
	// routing_failed once it has waited over an hour.
	WaitingSince *time.Time `json:"waiting_since,omitempty"`
}

// Of is how d stands, from the certificate and the routing read with it.
func Of(d *site.Domain, now time.Time) State {
	s := State{Kind: StateUnchecked, Addresses: []string{}}
	if c := d.Certificate; c != nil {
		s.Kind, s.Detail = certState(c)
		s.Addresses, s.CertificateUntil, s.DaysLeft, s.CheckedAt = nonNil(c.Addresses), c.NotAfter, c.DaysLeft, &c.CheckedAt
		if c.RequestedAt != nil && now.Sub(*c.RequestedAt) < site.CertRecheckAfter {
			at := c.RequestedAt.Add(site.CertRecheckAfter)
			s.CheckAgainAt = &at
		}
	}
	if d.Routing != nil && s.Kind != StateExpired {
		s.route(d.Routing)
	}
	s.Works = s.Kind == StateOK || s.Kind == StateExpiring
	return s
}

// OnlyWaits reports whether nothing is missing but the time the script that
// connects domains asked for, so there is nothing for a person to do. It is not
// counted among the domains that need attention until it has waited an hour.
func (s *State) OnlyWaits() bool { return s.WaitingSince != nil && s.Kind == StateNoCert }

// NeedsAttention reports whether the domain is anything but well.
func (s *State) NeedsAttention() bool { return s.Kind != StateOK && !s.OnlyWaits() }

// route is what the script that connects domains says of the domain, which a
// certificate alone does not outweigh: one that waits is not served yet.
func (s *State) route(r *site.Routing) {
	s.WaitingSince = r.PendingSince
	switch {
	case r.Status == statusFailed, r.Overdue:
		s.Kind, s.Detail = StateRouting, r.Message
	case r.PendingSince != nil && (s.Kind == StateOK || s.Kind == StateExpiring):
		s.Kind = StateNoCert
	}
}

// statusFailed is a site.Routing the script could not carry out.
const statusFailed = "failed"

// certState reads a check from the outside in: where the name leads, then what
// certificate is there.
func certState(c *site.Certificate) (kind, detail string) {
	switch {
	case c.State == site.CertExpired:
		return StateExpired, c.LastError
	case c.State == site.CertPrivate:
		return StatePrivate, c.LastError
	case c.State == site.CertExpiring:
		return StateExpiring, ""
	case c.State == site.CertIssued:
		return StateOK, ""
	case len(c.Addresses) == 0:
		return StateNoRecord, c.LastError
	case len(c.Expected) > 0:
		return StateElsewhere, c.LastError
	default:
		return StateNoCert, c.LastError
	}
}

// Worst is the more serious of two states, "" being none.
func Worst(a, b string) string { return cmp.Or(first(a, b), a, b) }

func first(a, b string) string {
	for _, k := range States() {
		if k == a || k == b {
			return k
		}
	}
	return ""
}

func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
