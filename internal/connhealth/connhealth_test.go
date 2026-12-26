package connhealth

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/connprobe"
	"github.com/txn2/mcp-data-platform/internal/connstate"
)

func TestEveryProblemIsSaidTheWorstFirst(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	ended := ago(time.Hour)
	for name, tc := range map[string]struct {
		facts  Facts
		want   []string
		reason string
	}{
		"answered an hour ago": {
			facts: Facts{Record: Record{State: connstate.Healthy, FoundAt: ago(time.Hour), AnsweredAt: ago(time.Hour)}},
			want:  []string{StateWorks},
		},
		"answered two days ago": {
			facts: Facts{Record: Record{State: connstate.Healthy, FoundAt: ago(48 * time.Hour), AnsweredAt: ago(48 * time.Hour)}},
			want:  []string{StateUnknown},
		},
		"nothing known": {want: []string{StateUnknown}},
		"its settings were saved since it failed": {
			facts: Facts{Record: Record{State: connstate.Unreachable, FoundAt: ago(time.Hour)}, SavedAt: ago(time.Minute)},
			want:  []string{StateUnknown},
		},
		"a test says why in its own words": {
			facts: Facts{Record: Record{
				State: connstate.Unreachable, Reason: connstate.ReasonNetworkError, FoundAt: ended,
				Test: &Test{At: ended, Error: "no such host"},
			}},
			want: []string{StateDown}, reason: "no such host",
		},
		"a call after the test failed otherwise": {
			facts: Facts{Record: Record{
				State: connstate.AuthFailed, Reason: "http_401", FoundAt: ago(time.Minute),
				Test: &Test{At: ended, Error: "no such host"},
			}},
			want: []string{StateRefused}, reason: "http_401",
		},
		"everything at once": {
			facts: Facts{
				WaitingFor: []string{"key"}, Record: Record{State: connstate.AuthFailed, FoundAt: ended},
				SignIn: &SignIn{State: SignInEnded, Reason: "invalid_grant", ChangedAt: &ended}, NoSchema: true, NoDescription: true,
			},
			want: []string{StateWaiting, StateRefused, StateSignIn, StateNoSchema, StateNoDescription},
		},
		"a database that answers and is in trouble": {
			facts: Facts{
				Record:   Record{State: connstate.Healthy, FoundAt: ended, AnsweredAt: ended},
				Database: &Database{Status: "critical", CheckedAt: ended},
			},
			want: []string{StateTrouble}, reason: "critical",
		},
		"a healthy database": {
			facts: Facts{
				Record:   Record{State: connstate.Healthy, FoundAt: ended, AnsweredAt: ended},
				Database: &Database{Status: "healthy", CheckedAt: ended},
			},
			want: []string{StateWorks},
		},
		"nobody signed in": {facts: Facts{SignIn: &SignIn{State: SignInNever}}, want: []string{StateSignIn}, reason: SignInNever},
	} {
		t.Run(name, func(t *testing.T) {
			got := Judge(tc.facts, now)
			states := make([]string, len(got))
			for i, p := range got {
				states[i] = p.State
			}
			if !slices.Equal(states, tc.want) || (tc.reason != "" && got[0].Reason != tc.reason) {
				t.Fatalf("got %+v, want %v %q", got, tc.want, tc.reason)
			}
		})
	}
	if NeedsAttention(StateNoDescription) || NeedsAttention(StateUnknown) || !NeedsAttention(StateNoSchema) {
		t.Fatal("an API without a description and a connection nobody used need nobody")
	}
}

func TestHowASignInStands(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) sql.NullTime { return sql.NullTime{Time: now.Add(d), Valid: true} }
	day := 24 * time.Hour
	held := signInRow{held: true, access: true, refresh: true, by: "dana@example.com", at: at(-10 * day), renewed: at(-time.Hour), expires: at(time.Hour)}
	with := func(change func(*signInRow)) signInRow { r := held; change(&r); return r }
	for name, tc := range map[string]struct {
		row     signInRow
		longest time.Duration
		state   string
		reason  string
		soon    bool
	}{
		"never":              {row: signInRow{}, state: SignInNever},
		"renews without end": {row: held, state: SignInOK},
		"ends in three days": {row: with(func(r *signInRow) { r.ends, r.stands = at(3*day), at(-2*day) }), state: SignInOK, soon: true},
		"its end moves":      {row: with(func(r *signInRow) { r.ends, r.stands = at(3*day), at(-time.Hour) }), state: SignInOK},
		"a short sign-in":    {row: with(func(r *signInRow) { r.ends, r.stands, r.at = at(3*day), at(-day), at(-day) }), state: SignInOK},
		"the service's end":  {row: with(func(r *signInRow) { r.ends = at(-day) }), state: SignInEnded, reason: "refresh_expired"},
		"its longest time":   {row: held, longest: 9 * day, state: SignInEnded, reason: "max_lifetime"},
		"cannot be renewed":  {row: with(func(r *signInRow) { r.refresh = false }), state: SignInOK, soon: true},
		"a renewal that failed": {
			row: with(func(r *signInRow) {
				r.event, r.reason, r.eventAt = "refresh_failed_transient", "temporarily_unavailable", at(-time.Minute)
			}),
			state: SignInNotRenewed, reason: "temporarily_unavailable",
		},
		"refused by the service": {
			row: signInRow{event: "token_deleted_revoked", reason: "invalid_grant", eventAt: at(-time.Hour)}, state: SignInEnded, reason: "invalid_grant",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := tc.row.signIn(tc.longest, now)
			if got.State != tc.state || got.Reason != tc.reason || got.EndsSoon != tc.soon {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

type probe func() connprobe.Result

func (p probe) ProbeConnection(context.Context, string) connprobe.Result { return p() }

func TestARefusedKeyIsNotNoAnswer(t *testing.T) {
	id := ID{"api", "maps-" + t.Name()}
	connstate.Observe(id.Kind, id.Name, connstate.AuthFailed)
	time.Sleep(time.Millisecond)
	gone := Testing(context.Background(), probe(func() connprobe.Result { return connprobe.Failure("", errors.New("no such host")) }), id, "dana@example.com")
	if gone.OK || gone.Refused {
		t.Fatalf("an earlier refusal is not this test's: %+v", gone)
	}
	refused := Testing(context.Background(), probe(func() connprobe.Result {
		connstate.Observe(id.Kind, id.Name, connstate.AuthFailed)
		return connprobe.Failure("401", nil)
	}), id, "dana@example.com")
	if !refused.Refused || refused.By != "dana@example.com" {
		t.Fatalf("got %+v", refused)
	}
}
