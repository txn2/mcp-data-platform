package project

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGet_SubProjectsAndAncestors holds #2987: a parent lists the
// sub-projects the reader can open with their Leads, list fields and the items
// they can open; the breadcrumb names each ancestor the reader can open; and
// items within a project include every sub-project's, labeled.
func TestGet_SubProjectsAndAncestors(t *testing.T) {
	ctx := context.Background()
	svc, repo, _ := fixture()
	repo.fields = append(repo.fields,
		Field{ID: "fld_client", Label: "Client", Type: FieldText, Visibility: VisibleTeam, ShowInLists: true},
		Field{ID: "fld_note", Label: "Note", Type: FieldText, Visibility: VisibleTeam})
	acme, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	web, err := svc.Create(ctx, priya, CreateInput{Name: "Acme website", Parent: acme.ID, Values: map[string]string{"fld_client": "Acme Inc", "fld_note": "n"}})
	require.NoError(t, err)
	booking, err := svc.Create(ctx, priya, CreateInput{Name: "Acme booking", Parent: acme.ID})
	require.NoError(t, err)
	deep, err := svc.Create(ctx, priya, CreateInput{Name: "Booking API", Parent: booking.ID})
	require.NoError(t, err)
	require.NoError(t, svc.Link(ctx, priya, web.ID, KindSite, "acme-web"))
	require.NoError(t, svc.Link(ctx, priya, web.ID, KindAsset, "logo"))
	require.NoError(t, svc.Link(ctx, priya, deep.ID, KindAutomation, "sync"))
	require.NoError(t, svc.Link(ctx, admin, deep.ID, KindAsset, "secret-doc"))

	v, err := svc.Get(ctx, priya, acme.ID)
	require.NoError(t, err)
	require.Len(t, v.SubProjects, 2)
	byName := map[string]SubProject{}
	for _, sp := range v.SubProjects {
		byName[sp.Name] = sp
	}
	w := byName["Acme website"]
	assert.Equal(t, []string{"priya@example.com"}, w.Leads)
	assert.Equal(t, 2, w.ItemCount, "the items the reader can open")
	assert.Equal(t, 1, w.TeamSize)
	require.Len(t, w.Fields, 1, "only fields marked to show in lists")
	assert.Equal(t, "Acme Inc", w.Fields[0].Value)
	assert.Equal(t, 1, byName["Acme booking"].SubProjects)
	assert.Empty(t, v.Ancestors, "a top-level project has none")

	dv, err := svc.Get(ctx, priya, deep.ID)
	require.NoError(t, err)
	assert.Equal(t, []Crumb{{ID: acme.ID, Name: "Acme", Open: true}, {ID: booking.ID, Name: "Acme booking", Open: true}}, dv.Ancestors)

	// sam is on the deepest project only: its ancestors are not named.
	_, err = svc.SetMember(ctx, priya, deep.ID, MemberInput{Email: "sam@example.com", Role: RoleViewer}, nil)
	require.NoError(t, err)
	sv, err := svc.Get(ctx, sam, deep.ID)
	require.NoError(t, err)
	assert.Equal(t, []Crumb{{}, {}}, sv.Ancestors, "an ancestor the reader is not on carries no name or id")
	_, err = svc.Get(ctx, sam, acme.ID)
	require.ErrorIs(t, err, ErrNotFound)

	within, err := svc.ItemsWithin(ctx, priya, acme.ID, "", "")
	require.NoError(t, err)
	require.Len(t, within[KindAutomation], 1)
	assert.Equal(t, deep.ID, within[KindAutomation][0].Project)
	assert.Equal(t, "Booking API", within[KindAutomation][0].ProjectName)
	assert.Len(t, within[KindAsset], 1, "the asset the reader cannot open is not listed")
	assert.Equal(t, web.ID, within[KindAsset][0].Project)

	_, err = svc.ItemsWithin(ctx, out, acme.ID, "", "")
	require.ErrorIs(t, err, ErrNotFound)
}
