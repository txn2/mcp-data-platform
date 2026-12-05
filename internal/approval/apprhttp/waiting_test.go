package apprhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// filteredStore records the filter a list was asked with.
type filteredStore struct {
	*store
	last approval.Filter
	err  error
}

func (s *filteredStore) List(ctx context.Context, f approval.Filter) ([]approval.Request, error) {
	s.last = f
	if s.err != nil {
		return nil, s.err
	}
	return s.store.List(ctx, f)
}

func waitingRows() map[string]*approval.Request {
	at := time.Date(2026, 12, 5, 7, 0, 0, 0, time.UTC)
	call := func(id, requester string, approvers ...string) *approval.Request {
		return &approval.Request{
			ID: id, SubjectKind: approval.SubjectCall, Purpose: approval.PurposeCallAllowance, RequesterEmail: requester,
			Status: approval.StatusPending, CreatedAt: at,
			CallOperation: "addSubscribers", CallConnection: "billing-api", CallsAsked: 3, Approvers: approvers,
		}
	}
	return map[string]*approval.Request{
		"apr_named": call("apr_named", "jane@example.com", "sam@example.com"),
		"apr_own":   call("apr_own", "sam@example.com", "sam@example.com"),
		"apr_other": call("apr_other", "jane@example.com", "kim@example.com"),
		"apr_form": {
			ID: "apr_form", SubjectKind: "script_version", Purpose: approval.PurposeFormPublic, ScriptName: "intake", Version: 2,
			RequesterEmail: "jane@example.com", Status: approval.StatusPending, CreatedAt: at,
		},
	}
}

func asked(a persona.PortalAccess) *http.Request {
	return httptest.NewRequestWithContext(portalperm.WithAccess(context.Background(), a), http.MethodGet, waiting.Route, http.NoBody)
}

func waitingSourceFor(st *filteredStore, actor *approval.Actor) waiting.Source {
	return WaitingSource(Config{
		Service: &approval.Service{Store: st},
		Actor:   func(*http.Request) *approval.Actor { return actor },
	})
}

func ids(es []waiting.Entry) []string {
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, e.ID)
	}
	return out
}

// TestWaitingSource_IsWhatThePersonMayDecide holds the approval entries
// (#2907): a named approver sees the call requests naming them and not their
// own; an administrator sees every pending request.
func TestWaitingSource_IsWhatThePersonMayDecide(t *testing.T) {
	st := &filteredStore{store: &store{rows: waitingRows()}}
	src := waitingSourceFor(st, &approval.Actor{Email: "sam@example.com", Persona: "finance"})
	assert.Equal(t, waiting.KindApproval, src.Kind())

	off := false
	noAutomations := persona.FullPortalAccess()
	noAutomations.Automations = &off
	got, err := src.Waiting(asked(noAutomations), &access.User{Email: "sam@example.com"})
	require.NoError(t, err)
	require.Equal(t, []string{"apr_named"}, ids(got), "a request naming them, whatever their areas")
	e := got[0]
	assert.Equal(t, "3 addSubscribers call(s) on billing-api, which a policy held", e.Title)
	assert.Equal(t, "jane@example.com", e.AskedBy)
	assert.Equal(t, "/portal/approvals/apr_named", e.Link)
	assert.Nil(t, e.About)
	assert.Equal(t, approval.StatusPending, st.last.Status)
	assert.Equal(t, "sam@example.com", st.last.Approver, "a person's list is held to the requests naming them")

	admin := waitingSourceFor(st, &approval.Actor{Email: "root@example.com", Admin: true})
	got, err = admin.Waiting(asked(persona.FullPortalAccess()), &access.User{Email: "root@example.com"})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"apr_named", "apr_own", "apr_other", "apr_form"}, ids(got))
	for _, e := range got {
		if e.ID == "apr_form" {
			assert.Equal(t, "Version 2 of the form intake for use without signing in", e.Title)
		}
	}
}

// TestWaitingSource_ShowsNothingItsPageWouldNotServe covers an external
// person, refused every approvals route, a caller with no address, no
// actor, and a store that cannot be read.
func TestWaitingSource_ShowsNothingItsPageWouldNotServe(t *testing.T) {
	st := &filteredStore{store: &store{rows: waitingRows()}}
	ext := (&persona.Persona{Name: "client-a", External: true}).PortalPermissions(nil)
	got, err := waitingSourceFor(st, &approval.Actor{Email: "sam@example.com"}).Waiting(asked(ext), &access.User{})
	require.NoError(t, err)
	assert.Empty(t, got)

	for name, actor := range map[string]*approval.Actor{"no actor": nil, "no address": {Persona: "finance"}} {
		got, err := waitingSourceFor(st, actor).Waiting(asked(persona.FullPortalAccess()), &access.User{})
		require.NoError(t, err, name)
		assert.Empty(t, got, name)
	}
	got, err = WaitingSource(Config{}).Waiting(asked(persona.FullPortalAccess()), &access.User{})
	require.NoError(t, err)
	assert.Empty(t, got)

	st.err = errors.New("down")
	_, err = waitingSourceFor(st, &approval.Actor{Email: "sam@example.com"}).Waiting(asked(persona.FullPortalAccess()), &access.User{})
	require.Error(t, err)
}

func TestSentence(t *testing.T) {
	assert.Equal(t, "", sentence(""))
	assert.Equal(t, "Énorme", sentence("énorme"))
}
