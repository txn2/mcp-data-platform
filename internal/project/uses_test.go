package project

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// linkedItems opens a webhook source to an administrator, and to anyone
// resolving it as an item linked to a project they open; every other kind
// by the memItems table.
type linkedItems struct{ memItems }

func (i linkedItems) Resolve(ctx context.Context, actor Actor, kind string, ids []string) (map[string]Item, error) {
	if kind != KindWebhookSource {
		return i.memItems.Resolve(ctx, actor, kind, ids)
	}
	out := map[string]Item{}
	if actor.Admin || Linked(ctx) {
		for _, id := range ids {
			out[id] = Item{Kind: kind, ID: id, Name: id, Facts: map[string]any{}}
		}
	}
	return out, nil
}

// fixedUses reports what each automation uses.
type fixedUses map[string][]Use

func (f fixedUses) Uses(_ context.Context, _ Actor, work []Item) ([]Use, error) {
	var out []Use
	for _, w := range work {
		for _, u := range f[w.ID] {
			u.By = []ItemRef{{Kind: w.Kind, ID: w.ID}}
			out = append(out, u)
		}
	}
	return out, nil
}

// TestUses_NamedToWhoMayOpenThemCountedOtherwise is #2996's criteria 5-7 at
// the service: a source only an administrator links; once linked the team
// sees it; what the work uses and the project does not link is listed with
// the work using it when the reader may open it, and counted when not.
func TestUses_NamedToWhoMayOpenThemCountedOtherwise(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	svc.Items = linkedItems{memItems{open: map[string][]string{
		"sam@example.com":   {"automation/sync", "connection/crm"},
		"priya@example.com": {"automation/sync", "connection/crm", "connection/finance"},
	}}}
	svc.Uses = fixedUses{"sync": {
		{Kind: KindWebhookSource, ID: "orders-hook"},
		{Kind: KindConnection, ID: "crm"},
		{Kind: KindConnection, ID: "finance"},
	}}
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Orders"})
	require.NoError(t, err)
	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: sam.Email, Role: RoleMember}, nil)
	require.NoError(t, err)
	require.NoError(t, svc.Link(ctx, sam, p.ID, KindAutomation, "sync"))

	err = svc.Link(ctx, priya, p.ID, KindWebhookSource, "orders-hook")
	require.ErrorIs(t, err, ErrNotAllowed, "a Lead who is not an administrator links no source")

	page, err := svc.Get(ctx, sam, p.ID)
	require.NoError(t, err)
	assert.Nil(t, page.Uses, "the page reads what the work uses from its own route (#3000)")
	v, err := svc.GetWithUses(ctx, sam, p.ID)
	require.NoError(t, err)
	own, err := svc.UsesOf(ctx, sam, p.ID)
	require.NoError(t, err)
	assert.Equal(t, v.Uses, own, "the route answers what manage_project get carries")
	names := depNames(v.Uses.Unlinked)
	assert.Equal(t, []string{"name of crm"}, names, "the source and finance are not Sam's to open")
	assert.Equal(t, 2, v.Uses.Hidden)
	assert.Equal(t, []ItemRef{{Kind: KindAutomation, ID: "sync", Name: "name of sync"}}, v.Uses.Unlinked[0].UsedBy)
	sync := v.Items[KindAutomation][0]
	assert.Equal(t, []ItemRef{{Kind: KindConnection, ID: "crm", Name: "name of crm"}}, sync.Uses)
	assert.Equal(t, 2, sync.UsesHidden)

	require.NoError(t, svc.Link(ctx, admin, p.ID, KindWebhookSource, "orders-hook"))
	v, err = svc.GetWithUses(ctx, sam, p.ID)
	require.NoError(t, err)
	require.Len(t, v.Items[KindWebhookSource], 1, "linked, the team sees the source")
	assert.Equal(t, 1, v.Uses.Hidden, "linked, it is no longer an unlinked dependency")
	assert.True(t, slices.ContainsFunc(v.Items[KindAutomation][0].Uses, func(r ItemRef) bool { return r.ID == "orders-hook" }),
		"the automation names the source its team now sees")

	v, err = svc.GetWithUses(ctx, priya, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"name of crm", "name of finance"}, depNames(v.Uses.Unlinked))
	assert.Equal(t, 0, v.Uses.Hidden)

	svc.Uses = nil
	v, err = svc.GetWithUses(ctx, priya, p.ID)
	require.NoError(t, err)
	assert.Equal(t, &Uses{Unlinked: []Dependency{}}, v.Uses)

	_, err = svc.UsesOf(ctx, Actor{Email: "nobody@example.com"}, p.ID)
	require.ErrorIs(t, err, ErrNotFound, "a reader on no team reads nothing of what the work uses")
	_, err = svc.GetWithUses(ctx, Actor{Email: "nobody@example.com"}, p.ID)
	require.ErrorIs(t, err, ErrNotFound, "nor the project with its uses")
}

func depNames(deps []Dependency) []string {
	out := make([]string, 0, len(deps))
	for _, d := range deps {
		out = append(out, d.Name)
	}
	return out
}
