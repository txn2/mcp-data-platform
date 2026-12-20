package project

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// TestGet_SubProjectsAndAncestors holds #2987: a parent lists the
// sub-projects the reader can open with their Leads, the attributes lists show and
// the items they can open; the breadcrumb names each ancestor the reader can open; and
// items within a project include every sub-project's, labeled.
func TestGet_SubProjectsAndAncestors(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	withAttributes(t, svc)
	acme, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	web, err := svc.Create(ctx, priya, CreateInput{Name: "Acme website", Parent: acme.ID, Attributes: attribute.Edit{
		AddGroup: "client-project", Attributes: json.RawMessage(`{"client-project": {"billing-code": "ACME-2041", "start": "2026-11-03"}}`),
	}})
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
	require.Len(t, w.Attributes, 2, "only the attributes marked to show in lists")
	assert.Equal(t, "ACME-2041", w.Attributes[0].Values[0].Text)
	assert.Empty(t, byName["Acme booking"].Attributes, "a project without the group shows none of its columns")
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

// TestLinkedIDs holds #2990's list filter: the ids of one kind linked to a
// project, its sub-projects' with sub, and a project the reader cannot open
// refused as not found.
func TestLinkedIDs(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	acme, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	web, err := svc.Create(ctx, priya, CreateInput{Name: "Acme website", Parent: acme.ID})
	require.NoError(t, err)
	require.NoError(t, svc.Link(ctx, priya, acme.ID, KindSite, "acme-web"))
	require.NoError(t, svc.Link(ctx, priya, web.ID, KindSite, "acme-web"))
	require.NoError(t, svc.Link(ctx, priya, web.ID, KindAutomation, "sync"))
	require.NoError(t, svc.Link(ctx, priya, web.ID, KindAsset, "logo"))

	ids, err := svc.LinkedIDs(ctx, priya, acme.ID, KindAutomation, false)
	require.NoError(t, err)
	assert.NotNil(t, ids)
	assert.Empty(t, ids, "the project alone holds no automation: an empty set, never nil")

	ids, err = svc.LinkedIDs(ctx, priya, acme.ID, KindAutomation, true)
	require.NoError(t, err)
	assert.Equal(t, []string{"sync"}, ids, "with sub-projects")

	ids, err = svc.LinkedIDs(ctx, priya, acme.ID, KindSite, true)
	require.NoError(t, err)
	assert.Equal(t, []string{"acme-web"}, ids, "an item in the project and its sub-project, once")

	_, err = svc.LinkedIDs(ctx, out, acme.ID, KindSite, false)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = svc.LinkedIDs(ctx, priya, acme.ID, "spreadsheet", false)
	var r *RefusedError
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "spreadsheet")

	// sam is on the sub-project only: the parent is not found, the
	// sub-project lists its own.
	_, err = svc.SetMember(ctx, priya, web.ID, MemberInput{Email: "sam@example.com", Role: RoleViewer}, nil)
	require.NoError(t, err)
	_, err = svc.LinkedIDs(ctx, sam, acme.ID, KindSite, true)
	require.ErrorIs(t, err, ErrNotFound)
	ids, err = svc.LinkedIDs(ctx, sam, web.ID, KindAutomation, true)
	require.NoError(t, err)
	assert.Equal(t, []string{"sync"}, ids)
}

// TestKindCounts holds the Project filter's counts (#2990): per project the
// reader is on, the items of a kind they can open, sub-projects' included
// with sub; a project the reader is not on is not counted.
func TestKindCounts(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	acme, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	web, err := svc.Create(ctx, priya, CreateInput{Name: "Acme website", Parent: acme.ID})
	require.NoError(t, err)
	other, err := svc.Create(ctx, admin, CreateInput{Name: "Other"})
	require.NoError(t, err)
	require.NoError(t, svc.Link(ctx, priya, web.ID, KindAsset, "logo"))
	require.NoError(t, svc.Link(ctx, admin, web.ID, KindAsset, "secret-doc"))

	counts, err := svc.KindCounts(ctx, priya, KindAsset, true)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{acme.ID: 1, web.ID: 1}, counts, "only what priya can open, in projects she is on")
	assert.NotContains(t, counts, other.ID)

	counts, err = svc.KindCounts(ctx, priya, KindAsset, false)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{acme.ID: 0, web.ID: 1}, counts)

	_, err = svc.KindCounts(ctx, priya, "spreadsheet", true)
	var r *RefusedError
	require.ErrorAs(t, err, &r)
}

// TestReading holds what a timeline is read with (#3159): the project first,
// its sub-projects where asked for, which the reader manages, and the names of
// the projects they open and no others.
func TestReading(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	acme, err := svc.Create(ctx, priya, CreateInput{Name: "Acme"})
	require.NoError(t, err)
	web, err := svc.Create(ctx, priya, CreateInput{Name: "Acme website", Parent: acme.ID})
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, web.ID, MemberInput{Email: "sam@example.com", Role: RoleViewer}, nil)
	require.NoError(t, err)

	r, err := svc.Reading(ctx, priya, acme.ID, true)
	require.NoError(t, err)
	require.Len(t, r.Projects, 2)
	assert.Equal(t, acme.ID, r.Projects[0].ID)
	assert.Equal(t, map[string]bool{acme.ID: true, web.ID: true}, r.Manages)
	assert.Equal(t, "priya@example.com", r.CreatedBy)
	r, err = svc.Reading(ctx, sam, web.ID, false)
	require.NoError(t, err)
	assert.Len(t, r.Projects, 1)
	assert.Equal(t, map[string]string{web.ID: "Acme website"}, r.Opens, "the parent is not named")
	assert.False(t, r.Manages[web.ID])
	r, err = svc.Reading(ctx, admin, acme.ID, false)
	require.NoError(t, err)
	assert.True(t, r.Manages[acme.ID])
	_, err = svc.Reading(ctx, out, acme.ID, false)
	require.ErrorIs(t, err, ErrNotFound)
}
