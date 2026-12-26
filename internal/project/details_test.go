package project

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAPersonLeavesAProjectThemselves (#3316): whatever their role, unless they
// are its only Lead; nobody but a Lead takes off anyone else.
func TestAPersonLeavesAProjectThemselves(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Harbor Street"})
	require.NoError(t, err)
	_, err = svc.SetMembers(ctx, priya, p.ID, []MemberInput{{Email: sam.Email, Role: RoleViewer}, {Persona: "analyst", Role: RoleMember}}, nil)
	require.NoError(t, err)

	require.ErrorIs(t, svc.RemoveMember(ctx, sam, p.ID, priya.Email, ""), ErrNotAllowed)
	require.ErrorIs(t, svc.RemoveMember(ctx, victor, p.ID, "", "analyst"), ErrNotAllowed)
	require.ErrorContains(t, svc.RemoveMember(ctx, victor, p.ID, victor.Email, ""), "is not on Harbor Street's own team")
	require.NoError(t, svc.RemoveMember(ctx, sam, p.ID, "Sam@Example.com", ""))
	require.ErrorIs(t, svc.RemoveMember(ctx, sam, p.ID, sam.Email, ""), ErrNotFound, "they are not on it any more")
	require.ErrorContains(t, svc.RemoveMember(ctx, priya, p.ID, priya.Email, ""), "make someone else Lead first")
}

// TestLinesOfATeamAreCheckedTogether (#3327): one refused refuses them all, and
// one call may hand the Lead on.
func TestLinesOfATeamAreCheckedTogether(t *testing.T) {
	ctx := context.Background()
	svc, repo, _ := fixture()
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Harbor Street"})
	require.NoError(t, err)
	outside := func(email string) bool { return strings.HasSuffix(email, "@printing.example") }
	for _, list := range [][]MemberInput{
		{},
		make([]MemberInput, 201),
		{{Email: sam.Email}, {Email: "dana@printing.example"}},
		{{Email: sam.Email}, {Email: "Sam@example.com", Role: RoleLead}},
		{{Email: sam.Email}, {Email: priya.Email, Role: RoleMember}},
		{{Email: sam.Email, Persona: "analyst"}},
		{{Email: "not an address"}},
	} {
		_, err := svc.SetMembers(ctx, priya, p.ID, list, outside)
		require.Error(t, err, list)
		assert.Len(t, repo.members, 1)
	}
	_, err = svc.SetMembers(ctx, priya, p.ID, []MemberInput{{Email: sam.Email, Role: RoleLead}, {Email: priya.Email, Role: RoleMember}}, outside)
	require.NoError(t, err)
}

// TestThePurposeOfAProjectHasALimit (#3328): counted in characters, and a longer
// one from before there was a limit is still saved with the project.
func TestThePurposeOfAProjectHasALimit(t *testing.T) {
	ctx := context.Background()
	svc, repo, _ := fixture()
	_, err := svc.Create(ctx, priya, CreateInput{Name: "Harbor", Description: strings.Repeat("ä", 1001)})
	require.ErrorContains(t, err, "at most 1000 characters; this one has 1001")
	p, err := svc.Create(ctx, priya, CreateInput{Name: strings.Repeat("ä", 120), Description: strings.Repeat("ä", 1000)})
	require.NoError(t, err)

	old := strings.Repeat("o", 1500)
	repo.projects[p.ID].Description = old
	name := "Harbor Street"
	_, err = svc.Update(ctx, priya, p.ID, Patch{Name: &name, Description: &old})
	require.NoError(t, err)
	longer := old + "x"
	_, err = svc.Update(ctx, priya, p.ID, Patch{Description: &longer})
	require.Error(t, err)
	require.ErrorContains(t, svc.Relate(ctx, priya, Relation{A: p.ID, B: "prj_x", LabelOther: strings.Repeat("w", 101)}), "at most 100 characters")
}

// TestAMoveIsCheckedWithoutBeingMade (#3328).
func TestAMoveIsCheckedWithoutBeingMade(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	a, err := svc.Create(ctx, priya, CreateInput{Name: "A"})
	require.NoError(t, err)
	b, err := svc.Create(ctx, priya, CreateInput{Name: "B"})
	require.NoError(t, err)
	require.NoError(t, svc.CheckMove(ctx, priya, b.ID, a.ID))
	require.ErrorContains(t, svc.CheckMove(ctx, priya, a.ID, a.ID), "cannot sit under itself")
	require.ErrorIs(t, svc.CheckMove(ctx, sam, b.ID, a.ID), ErrNotFound)
	got, err := svc.Open(ctx, priya, b.ID, RoleLead, "")
	require.NoError(t, err)
	assert.Empty(t, got.Project.ParentID)
	assert.Equal(t, []string{b.ID}, got.Chain)
	_, err = svc.Open(ctx, sam, b.ID, RoleViewer, "")
	require.ErrorIs(t, err, ErrNotFound)
}
