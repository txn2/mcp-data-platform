package connprobe

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/connstate"
)

// GET is one probing GET an HTTP-based connection kind sent and the status it
// was answered with (#2368).
type GET struct {
	// Prefix opens the detail: what the credential exchange reported, or "".
	Prefix string
	// Base is the connection's base URL and Path what was asked for under it.
	Base, Path string
	// Declared is whether Path is an operation the connection's catalog
	// declares, which makes it a route the credential is meant to reach.
	Declared bool
	// SignedIn is whether a sign-in returned a session before the GET was
	// sent, which proves the credential on its own.
	SignedIn bool
	// Status is the upstream's answer.
	Status int
	// Said is the upstream's own words for a refusal, and Cause the setting
	// they say is wrong, for a kind of upstream whose words are read (#3754).
	Said, Cause string
	// Unchecked is whether the upstream may answer Path without looking at the
	// credential, so an answer proves the route alone.
	Unchecked bool
}

// Refused reports whether the answer refused the credential.
func (g GET) Refused() bool {
	return g.Cause != "" || g.Status == http.StatusUnauthorized || g.Status == http.StatusForbidden && g.Declared
}

// JudgeGET reads a probing GET's status. A 401, and a 403 on a declared
// operation, is the upstream rejecting the credential. A 403 on a route the
// catalog does not declare says only that the credential cannot reach it: a
// key scoped to a few operations is refused at the base while working where it
// is meant to. Any other answer proves the route and the credential.
func JudgeGET(g GET) Result {
	detail := g.Prefix
	if g.SignedIn {
		detail += "the sign-in returned a session, so the credential works; "
	}
	detail += fmt.Sprintf("%s answered GET %s with HTTP %d", g.Base, g.Path, g.Status)
	var said error
	if g.Said != "" {
		said = errors.New(g.Said)
	}
	switch {
	case g.Cause != "":
		return Failure(detail+": "+g.Cause, said)
	case g.Refused():
		subject, where := "this connection's credential", "rather than the route"
		if g.SignedIn {
			subject = "the session the sign-in returned"
		}
		if g.Declared {
			where = "on an operation its catalog declares"
		}
		return Failure(fmt.Sprintf("%s, which is the upstream rejecting %s %s", detail, subject, where), said)
	case g.Unchecked && !g.Declared:
		return Success(detail + "; not every service looks at the credential there, so set probe_path to a path that only reads, and this test proves the credential too")
	case g.Status == http.StatusForbidden:
		return Success(detail + ": the credential cannot reach " + g.Path +
			", which the connection's catalog does not declare, so the upstream answered and the credential was not refused on a route it is meant to reach")
	case g.Declared:
		return Success(detail + "; the operation is one the connection's catalog declares, so the answer proves the route and the credential")
	}
	return Success(detail + "; the status is the upstream's own answer at its base, and any answer proves the route and the credential")
}

// RecordGET records the connection state a probing GET's answer says (#2443),
// for a probe whose own request was kept out of the call path's recording
// (outbound.WithoutConnectionState). Nothing is recorded for an answer that
// says nothing about the credential.
func RecordGET(kind, connection string, g GET) {
	state := stateOfGET(g.Status, g.Declared)
	if g.Cause != "" {
		state = connstate.AuthFailed
	}
	connstate.ObserveStatus(kind, connection, state, g.Status)
}

// RecordRefused records a connection whose upstream refused the credential in
// an answer whose status alone does not say so.
func RecordRefused(kind, connection string, status int) {
	connstate.ObserveStatus(kind, connection, connstate.AuthFailed, status)
}

// Unreached records a probe that reached no upstream.
func Unreached(kind, connection string, err error) {
	connstate.ObserveHTTP(kind, connection, 0, err)
}

// stateOfGET is the connection state a probing GET's answer records. A declared
// route is one the credential is meant to reach, so a 401 or 403 there is a
// refused credential and any other answer the upstream's, as a call's would
// be. The base is not: a 401 there is still a refused credential, and a
// gateway error an upstream that could not answer, but a 403 says only that
// the credential cannot reach "/", and a 200 may come from a root that needs
// no credential at all, so neither says anything and nothing is recorded.
func stateOfGET(status int, declared bool) string {
	switch {
	case status == http.StatusUnauthorized, status == http.StatusProxyAuthRequired:
		return connstate.AuthFailed
	case declared && status == http.StatusForbidden:
		return connstate.AuthFailed
	case declared:
		return connstate.FromHTTP(status, nil)
	case connstate.FromHTTP(status, nil) == connstate.Unreachable:
		return connstate.Unreachable
	}
	return ""
}
