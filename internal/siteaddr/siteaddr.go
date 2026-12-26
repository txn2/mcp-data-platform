// Package siteaddr compares where addresses lead: whether a secret that was
// given for one may be sent to another (#3470). There is one rule for the save
// of a connection, for a stored sign-in, for a mailbox and for a redirect.
package siteaddr

import (
	"net"
	"net/url"
	"strings"

	"golang.org/x/net/idna"
)

// Host is a host as it is dialed: a name with other letters than ASCII in its
// xn-- form, lower case, without the dot that may end it. Two hosts are the
// same when these are: letters that only look alike, or that Unicode folds
// into one another, are other hosts.
func Host(host string) string {
	host = strings.TrimSpace(host)
	if !ascii(host) {
		if dialed, err := idna.Lookup.ToASCII(host); err == nil {
			host = dialed
		}
	}
	return strings.TrimSuffix(lower(host), ".")
}

func ascii(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r > '\x7f' }) < 0
}

// lower is s with its ASCII letters in lower case, and no other one changed.
func lower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// Site is where an address leads: its scheme, its host as Host gives it and
// its port, written out.
type Site struct{ Scheme, Host, Port string }

// Of is where u leads.
func Of(u *url.URL) Site {
	out := Site{Scheme: lower(u.Scheme), Host: Host(u.Hostname()), Port: u.Port()}
	if out.Port == "" {
		out.Port = map[string]string{"https": "443", "http": "80"}[out.Scheme]
	}
	return out
}

// String is the site as an address.
func (s Site) String() string { return s.Scheme + "://" + net.JoinHostPort(s.Host, s.Port) }

// Covers reports whether what was given for s may be sent to to: the same
// site, or https in place of http at the same host, with the port kept or each
// on its usual one.
func (s Site) Covers(to Site) bool {
	return to == s || (s.Scheme == "http" && to.Scheme == "https" && to.Host == s.Host &&
		(to.Port == s.Port || (to.Port == "443" && s.Port == "80")))
}
