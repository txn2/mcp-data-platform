package connhealth

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/authevents"
)

// How a connection's sign-in stands.
const (
	// SignInOK is a sign-in that works, as far as the platform knows.
	SignInOK = "ok"
	// SignInNever is a connection nobody has signed in to yet.
	SignInNever = "never"
	// SignInEnded is a sign-in the service refused to renew, or whose time is
	// over. Somebody has to sign in again.
	SignInEnded = "ended"
	// SignInNotRenewed is a sign-in whose last renewal failed for a reason that
	// may pass. The platform tries again by itself.
	SignInNotRenewed = "not_renewed"
	// SignInUnknown is a sign-in whose state could not be read.
	SignInUnknown = "unknown"
)

const (
	// EndsSoon is how long before a sign-in ends people are told of it, or a
	// quarter of its whole time when that is less.
	EndsSoon      = 7 * 24 * time.Hour
	endsSoonShare = 4
	// settledAfter is how long an end the service gave must have stood. Some
	// services move it with every renewal, and such a sign-in does not end.
	settledAfter = 24 * time.Hour
)

// SignIn is the sign-in of a connection a person signs in to.
type SignIn struct {
	State string `json:"state" enums:"ok,never,ended,not_renewed,unknown"`
	// Reason is the service's own word for a refusal, such as invalid_grant,
	// or no_refresh_token, refresh_expired or max_lifetime.
	Reason string `json:"reason,omitempty" example:"invalid_grant"`
	// Service is the address of the sign-in service.
	Service string     `json:"service,omitempty" example:"login.example.com"`
	By      string     `json:"by,omitempty" example:"dana@example.com"`
	At      *time.Time `json:"at,omitempty"`
	// ChangedAt is when the state began: the refusal, or the last renewal.
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	// RenewedAt is when the sign-in was last renewed.
	RenewedAt *time.Time `json:"renewed_at,omitempty"`
	// EndsAt is when somebody has to sign in again, absent when the service
	// does not say and no longest time is set.
	EndsAt *time.Time `json:"ends_at,omitempty"`
	// EndsSoon is true in the last seven days before EndsAt, or the last
	// quarter of a sign-in shorter than four weeks. An end that moves with
	// every renewal is never soon.
	EndsSoon bool `json:"ends_soon,omitempty"`
	// Renews is false when the sign-in cannot be renewed: it ends with EndsAt.
	Renews bool `json:"renews"`
}

// SignsIn is a connection a person signs in to, and the longest time an
// administrator gave its sign-in, zero for none.
type SignsIn struct {
	ID
	Longest time.Duration
}

// signInsSQL reads for each connection its token row, without the tokens, and
// the newest event that says how the sign-in stands.
const signInsSQL = `SELECT c.kind, c.name, t.connection_kind IS NOT NULL,
		COALESCE(t.access_token, '') <> '', COALESCE(t.refresh_token, '') <> '',
		COALESCE(t.authenticated_by, ''), t.authenticated_at, t.updated_at, t.expires_at, t.refresh_expires_at,
		COALESCE(e.event_type, ''), e.occurred_at, COALESCE(e.idp_host, ''),
		COALESCE(NULLIF(e.detail->>'idp_error_code', ''), NULLIF(e.detail->>'reason', ''), e.detail->>'error_class', ''),
		st.sign_in_ends_since
	FROM unnest($1::text[], $2::text[]) AS c(kind, name)
	LEFT JOIN connection_oauth_tokens t ON t.connection_kind = c.kind AND t.connection_name = c.name
	LEFT JOIN connection_states st ON st.kind = c.kind AND st.name = c.name AND st.sign_in_ends = t.refresh_expires_at
	LEFT JOIN LATERAL (
		SELECT event_type, occurred_at, idp_host, detail FROM connection_auth_events
		WHERE connection_kind = c.kind AND connection_name = c.name AND event_type <> ALL($3::text[])
		ORDER BY occurred_at DESC LIMIT 1) e ON TRUE`

// SignIns is how the sign-in of each connection stands. It reads no token.
func (s Store) SignIns(ctx context.Context, conns []SignsIn, now time.Time) (map[ID]SignIn, error) {
	out := make(map[ID]SignIn, len(conns))
	if len(conns) == 0 || s.DB == nil {
		return out, nil
	}
	kinds, names, longest := make([]string, 0, len(conns)), make([]string, 0, len(conns)), map[ID]time.Duration{}
	for _, c := range conns {
		kinds, names = append(kinds, c.Kind), append(names, c.Name)
		longest[c.ID] = c.Longest
	}
	rows, err := s.DB.QueryContext(ctx, signInsSQL, pq.Array(kinds), pq.Array(names),
		pq.Array([]string{string(authevents.TypeConnectStarted), string(authevents.TypeClientRegistered)}))
	if err != nil {
		return nil, fmt.Errorf("reading the sign-ins of connections: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id ID
		var f signInRow
		if err := rows.Scan(&id.Kind, &id.Name, &f.held, &f.access, &f.refresh, &f.by, &f.at, &f.renewed, &f.expires, &f.ends,
			&f.event, &f.eventAt, &f.host, &f.reason, &f.stands); err != nil {
			return nil, fmt.Errorf("reading the sign-ins of connections: %w", err)
		}
		out[id] = f.signIn(longest[id], now)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the sign-ins of connections: %w", err)
	}
	return out, nil
}

// Why a sign-in ended, where the service gave no word of its own.
const (
	reasonRefreshExpired = "refresh_expired"
	reasonNoRefreshToken = "no_refresh_token"
)

// signInRow is what the database holds of one sign-in.
type signInRow struct {
	held, access, refresh      bool
	by, event, host, reason    string
	at, renewed, expires, ends sql.NullTime
	eventAt                    sql.NullTime
	// stands is since when the service's end has been the same.
	stands sql.NullTime
}

func (f signInRow) signIn(longest time.Duration, now time.Time) SignIn {
	s := SignIn{State: SignInOK, Service: f.host, By: f.by, At: ptr(f.at), RenewedAt: ptr(f.renewed), ChangedAt: ptr(f.renewed), Renews: f.refresh}
	if !f.held || (!f.access && !f.refresh) {
		return f.without(s)
	}
	end, reason := f.end(longest)
	s.EndsAt = end
	switch {
	case s.EndsAt != nil && !now.Before(*s.EndsAt):
		s.State, s.Reason, s.ChangedAt = SignInEnded, reason, s.EndsAt
	case f.event == string(authevents.TypeRefreshFailedTransient) || f.event == string(authevents.TypeRefreshRotationPersistenceFailed):
		s.State, s.Reason, s.ChangedAt = SignInNotRenewed, f.reason, ptr(f.eventAt)
	}
	s.EndsSoon = s.State != SignInEnded && f.soon(s.EndsAt, reason, now)
	return s
}

// soon reports whether people should be told that the sign-in ends.
func (f signInRow) soon(end *time.Time, reason string, now time.Time) bool {
	if end == nil {
		return false
	}
	if f.refresh && reason == reasonRefreshExpired && (!f.stands.Valid || now.Sub(f.stands.Time) < settledAfter) {
		return false
	}
	before := EndsSoon
	if f.at.Valid {
		before = min(before, end.Sub(f.at.Time)/endsSoonShare)
	}
	return end.Sub(now) <= before
}

// without is the state of a connection that holds no token: it ended, or there
// never was one.
func (f signInRow) without(s SignIn) SignIn {
	s.State, s.ChangedAt = SignInNever, nil
	switch authevents.Type(f.event) {
	case authevents.TypeTokenDeletedRevoked, authevents.TypeRefreshFailedRevoked:
		s.State, s.Reason, s.ChangedAt = SignInEnded, f.reason, ptr(f.eventAt)
	case authevents.TypeRefreshSkippedExpired:
		s.State, s.Reason, s.ChangedAt = SignInEnded, reasonRefreshExpired, ptr(f.eventAt)
	case authevents.TypeRefreshSkippedNoToken:
		s.State, s.Reason, s.ChangedAt = SignInEnded, reasonNoRefreshToken, ptr(f.eventAt)
	}
	return s
}

// end is when somebody has to sign in again, and why: the service's own limit,
// the longest time an administrator set, or the end of a token that cannot be
// renewed.
func (f signInRow) end(longest time.Duration) (end *time.Time, reason string) {
	end, reason = ptr(f.ends), reasonRefreshExpired
	if !f.refresh {
		end, reason = ptr(f.expires), reasonNoRefreshToken
	}
	if longest > 0 && f.at.Valid {
		if last := f.at.Time.Add(longest); end == nil || last.Before(*end) {
			end, reason = &last, "max_lifetime"
		}
	}
	return end, reason
}

func ptr(t sql.NullTime) *time.Time {
	if !t.Valid || t.Time.IsZero() {
		return nil
	}
	return &t.Time
}
