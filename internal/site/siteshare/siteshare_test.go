package siteshare

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteopeners"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

type teams struct {
	granted []siteteam.GrantRequest
	revoked []string
	err     error
}

func (s *teams) Grant(_ context.Context, _ sitesvc.Actor, _ string, r siteteam.GrantRequest) (*siteteam.Grant, error) {
	s.granted = append(s.granted, r)
	return &siteteam.Grant{}, s.err
}

func (s *teams) Revoke(_ context.Context, _ sitesvc.Actor, _, id string) error {
	s.revoked = append(s.revoked, id)
	return nil
}

func (*teams) List(context.Context, sitesvc.Actor, string) ([]siteteam.Grant, error) { return nil, nil }

func (*teams) Stands(context.Context, string) (func(string, []string, bool) teamgrant.Standing, error) {
	return func(string, []string, bool) teamgrant.Standing { return teamgrant.Standing{} }, nil
}

func newShare() (*sitetest.World, *teams, *Service) {
	w, tm := sitetest.New(), &teams{}
	open := &siteopeners.Service{Store: w.Store, Teams: tm, Admin: func(string) bool { return false }, People: func(context.Context) ([]roster.Person, error) {
		return []roster.Person{{Email: sitetest.Joe.Email, Personas: []string{"analyst"}}}, nil
	}}
	return w, tm, &Service{Sites: w.Service, Teams: tm, Openers: open}
}

func TestShare_EachHasTheirOwnResult(t *testing.T) {
	w, _, s := newShare()
	told := []string{}
	s.Tell = func(_ context.Context, _ sitesvc.Actor, _ *site.Site, g *site.Grant, message string) error {
		if told = append(told, g.Email+" "+message); g.Email == "new@example.com" {
			return errors.New("mailbox is full")
		}
		return nil
	}
	got, err := s.Share(t.Context(), sitetest.Mo, w.Site(), Request{
		Emails: []string{" Joe@example.com", "joe@example.com", "vi@client.example", "new@example.com", "nobody"}, Personas: []string{"supplier"},
		Level: site.LevelView, Environments: []string{"dev"}, Notify: true, Message: " Look. ",
	})
	require.NoError(t, err)
	require.Len(t, got, 5, "the same person twice is one")
	assert.Equal(t, Result{Kind: siteopeners.Someone, ID: "joe@example.com", OK: true, Level: site.LevelView, Environments: []string{"dev"}, Told: true}, got[0])
	assert.Equal(t, []string{"dev", "prod"}, got[1].Environments, "added to what they had")
	assert.True(t, got[2].NotSignedIn)
	assert.False(t, got[2].Told)
	assert.False(t, got[3].OK)
	assert.NotEmpty(t, got[3].Error)
	assert.True(t, got[4].OK)
	assert.Contains(t, told, "joe@example.com Look.")

	got, err = s.Share(t.Context(), sitetest.Mo, w.Site(), Request{Emails: []string{"x@example.com"}, Level: site.LevelManage, Notify: true})
	require.NoError(t, err)
	assert.Equal(t, "Only the owner and administrators can change who manages the site.", got[0].Error)
}

func TestShare_WithATeam(t *testing.T) {
	w, tm, s := newShare()
	r := Request{Project: "prj_a", Level: site.LevelView, Environments: []string{"dev"}, Notify: true}
	got, err := s.Share(t.Context(), sitetest.Jane, w.Site(), r)
	require.NoError(t, err)
	assert.True(t, got[0].OK)
	assert.Equal(t, "prj_a", tm.granted[0].Project)
	tm.err = errors.New("pq: password")
	got, err = s.Share(t.Context(), sitetest.Jane, w.Site(), r)
	require.NoError(t, err)
	assert.Equal(t, "Your changes could not be saved. Try again.", got[0].Error)
	w.Store.Err = errors.New("down")
	_, err = s.Share(t.Context(), sitetest.Jane, w.Site(), r)
	assert.Error(t, err)
}

func TestShare_Refusals(t *testing.T) {
	w, _, s := newShare()
	one := []string{"a@example.com"}
	for want, r := range map[string]Request{
		"Select who to share with.":                                    {Level: site.LevelManage},
		"Share either with people and personas or with a project team": {Emails: one, Project: "p"},
		"The limit is 50.":                                             {Emails: slices.Repeat(one, 51)},
		"The limit is 500.":                                            {Emails: one, Message: strings.Repeat("é", 501)},
		"Select an environment.":                                       {Emails: one, Level: site.LevelView},
		"Personas can only have view access":                           {Personas: one, Level: site.LevelManage},
	} {
		_, err := s.Share(t.Context(), sitetest.Jane, w.Site(), r)
		assert.ErrorContains(t, err, want)
	}
	assert.False(t, s.tell(t.Context(), sitetest.Jane, w.Site(), nil, ""), "no mail is set up")
}

func TestSetAndRemove(t *testing.T) {
	w, tm, s := newShare()
	ctx, view := t.Context(), site.LevelView
	set := func(c Change) error { return s.Set(ctx, sitetest.Jane, w.Site(), c) }
	require.NoError(t, set(Change{Organization: true, Environments: []string{"dev", "stage"}}))
	require.NoError(t, set(Change{Organization: true, Environments: []string{"stage"}}))
	assert.False(t, w.Site().Environment("dev").InternalView)
	assert.True(t, w.Site().Environment("stage").InternalView)
	require.NoError(t, set(Change{Persona: "supplier", Level: view, Environments: []string{"dev"}}))
	require.NoError(t, set(Change{Project: "prj_a", Level: view, Environments: []string{"dev"}}))
	require.NoError(t, set(Change{Email: sitetest.Mo.Email, Level: view, Environments: []string{"dev"}}))
	assert.ErrorContains(t, set(Change{Organization: true, Environments: []string{"gone"}}), "does not exist")
	assert.ErrorContains(t, set(Change{Email: "a@example.com"}), "Select an environment")
	assert.ErrorContains(t, set(Change{Email: "a@example.com", Persona: "b"}), "Name one")

	remove := func(c Change) error { return s.Remove(ctx, sitetest.Jane, w.Site(), c) }
	require.NoError(t, remove(Change{Organization: true}))
	assert.False(t, w.Site().Environment("stage").InternalView)
	require.NoError(t, remove(Change{Project: "prj_a"}))
	assert.Equal(t, []string{"prj_a"}, tm.revoked)
	require.NoError(t, remove(Change{Persona: "supplier"}))
	assert.ErrorContains(t, remove(Change{}), "Name one")
	assert.Len(t, w.Store.GrantList, 2)
	w.Store.Err = errors.New("down")
	assert.Error(t, set(Change{Organization: true, Environments: []string{"dev"}}))
}
