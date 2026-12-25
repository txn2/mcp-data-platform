package siteundo

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// world is the shop, and the steps its changes left.
type world struct {
	*sitetest.World
	undo  *Service
	steps []undo.Step
}

// teams shares the shop with projects as the store holds it.
type teams struct{ *sitetest.Store }

func (s *teams) Grant(_ context.Context, _ sitesvc.Actor, _ string, r siteteam.GrantRequest) (*siteteam.Grant, error) {
	s.TeamList = append(s.TeamList, teamgrant.Grant{ProjectID: r.Project, Level: r.Level, Environments: r.Environments})
	return &siteteam.Grant{}, nil
}

func (s *teams) Revoke(context.Context, sitesvc.Actor, string, string) error {
	s.TeamList = nil
	return nil
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{World: sitetest.New()}
	w.undo = &Service{Ops: w.Ops, Store: w.Store, Teams: &teams{w.Store}, Keep: func(_ context.Context, s undo.Step) (*undo.Ticket, error) {
		w.steps = append(w.steps, s)
		return &undo.Ticket{ID: "t"}, nil
	}}
	return w
}

// everything is a change about all of the shop.
var everything = Touched{
	About:    []string{Description, Owner},
	Releases: []string{"dev"}, Environments: []string{"dev", "stage", "prod"}, Personas: []string{"supplier"},
	People: []string{sitetest.Joe.Email, sitetest.Vi.Email}, Teams: []string{"prj_a", "prj_b"}, Folders: []string{"/photos/"},
}

// step makes a change and is what was kept of it, nil for nothing.
func (w *world) step(t *testing.T, by sitesvc.Actor, change func()) json.RawMessage {
	t.Helper()
	w.steps = nil
	before := w.undo.Read(t.Context(), sitetest.ShopID)
	change()
	if w.undo.Changed(t.Context(), by, sitetest.ShopID, before, everything) == nil {
		return nil
	}
	raw, err := json.Marshal(w.steps[0].Before)
	require.NoError(t, err)
	return raw
}

func (w *world) back(t *testing.T, by sitesvc.Actor, step json.RawMessage) error {
	t.Helper()
	require.NotNil(t, step, "no way back was kept")
	return w.undo.Restore(t.Context(), by, sitetest.ShopID, step)
}

func TestChanged_AStatusComesBackUnlessChangedSince(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	set := func(c siteenv.StatusChange) {
		_, err := w.Ops.SetStatus(ctx, sitetest.Jane, sitetest.Shop, site.EnvProd, c)
		require.NoError(t, err)
	}
	first := w.step(t, sitetest.Jane, func() { set(siteenv.StatusChange{Status: site.StatusOffline, Message: "Back soon."}) })
	second := w.step(t, sitetest.Jane, func() { set(siteenv.StatusChange{Status: site.StatusOffline, Message: "Later."}) })
	assert.ErrorIs(t, w.back(t, sitetest.Jane, first), undo.ErrChanged)
	require.NoError(t, w.back(t, sitetest.Jane, second))
	assert.Equal(t, "Back soon.", w.Site().Environment(site.EnvProd).StatusMessage)
	assert.Nil(t, w.step(t, sitetest.Jane, func() {}), "nothing changed")
}

func TestChanged_AReleaseComesBackAndAFirstOneDoesNot(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	assert.Nil(t, w.step(t, sitetest.Jane, func() { require.Equal(t, 1, w.Publish(ctx, "", map[string]string{"index.html": "1"})) }), "an environment cannot serve nothing again")
	step := w.step(t, sitetest.Jane, func() { require.Equal(t, 2, w.Publish(ctx, "", map[string]string{"index.html": "2"})) })
	require.NoError(t, w.back(t, sitetest.Jane, step))
	assert.Equal(t, 1, w.Site().Environment(site.EnvDev).Release)
}

func TestChanged_AccessComesBack(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	w.Store.TeamList = []teamgrant.Grant{{ProjectID: "prj_a", Level: site.LevelView, Environments: []string{"dev"}}}
	step := w.step(t, sitetest.Jane, func() {
		_, err := w.Service.Grant(ctx, sitetest.Jane, sitetest.Shop, sitesvc.GrantRequest{Email: sitetest.Joe.Email, Level: site.LevelManage})
		require.NoError(t, err)
		_, err = w.Service.Grant(ctx, sitetest.Jane, sitetest.Shop, sitesvc.GrantRequest{Persona: "supplier", Level: site.LevelView, Environments: []string{"dev"}})
		require.NoError(t, err)
		require.NoError(t, w.Service.Revoke(ctx, sitetest.Jane, sitetest.Shop, sitetest.Vi.Email, ""))
		w.Store.TeamList = nil
		open := true
		_, err = w.Ops.SetEnvironment(ctx, sitetest.Jane, sitetest.Shop, sitetest.Stage, sitesvc.EnvironmentChange{InternalView: &open})
		require.NoError(t, err)
	})
	assert.ErrorIs(t, w.back(t, sitetest.Mo, step), undo.ErrNotThere, "who manages the site is the owner's to say")
	require.NoError(t, w.back(t, sitetest.Jane, step))
	held := map[string]string{}
	for _, g := range w.Store.GrantList {
		held[g.Email+g.Persona] = g.Level
	}
	assert.Equal(t, map[string]string{sitetest.Mo.Email: site.LevelManage, sitetest.Vi.Email: site.LevelView}, held)
	assert.Equal(t, "prj_a", w.Store.TeamList[0].ProjectID)
	assert.False(t, w.Site().Environment(sitetest.Stage).InternalView)
	step = w.step(t, sitetest.Jane, func() {
		w.Store.TeamList = append(w.Store.TeamList, teamgrant.Grant{ProjectID: "prj_b", Level: site.LevelView})
	})
	require.NoError(t, w.back(t, sitetest.Jane, step))
}

func TestChanged_FoldersComeBack(t *testing.T) {
	w := newWorld(t)
	photos := site.Mount{Prefix: "/photos/", Scope: "global", Folder: "stores"}
	own := site.Mount{Prefix: "/photos/", Scope: "global", Folder: "approved"}
	st := w.Store.Sites[sitetest.ShopID]
	st.Media, st.Environment(site.EnvProd).Media = []site.Mount{photos}, []site.Mount{own}
	k := kept{
		Before: State{Folders: map[string]folder{"/photos/": folderOf(photos)}, Own: map[string]folder{"prod/photos/": folderOf(own)}},
		After:  State{Own: map[string]folder{"stage/photos/": folderOf(own)}},
	}
	assert.Equal(t, []site.Mount{photos}, foldersBefore(nil, k))
	changes := ownBefore(w.Site(), k)
	assert.Equal(t, []site.FolderChange{{Prefix: "/photos/"}}, changes[sitetest.Stage], "as the site has it")
	assert.Equal(t, "approved", changes[site.EnvProd][0].Folder)

	step := w.step(t, sitetest.Jane, func() { st.Media, st.Environment(site.EnvProd).Media = nil, nil })
	require.NoError(t, w.back(t, sitetest.Jane, step))
	assert.Equal(t, "stores", w.Site().Media[0].Folder)
	assert.Equal(t, "approved", w.Site().Environment(site.EnvProd).Media[0].Folder)

	st.Media[0].Folder = sitetest.Closed
	assert.Nil(t, w.step(t, sitetest.Jane, func() { st.Media = nil }), "a folder the person cannot open")
}

// Folders come back together or not at all: with one the person cannot open,
// no other is shown in its place.
func TestRestore_NoFolderComesBackAlone(t *testing.T) {
	w := newWorld(t)
	st := w.Store.Sites[sitetest.ShopID]
	drafts, closed := site.Mount{Prefix: "/photos/", Scope: "global", Folder: "drafts"}, site.Mount{Prefix: "/photos/", Scope: "global", Folder: sitetest.Closed}
	st.Media, st.Environment(site.EnvProd).Media = []site.Mount{drafts}, []site.Mount{closed}
	assert.Nil(t, w.step(t, sitetest.Jane, func() { st.Media, st.Environment(site.EnvProd).Media = nil, nil }))

	// The folder was closed to them after the change.
	step, err := json.Marshal(kept{Before: State{
		Folders: map[string]folder{"/photos/": folderOf(drafts)}, Own: map[string]folder{"prod/photos/": folderOf(closed)},
	}})
	require.NoError(t, err)
	assert.ErrorIs(t, w.back(t, sitetest.Jane, step), undo.ErrNotThere)
	assert.Empty(t, w.Site().Media, "nothing was written")
}

func TestMay_WhatWaitsForAnApprovalHasNoWayBack(t *testing.T) {
	w := newWorld(t)
	st := w.Store.Sites[sitetest.ShopID]
	st.Environment(site.EnvProd).RequiresApproval = true
	was := status{Status: site.StatusRedirect, RedirectTo: "https://example.com"}
	k := kept{Before: State{Statuses: map[string]status{"prod": was}}, After: State{Statuses: map[string]status{"prod": {Status: site.StatusOnline}}}}
	assert.False(t, w.undo.may(t.Context(), sitetest.Jane, sitetest.ShopID, k))
	assert.True(t, w.undo.may(t.Context(), sitetest.Ada, sitetest.ShopID, k))
	assert.False(t, w.undo.may(t.Context(), sitetest.Vi, sitetest.ShopID, k))
	gone := kept{Before: State{Own: map[string]folder{"gone/a/": {}}}}
	assert.False(t, w.undo.may(t.Context(), sitetest.Ada, sitetest.ShopID, gone))
	assert.False(t, w.undo.may(t.Context(), sitetest.Ada, "site_none", k))
}

func TestService_WhatCannotBeReadOrKeptLeavesTheChange(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	before := w.undo.Read(ctx, sitetest.ShopID)
	w.Store.Sites[sitetest.ShopID].Environment("dev").InternalView = true
	agent := sitetest.Jane
	agent.Agent = true
	assert.Nil(t, w.undo.Changed(ctx, agent, sitetest.ShopID, before, everything))
	w.undo.Keep = func(context.Context, undo.Step) (*undo.Ticket, error) { return nil, errors.New("down") }
	assert.Nil(t, w.undo.Changed(ctx, sitetest.Jane, sitetest.ShopID, before, everything))
	w.Store.Err = errors.New("down")
	assert.Nil(t, w.undo.Read(ctx, sitetest.ShopID))
	assert.Nil(t, w.undo.Changed(ctx, sitetest.Jane, sitetest.ShopID, w.step0(), everything))
	require.Error(t, w.undo.Restore(ctx, sitetest.Jane, sitetest.ShopID, json.RawMessage(`{}`)))
	require.Error(t, w.undo.Restore(ctx, sitetest.Jane, sitetest.ShopID, json.RawMessage(`{`)))
	w.Store.Err = nil
	assert.ErrorIs(t, w.undo.Restore(ctx, sitetest.Jane, "site_none", json.RawMessage(`{}`)), undo.ErrChanged)
	assert.ErrorIs(t, refusal(site.ErrStale), undo.ErrChanged)
	assert.ErrorIs(t, refusal(&sitesvc.RefusedError{Msg: "no"}), undo.ErrNotThere)
	assert.NoError(t, refusal(nil))
}

// step0 is a site with nothing on it.
func (*world) step0() *State { return &State{} }

func TestSame(t *testing.T) {
	at := time.Now()
	assert.True(t, same(access{Level: "view"}, access{Level: "view", Environments: []string{}}))
	assert.False(t, same(status{BackAt: &at}, status{}))
}

func TestChanged_KeepsOnlyWhatTheChangeWasAbout(t *testing.T) {
	w := newWorld(t)
	before := w.undo.Read(t.Context(), sitetest.ShopID)
	st := w.Store.Sites[sitetest.ShopID]
	st.Environment(sitetest.Stage).InternalView, st.Environment(site.EnvProd).InternalView = true, true
	st.Media = []site.Mount{{Prefix: "/news/"}, {Prefix: "/photos/"}}
	st.Environment(site.EnvProd).Media = []site.Mount{{Prefix: "/news/", Folder: "own"}, {Prefix: "/photos/", Folder: "own"}}
	w.Store.GrantList = append(w.Store.GrantList, site.Grant{Email: "dee@example.com", Level: site.LevelView}, site.Grant{Email: "cloe@example.com", Level: site.LevelView})
	for about, want := range map[*Touched]State{
		{People: []string{"dee@example.com"}}: {People: map[string]access{"dee@example.com": {Level: site.LevelView}}},
		{Internal: []string{sitetest.Stage}}:  {Internal: map[string]bool{sitetest.Stage: true}},
		{Folders: []string{"/news/"}}:         {Folders: map[string]folder{"/news/": {}}, Own: map[string]folder{"prod/news/": {Folder: "own"}}},
	} {
		w.steps = nil
		require.NotNil(t, w.undo.Changed(t.Context(), sitetest.Jane, sitetest.ShopID, before, *about))
		step, ok := w.steps[0].Before.(kept)
		require.True(t, ok)
		got, err := json.Marshal(step.After)
		require.NoError(t, err)
		expected, err := json.Marshal(want)
		require.NoError(t, err)
		assert.JSONEq(t, string(expected), string(got))
	}
	assert.Nil(t, w.undo.Changed(t.Context(), sitetest.Jane, sitetest.ShopID, before, Touched{People: []string{"lea@example.com"}}), "only others changed something")
}

func TestChanged_TheDescriptionAndTheOwnerComeBack(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	var text string
	about := func(by sitesvc.Actor, u sitesvc.UpdateRequest) func() {
		return func() {
			_, err := w.Service.Update(ctx, by, sitetest.Shop, u)
			require.NoError(t, err)
		}
	}
	was := w.Site().Description
	text = "Everything we sell."
	step := w.step(t, sitetest.Jane, about(sitetest.Jane, sitesvc.UpdateRequest{Description: &text}))
	assert.ErrorIs(t, w.undo.MayRestore(ctx, sitetest.Mo, sitetest.ShopID, step), undo.ErrNotAllowed, "the owner says what the site is")
	require.NoError(t, w.undo.MayRestore(ctx, sitetest.Jane, sitetest.ShopID, step))
	require.NoError(t, w.back(t, sitetest.Jane, step))
	assert.Equal(t, was, w.Site().Description)

	// The access the owner before kept goes with the owner.
	joe := sitetest.Joe.Email
	change := sitesvc.UpdateRequest{Owner: &joe, KeepOwner: true}
	before := w.undo.Read(ctx, sitetest.ShopID)
	about(sitetest.Ada, change)()
	people := []string{sitetest.Jane.Email, joe}
	w.steps = nil
	require.NotNil(t, w.undo.Changed(ctx, sitetest.Ada, sitetest.ShopID, before, Touched{About: []string{Owner}, People: people}))
	raw, err := json.Marshal(w.steps[0].Before)
	require.NoError(t, err)
	require.NoError(t, w.back(t, sitetest.Ada, raw))
	assert.Equal(t, sitetest.Jane.Email, w.Site().OwnerEmail)
	for _, g := range w.Store.GrantList {
		assert.NotEqual(t, sitetest.Jane.Email, g.Email)
	}
	assert.ErrorIs(t, w.back(t, sitetest.Ada, raw), undo.ErrChanged)

	// Whoever gives a site away has no say in who owns it any more.
	assert.Nil(t, w.step(t, sitetest.Jane, about(sitetest.Jane, change)))
	assert.Equal(t, joe, w.Site().OwnerEmail)
}
