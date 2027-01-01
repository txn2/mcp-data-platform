package epcmd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eppreview"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// approvals is an Approvals with one approved version per script.
type approvals struct {
	approved map[string]int
	looked   error
	recorded []int
	err      error
}

func (a *approvals) Approved(_ context.Context, scriptID, _ string) int { return a.approved[scriptID] }

func (a *approvals) Looked(context.Context, *script.Script, int) error { return a.looked }

func (a *approvals) RecordSelfApproval(ctx context.Context, actor approval.Actor, sc *script.Script, version int) error {
	if ctx.Err() != nil {
		return fmt.Errorf("the call ended: %w", ctx.Err())
	}
	if a.err != nil {
		return a.err
	}
	if !actor.Admin {
		return approval.ErrNotAllowed
	}
	a.recorded = append(a.recorded, version)
	a.approved[sc.ID] = version
	return nil
}

// owned is the contact form, owned by jane.
func owned() *script.Script {
	c := *contact
	c.OwnerEmail, c.Version = "jane@example.com", 2
	return &c
}

func janeReq(in Input) Request {
	return Request{Input: in, Script: owned(), Actor: "jane@example.com"}
}

// TestOwnerPublishesAnInternalForm is #2494's fourth requirement: the owner
// of a form binds, enables and disables it authenticated with no
// administrator; another person's script, and an endpoint that is not a
// form, are refused naming why.
func TestOwnerPublishesAnInternalForm(t *testing.T) {
	s := newStore()
	h := handler(s)
	h.Approvals = &approvals{approved: map[string]int{}}
	ctx := context.Background()

	out, err := h.Set(ctx, janeReq(Input{Endpoint: "contact", AuthMode: epbinding.AuthAuthenticated, Callers: []string{"*"}, Methods: []string{"GET", "POST"}}))
	require.NoError(t, err)
	assert.Equal(t, "https://data.example.com/endpoints/contact", out["url"])
	b := s.only(t, "s9")
	_, err = h.Enable(ctx, janeReq(Input{}), &b, false)
	require.NoError(t, err)
	assert.False(t, s.byID[b.ID].Enabled)
	_, err = h.Enable(ctx, janeReq(Input{}), &b, true)
	require.NoError(t, err)
	assert.True(t, s.byID[b.ID].Enabled)

	other := janeReq(Input{Endpoint: "x", AuthMode: epbinding.AuthAuthenticated})
	other.Actor = "bob@example.com"
	_, err = h.Set(ctx, other)
	require.ErrorIs(t, err, epbinding.ErrNotAllowed)
	assert.Contains(t, err.Error(), "the script contact is not yours")
	require.ErrorIs(t, h.Delete(ctx, other, &b), epbinding.ErrNotAllowed)

	notForm := janeReq(Input{Endpoint: "x", AuthMode: epbinding.AuthAuthenticated})
	notForm.Script = &script.Script{ID: "s1", Name: "lookup", OwnerEmail: "jane@example.com", Source: lookup.Source}
	_, err = h.Set(ctx, notForm)
	require.ErrorIs(t, err, epbinding.ErrNotAllowed)
	assert.Contains(t, err.Error(), "an administrator binds an endpoint that is not a form")

	none := janeReq(Input{})
	none.Script = nil
	_, err = h.Set(ctx, none)
	require.ErrorIs(t, err, epbinding.ErrNotAllowed)

	require.NoError(t, h.Delete(ctx, janeReq(Input{}), &b), "the owner deletes their own form's handler")
	assert.Empty(t, s.byID)
}

// TestAnOwnerBindsForSignedInPeopleInTheFirstEnvironment is #3753: while only
// the first environment of their application runs the script, its owner binds,
// changes, turns off and deletes an endpoint of it for signed-in people, and no
// other. Every refusal changes nothing.
func TestAnOwnerBindsForSignedInPeopleInTheFirstEnvironment(t *testing.T) {
	ctx := context.Background()
	s := newStore()
	h := handler(s)
	refusal := ""
	h.MayBind = func(_ context.Context, actor string, run bool, scriptID string) (string, error) {
		assert.Equal(t, []any{"jane@example.com", "s1"}, []any{actor, scriptID})
		if run {
			return "an automation never releases", nil
		}
		return refusal, nil
	}
	mine := &script.Script{ID: "s1", Name: "lookup", OwnerEmail: "jane@example.com", Source: lookup.Source}
	req := func(in Input) Request { return Request{Input: in, Script: mine, Actor: "jane@example.com"} }

	for mode, check := range map[string]string{epbinding.AuthPublic: "", epbinding.AuthBotCheck: "main", epbinding.AuthApplication: ""} {
		_, err := h.Set(ctx, req(Input{Endpoint: "orders", AuthMode: mode, BotCheck: check}))
		require.ErrorIs(t, err, epbinding.ErrNotAllowed, mode)
		assert.Contains(t, err.Error(), "people who are not signed in to this platform")
	}
	assert.Empty(t, s.byID, "nothing is bound")

	_, err := h.Set(ctx, req(Input{Endpoint: "orders", AuthMode: epbinding.AuthAuthenticated, Methods: []string{"GET"}}))
	require.NoError(t, err)
	b := s.only(t, "s1")
	_, err = h.Set(ctx, req(Input{Endpoint: "orders", AuthMode: epbinding.AuthPublic}))
	require.ErrorIs(t, err, epbinding.ErrNotAllowed, "opening the one they bound")
	assert.Equal(t, epbinding.AuthAuthenticated, s.byID[b.ID].AuthMode)
	_, err = h.Enable(ctx, req(Input{}), &b, false)
	require.NoError(t, err)
	assert.False(t, s.byID[b.ID].Enabled)

	run := req(Input{Endpoint: "orders", AuthMode: epbinding.AuthAuthenticated})
	run.Run = true
	_, err = h.Set(ctx, run)
	require.ErrorIs(t, err, epbinding.ErrNotAllowed)
	assert.Contains(t, err.Error(), "An automation never releases")

	open := b
	open.AuthMode = epbinding.AuthPublic
	s.byID[b.ID] = open
	for name, act := range map[string]func() error{
		"closing an administrator's": func() error {
			_, err := h.Set(ctx, req(Input{Endpoint: "orders", AuthMode: epbinding.AuthAuthenticated}))
			return err
		},
		"turning it on": func() error { _, err := h.Enable(ctx, req(Input{}), &open, true); return err },
		"deleting it":   func() error { return h.Delete(ctx, req(Input{}), &open) },
	} {
		require.ErrorIs(t, act(), epbinding.ErrNotAllowed, name)
		assert.Equal(t, open, s.byID[b.ID], name)
	}

	s.byID[b.ID] = b
	refusal = "release 5 in prod holds it"
	require.ErrorIs(t, h.Delete(ctx, req(Input{}), &b), epbinding.ErrNotAllowed)
	_, err = h.Set(ctx, req(Input{Endpoint: "orders-2", AuthMode: epbinding.AuthAuthenticated}))
	require.ErrorIs(t, err, epbinding.ErrNotAllowed)
	assert.Contains(t, err.Error(), "an administrator binds an endpoint that is not a form")
	assert.Contains(t, err.Error(), "Release 5 in prod holds it")
	assert.Len(t, s.byID, 1)

	refusal = ""
	require.NoError(t, h.Delete(ctx, req(Input{}), &b))
	assert.Empty(t, s.byID)

	h.MayBind = func(context.Context, string, bool, string) (string, error) { return "", errors.New("down") }
	_, err = h.Set(ctx, req(Input{Endpoint: "orders", AuthMode: epbinding.AuthAuthenticated}))
	require.Error(t, err)
	require.NotErrorIs(t, err, epbinding.ErrNotAllowed, "a store that is down is no refusal")
}

// TestPublicNeedsAnApprovedVersion is #2494's fifth requirement: the owner
// is refused public and bot_check until a version is approved, naming the
// request to file; once one is, they switch it whenever they choose. An
// administrator's binding approves the version it names, self-approved.
func TestPublicNeedsAnApprovedVersion(t *testing.T) {
	s := newStore()
	h := handler(s)
	a := &approvals{approved: map[string]int{}}
	h.Approvals = a
	ctx := context.Background()

	for _, in := range []Input{
		{Endpoint: "contact", AuthMode: epbinding.AuthPublic, Methods: []string{"GET", "POST"}},
		{Endpoint: "contact", AuthMode: epbinding.AuthBotCheck, BotCheck: "default", Methods: []string{"GET", "POST"}},
	} {
		mode := in.AuthMode
		_, err := h.Set(ctx, janeReq(in))
		require.ErrorIs(t, err, epbinding.ErrNotAllowed, mode)
		assert.Contains(t, err.Error(), "manage_approval action=submit script=s9 version=2", mode)
		assert.Contains(t, err.Error(), "Request public access", mode)
	}
	assert.Empty(t, s.byID)

	a.approved["s9"] = 2
	_, err := h.Set(ctx, janeReq(Input{Endpoint: "contact", AuthMode: epbinding.AuthPublic, Methods: []string{"GET", "POST"}}))
	require.NoError(t, err, "an approved version lets the owner go public")

	// An administrator binding a form with no approved version approves the
	// version it serves.
	s2 := newStore()
	h2 := handler(s2)
	a2 := &approvals{approved: map[string]int{}}
	h2.Approvals = a2
	req := setReq(Input{Endpoint: "contact", AuthMode: epbinding.AuthPublic, Methods: []string{"GET", "POST"}})
	req.Script = owned()
	_, err = h2.Set(ctx, req)
	require.ErrorContains(t, err, "version 2 is the one it would serve", "an administrator names the version they read (#3584)")
	require.NotErrorIs(t, err, ErrStore)
	assert.Empty(t, s2.byID)
	assert.Empty(t, a2.recorded)
	left := req
	left.Unapproved = true
	out, err := h2.Set(ctx, left)
	require.NoError(t, err)
	assert.Empty(t, a2.recorded, "an import opens it and approves nothing")
	assert.NotContains(t, out, "approved_version")
	left.Admin, left.Actor = false, "jane@example.com"
	_, err = h2.Set(ctx, left)
	require.ErrorIs(t, err, epbinding.ErrNotAllowed, "which an owner cannot do")
	req.Version = 2
	out, err = h2.Set(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, []int{2}, a2.recorded)
	assert.Equal(t, 2, out["approved_version"])
	assert.Contains(t, out["message"], "Version 2 is now approved for callers with no session.")
	out, err = h2.Set(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, []int{2}, a2.recorded, "an approved version is not approved again")

	assert.NotContains(t, out, "approved_version", "nothing was approved, so nothing says so")

	a2.approved = map[string]int{}
	a2.err = errors.New("down")
	_, err = h2.Set(ctx, req)
	require.ErrorIs(t, err, ErrStore)
	req.Version = 0

	// No queue: an administrator binds as before, the owner cannot go public.
	h3 := handler(newStore())
	_, err = h3.Set(ctx, req)
	require.NoError(t, err)
	_, err = h3.Set(ctx, janeReq(Input{Endpoint: "contact", AuthMode: epbinding.AuthPublic}))
	require.ErrorIs(t, err, epbinding.ErrNotAllowed)
}

// An administrator who opens a form names the version they read: that one is
// approved, a newer one refuses the whole set, and a set that fails for another
// reason approves nothing.
func TestOpeningAFormApprovesTheVersionNamed(t *testing.T) {
	ctx := context.Background()
	open := func(version int) Request {
		req := setReq(Input{Endpoint: "contact", AuthMode: epbinding.AuthPublic, Methods: []string{"GET", "POST"}})
		req.Script, req.Version = owned(), version
		return req
	}
	s := newStore()
	h := handler(s)
	a := &approvals{approved: map[string]int{}, looked: &basedon.NewerError{Of: "contact", Asked: 1, Current: 2}}
	h.Approvals = a
	_, err := h.Set(ctx, open(1))
	newer, ok := errors.AsType[*basedon.NewerError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, 2, newer.Current)
	assert.Empty(t, s.byID, "the form is not open")
	assert.Empty(t, a.recorded)

	a.approved["s9"] = 1
	out, err := h.Set(ctx, open(2))
	require.NoError(t, err)
	assert.Equal(t, 2, out["approved_version"], "also when an older one is approved")
	out, err = h.Set(ctx, open(2))
	require.NoError(t, err)
	assert.NotContains(t, out, "approved_version", "it was approved before")
	assert.Equal(t, []int{2}, a.recorded)

	released := open(3)
	released.Script.Version, released.Script.ReleasedVersion = 4, 3
	_, err = h.Set(ctx, released)
	require.NoError(t, err, "the version that the application's release holds is the one that runs")
	assert.Equal(t, []int{2, 3}, a.recorded)

	a.approved, a.recorded = map[string]int{}, nil
	s.setErr = errors.New("down")
	_, err = h.Set(ctx, open(2))
	require.Error(t, err)
	assert.Empty(t, a.recorded, "what was not saved approves nothing")
}

func TestOwnerEnablingAPublicFormNeedsAnApprovedVersion(t *testing.T) {
	s := newStore()
	b := epbinding.Binding{ID: "ep_9", ScriptID: "s9", Name: "contact", AuthMode: epbinding.AuthPublic, Methods: []string{"GET"}}
	s.byID[b.ID] = b
	h := handler(s)
	a := &approvals{approved: map[string]int{}}
	h.Approvals = a
	ctx := context.Background()
	_, err := h.Enable(ctx, janeReq(Input{}), &b, true)
	require.ErrorIs(t, err, epbinding.ErrNotAllowed)
	assert.False(t, s.byID[b.ID].Enabled)

	_, err = h.Enable(ctx, janeReq(Input{}), &b, false)
	require.NoError(t, err, "turning a public form off needs no approval")

	a.approved["s9"] = 2
	_, err = h.Enable(ctx, janeReq(Input{}), &b, true)
	require.NoError(t, err, "an approved version lets the owner turn it on")
	assert.True(t, s.byID[b.ID].Enabled)
}

// TestFormPreviewCommand is manage_script form_preview: the link the agent
// hands back, for the caller, of a saved version or the unsaved source.
func TestFormPreviewCommand(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	h := handler(newStore())
	ctx := context.Background()
	req := janeReq(Input{PreviewVersion: 1})
	req.Opener = eppreview.Opener{UserID: "u-jane", Roles: []string{"analyst"}}

	_, err = h.Preview(ctx, req)
	require.ErrorContains(t, err, "cannot preview a form")

	h.Previews = &eppreview.Previews{Store: eppreview.NewStore(db), Versions: versionsOf{1: contact.Source}, BaseURL: "https://data.example.com"}
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM form_previews")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta("INSERT INTO form_previews")).
		WithArgs(sqlmock.AnyArg(), "s9", 1, "", "jane@example.com", "u-jane", []byte(`["analyst"]`), "", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(time.Now()))
	out, err := h.Preview(ctx, req)
	require.NoError(t, err)
	assert.Contains(t, out["preview_url"], "https://data.example.com/forms/_preview/fp")
	assert.Contains(t, out["message"], "version 1 of contact's form")

	req.Source, req.Input.PreviewVersion = contact.Source, 0
	mock.ExpectExec("DELETE").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("INSERT").WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(time.Now()))
	out, err = h.Preview(ctx, req)
	require.NoError(t, err)
	assert.Contains(t, out["message"], "the unsaved source")

	req.Source, req.Input.PreviewVersion = "", 1
	mock.ExpectExec("DELETE").WillReturnError(sql.ErrConnDone)
	_, err = h.Preview(ctx, req)
	require.Error(t, err)
	none := req
	none.Script = nil
	_, err = h.Preview(ctx, none)
	require.ErrorContains(t, err, "names the script")
	require.NoError(t, mock.ExpectationsWereMet())
}

type versionsOf map[int]string

func (v versionsOf) GetVersion(_ context.Context, _ string, n int) (*script.Version, error) {
	src, ok := v[n]
	if !ok {
		return nil, errors.New("no such version")
	}
	return &script.Version{Version: n, Source: src}, nil
}

// TestOpeningAFormApprovesTheVersionServed (#3584): the release of an
// application can be behind the newest version. The one it serves is approved
// when an administrator names it, also after a newer one was; and the refusal of
// a call that names none says that one.
func TestOpeningAFormApprovesTheVersionServed(t *testing.T) {
	ctx := context.Background()
	sc := *contact
	sc.Version = 5
	a := &approvals{approved: map[string]int{}}
	h := handler(newStore())
	h.Approvals = a
	open := func(version int) (map[string]any, error) {
		return h.Set(ctx, Request{
			Script: &sc, Admin: true, Actor: "admin@example.com", Version: version, Serves: 3,
			Input: Input{Endpoint: "contact", AuthMode: epbinding.AuthPublic},
		})
	}
	_, err := open(0)
	require.ErrorContains(t, err, "version 3 is the one it would serve")
	newer := &basedon.NewerError{Of: "contact", Current: 5}
	a.looked = newer
	_, err = open(4)
	require.ErrorIs(t, err, newer, "neither the one served nor the latest")
	assert.Empty(t, a.recorded)
	_, err = open(3)
	require.NoError(t, err, "the one served is not the latest, and is what they read")
	a.looked = nil
	_, err = open(5)
	require.NoError(t, err)
	_, err = open(3)
	require.NoError(t, err)
	assert.Equal(t, []int{3, 5, 3}, a.recorded)
}
