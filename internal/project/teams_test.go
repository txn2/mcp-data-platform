package project

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStanding_FollowsTheTeam is #2910's team rule: a named Lead or Member
// manages through a manage grant, a Viewer and a persona member do not, a
// child's own entry wins, and an external person stands on no team.
func TestStanding_FollowsTheTeam(t *testing.T) {
	ctx := context.Background()
	svc, _, rec := fixture()
	parent, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	web, err := svc.Create(ctx, priya, CreateInput{Name: "Website redesign", Parent: parent.ID})
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, web.ID, MemberInput{Email: sam.Email, Role: RoleMember}, nil)
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, web.ID, MemberInput{Email: victor.Email, Role: RoleViewer}, nil)
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, parent.ID, MemberInput{Persona: "web-team", Role: RoleMember}, nil)
	require.NoError(t, err)

	st, err := svc.Standing(ctx, web.ID, sam.Email, nil, false)
	require.NoError(t, err)
	assert.Equal(t, Standing{Role: RoleMember, ByEmail: true, Manages: true}, st)

	st, _ = svc.Standing(ctx, web.ID, priya.Email, nil, false)
	assert.True(t, st.Manages, "the creator is Lead")
	st, _ = svc.Standing(ctx, web.ID, victor.Email, nil, false)
	assert.Equal(t, Standing{Role: RoleViewer, ByEmail: true}, st)
	st, _ = svc.Standing(ctx, web.ID, "pat@example.com", []string{"web-team"}, false)
	assert.Equal(t, Standing{Role: RoleMember, ByPersona: true}, st, "inherited through a persona: view, never manage")
	st, _ = svc.Standing(ctx, web.ID, sam.Email, nil, true)
	assert.Equal(t, Standing{}, st, "external")
	st, _ = svc.Standing(ctx, "prj_missing", sam.Email, nil, false)
	assert.Equal(t, Standing{}, st)

	require.NoError(t, svc.RemoveMember(ctx, priya, web.ID, sam.Email, ""))
	st, _ = svc.Standing(ctx, web.ID, sam.Email, nil, false)
	assert.Equal(t, Standing{}, st, "removed, the next read has nothing")

	require.NoError(t, svc.Link(ctx, priya, web.ID, KindSite, "acme-web"))
	name, ok := svc.LinkedProject(ctx, priya, web.ID, KindSite, "acme-web")
	assert.True(t, ok)
	assert.Equal(t, "Website redesign", name)
	_, ok = svc.LinkedProject(ctx, out, web.ID, KindSite, "acme-web")
	assert.False(t, ok, "a project the caller does not see")
	_, ok = svc.LinkedProject(ctx, priya, web.ID, KindSite, "other-site")
	assert.False(t, ok, "a site the project does not link")

	reach, err := svc.ReachOf(ctx, priya, web.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{priya.Email, victor.Email}, reach.People)
	assert.Equal(t, []string{"web-team"}, reach.Personas)
	_, err = svc.ReachOf(ctx, out, web.ID)
	require.ErrorIs(t, err, ErrNotFound)
	people, personas, err := svc.CountReach(ctx, web.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, people)
	assert.Equal(t, 1, personas)

	var dropped []Link
	svc.Unlinked = func(_ context.Context, _ Actor, _ string, links []Link) { dropped = append(dropped, links...) }
	require.NoError(t, svc.Unlink(ctx, priya, web.ID, KindSite, "acme-web"))
	assert.Equal(t, []Link{{ProjectID: web.ID, Kind: KindSite, ItemID: "acme-web"}}, dropped)
	require.NoError(t, svc.Link(ctx, priya, web.ID, KindSite, "acme-web"))
	dropped = nil
	require.NoError(t, svc.Delete(ctx, priya, web.ID))
	require.Len(t, dropped, 1, "a deleted project's links are dropped first")

	svc.Note(ctx, priya, "site_access_grant", parent.ID, map[string]any{"site": "acme-web"})
	assert.Equal(t, "site_access_grant", (*rec)[len(*rec)-1].action)
}
