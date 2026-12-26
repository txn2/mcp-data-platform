package siteopeners

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/roster"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// sale is the project "Spring sale": lea leads it, and designers are on it.
type sale struct{ err error }

func (sale) List(context.Context, sitesvc.Actor, string) ([]siteteam.Grant, error) {
	return []siteteam.Grant{
		{ProjectID: "prj_sale", Level: site.LevelManage, ProjectName: "Spring sale", People: []string{"new@example.com"}},
		{ProjectID: "prj_other", Level: site.LevelView, Environments: []string{"dev"}},
	}, nil
}

func (s sale) Stands(_ context.Context, id string) (func(string, []string, bool) teamgrant.Standing, error) {
	return func(email string, personas []string, out bool) teamgrant.Standing {
		switch {
		case id == "prj_other" && email == "dee@example.com":
			return teamgrant.Standing{ByEmail: true, Role: "lead"}
		case id != "prj_sale" || out:
		case email == "lea@example.com" || email == "new@example.com":
			return teamgrant.Standing{ByEmail: true, Manages: email[0] == 'l', Role: "lead"}
		case len(personas) == 1 && personas[0] == "designer":
			return teamgrant.Standing{ByPersona: true, Role: "member"}
		}
		return teamgrant.Standing{}
	}, s.err
}

func audience(t *testing.T) *Audience {
	t.Helper()
	w := sitetest.New()
	st := w.Store.Sites[sitetest.ShopID]
	st.Environment(sitetest.Stage).InternalView = true
	w.Store.GrantList = append(w.Store.GrantList,
		site.Grant{Persona: "supplier", Level: site.LevelView, Environments: []string{"dev"}},
		site.Grant{Email: "cloe@example.com", Level: site.LevelView, Environments: []string{"dev"}},
		site.Grant{Email: "jane@example.com", Level: site.LevelView, Environments: []string{"dev"}},
	)
	s := &Service{Store: w.Store, Teams: sale{}, Admin: func(p string) bool { return p == "admin" }, People: func(context.Context) ([]roster.Person, error) {
		return []roster.Person{
			{Email: "Jane@example.com", Personas: []string{"analyst"}},
			{Email: "mo@example.com", Personas: []string{"analyst"}},
			{Email: "ada@example.com", Personas: []string{"admin"}},
			{Email: "lea@example.com", Name: "Lea", Personas: []string{"designer"}},
			{Email: "dee@example.com", Name: "Dee", Personas: []string{"designer"}},
			{Email: "exa@example.net", Personas: []string{"supplier"}, Out: true},
			{Email: "cloe@example.com", Out: true, Closed: true},
		}, nil
	}}
	a, err := s.Of(t.Context(), sitetest.Jane, w.Site())
	require.NoError(t, err)
	return a
}

func TestPerson(t *testing.T) {
	a := audience(t)
	for email, want := range map[string]struct {
		level string
		envs  []string
		kinds []string
	}{
		"JANE@example.com":  {site.LevelManage, []string{"dev", "stage", "prod"}, []string{Owner, Someone, Organization}},
		"ada@example.com":   {site.LevelManage, []string{"dev", "stage", "prod"}, []string{Administrator, Organization}},
		"lea@example.com":   {site.LevelManage, []string{"dev", "stage", "prod"}, []string{Team, Organization}},
		"exa@example.net":   {site.LevelView, []string{"dev"}, []string{Persona}},
		"cloe@example.com":  {"", []string{}, []string{}},
		"vi@client.example": {site.LevelView, []string{"prod"}, []string{Someone}},
		"who@example.com":   {"", []string{}, []string{}},
	} {
		p := a.Person(email)
		assert.Equal(t, want.level, p.Level, email)
		assert.Equal(t, want.envs, p.Environments, email)
		kinds := make([]string, 0, len(p.Reasons))
		for _, r := range p.Reasons {
			kinds = append(kinds, r.Kind)
		}
		assert.Equal(t, want.kinds, kinds, email)
	}
	assert.True(t, a.Person("who@example.com").NotSignedIn)
	assert.True(t, a.Person("cloe@example.com").Closed)
	assert.True(t, a.Person("exa@example.net").External)
	dee := a.Person("dee@example.com").Reasons
	assert.Equal(t, site.LevelView, dee[0].Level, "a member of the team views")
	assert.Equal(t, "member", dee[0].Role)
	assert.Equal(t, Reason{Kind: Team, Level: site.LevelView, Environments: []string{"dev"}, ProjectID: "prj_other", key: Team + "prj_other"}, dee[1],
		"neither the name of a project the reader cannot open, nor what she is on its team")
}

func TestEntries(t *testing.T) {
	entries := audience(t).Entries()
	kinds := make([]string, 0, len(entries))
	for _, e := range entries {
		kinds = append(kinds, e.Kind)
	}
	assert.Equal(t, []string{Owner, Someone, Organization, Team, Team, Persona, Someone, Someone}, kinds)
	assert.Equal(t, 5, entries[2].People, "everyone of the organization who can sign in")
	assert.Equal(t, 3, entries[3].People, "lea, dee and somebody who has not signed in")
	assert.Equal(t, 1, entries[5].People)
	assert.Equal(t, Organization, entries[1].Also[0].Kind)
	assert.Empty(t, entries[0].Name())
}

func TestMembers(t *testing.T) {
	a := audience(t)
	list, ok := a.Members("prj_sale")
	assert.True(t, ok)
	assert.Equal(t, []string{"new@example.com", "dee@example.com", "lea@example.com"}, []string{list[0].Email, list[1].Email, list[2].Email})
	_, ok = a.Members("prj_other")
	assert.False(t, ok, "a project the reader cannot open")
}

func TestWithout(t *testing.T) {
	a := audience(t)
	loss, ok := a.Without(Organization, "")
	require.True(t, ok)
	assert.Equal(t, Loss{Environments: []string{"stage"}, Lose: 0, Keep: 5}, *loss, "everyone else has it another way")
	loss, ok = a.Without(Someone, "VI@client.example")
	require.True(t, ok)
	assert.Equal(t, 1, loss.Lose)
	loss, _ = a.Without(Persona, "supplier")
	assert.Equal(t, 1, loss.Lose)
	_, ok = a.Without(Owner, "")
	assert.False(t, ok)
	_, ok = a.Without(Persona, "nobody")
	assert.False(t, ok)
}

func TestOf_WhatCannotBeRead(t *testing.T) {
	w := sitetest.New()
	boom := errors.New("down")
	s := &Service{Store: w.Store, Teams: sale{}, People: func(context.Context) ([]roster.Person, error) { return nil, boom }}
	_, err := s.Of(t.Context(), sitetest.Jane, w.Site())
	assert.ErrorIs(t, err, boom)
	s.Teams = sale{err: boom}
	_, err = s.Of(t.Context(), sitetest.Jane, w.Site())
	assert.ErrorIs(t, err, boom)
	w.Store.Err = boom
	_, err = s.Of(t.Context(), sitetest.Jane, w.Site())
	assert.ErrorIs(t, err, boom)
}
