package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lookupItems is memItems with a Lookup naming "nightly-sync" as the
// automation "sync", and refusing "shared" as a name two owners hold.
type lookupItems struct{ memItems }

func (lookupItems) LookupID(_ context.Context, _ Actor, kind, item string) (string, error) {
	switch {
	case kind == KindAutomation && item == "nightly-sync":
		return "sync", nil
	case kind == KindAutomation && item == "shared":
		return "", refused("2 automations are named \"shared\", owned by a@example.com, b@example.com")
	}
	return item, nil
}

// TestLinkMany: each item is checked and applied as its own call would be;
// a refused one is skipped with its reason and the rest are linked, and an
// unlink of the same list removes them (#3002).
func TestLinkMany(t *testing.T) {
	ctx := context.Background()
	svc, repo, rec := fixture()
	items, ok := svc.Items.(memItems)
	require.True(t, ok)
	svc.Items = lookupItems{items}
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Bulk"})
	require.NoError(t, err)

	got, err := svc.LinkMany(ctx, priya, p.ID, []LinkItem{
		{KindAsset, "logo"},
		{KindAutomation, "nightly-sync"},
		{KindSite, "acme-web"},
		{KindAsset, "not-mine"},
		{KindAutomation, "shared"},
		{"nonsense", "x"},
	}, false)
	require.NoError(t, err)
	assert.Equal(t, 6, got.Requested)
	assert.Equal(t, []LinkItem{{KindAsset, "logo"}, {KindAutomation, "sync"}, {KindSite, "acme-web"}}, got.Applied)
	require.Len(t, got.Skipped, 3)
	assert.Contains(t, got.Skipped[0].Reason, "that you can open")
	assert.Contains(t, got.Skipped[1].Reason, "owned by a@example.com, b@example.com")
	assert.Contains(t, got.Skipped[2].Reason, "kind is one of")
	links, _ := repo.Links(ctx, []string{p.ID})
	assert.Len(t, links, 3)
	n := 0
	for _, r := range *rec {
		if r.action == "link" {
			n++
		}
	}
	assert.Equal(t, 3, n, "each applied item is audited as its own link")

	// The script's name unlinks what its id linked.
	got, err = svc.LinkMany(ctx, priya, p.ID, []LinkItem{{KindAsset, "logo"}, {KindAutomation, "nightly-sync"}, {KindSite, "acme-web"}, {KindSite, "gone"}}, true)
	require.NoError(t, err)
	assert.Len(t, got.Applied, 3)
	require.Len(t, got.Skipped, 1)
	assert.Contains(t, got.Skipped[0].Reason, "is not linked")
	links, _ = repo.Links(ctx, []string{p.ID})
	assert.Empty(t, links)
}

// TestWhoTakesWhatOut (#3323, #3326): a page kept elsewhere is a Lead's to take
// out and a webhook source an administrator's, one at a time and many at once.
// Whoever added a page takes it back while an undo lasts.
func TestWhoTakesWhatOut(t *testing.T) {
	ctx := context.Background()
	sam, vera, admin := Actor{Email: "sam@example.com"}, Actor{Email: "vera@example.com"}, Actor{Email: "admin@example.com", Admin: true}
	setup := func(t *testing.T, links ...Link) (*Service, *memRepo, string) {
		t.Helper()
		svc, repo, _ := fixture()
		p, err := svc.Create(ctx, priya, CreateInput{Name: "Harbor Street"})
		require.NoError(t, err)
		_, err = svc.SetMembers(ctx, priya, p.ID, []MemberInput{{Email: sam.Email, Role: RoleMember}, {Email: vera.Email, Role: RoleViewer}}, nil)
		require.NoError(t, err)
		for _, l := range links {
			l.ProjectID = p.ID
			repo.links = append(repo.links, l)
		}
		return svc, repo, p.ID
	}
	page := func(by string, ago time.Duration) Link {
		return Link{Kind: KindKnowledgePage, ItemID: "kp_1", LinkedBy: by, LinkedAt: time.Now().Add(-ago)}
	}
	hook, asset := Link{Kind: KindWebhookSource, ItemID: "orders", LinkedBy: admin.Email}, Link{Kind: KindAsset, ItemID: "logo", LinkedBy: priya.Email}
	const lead, administrator = "only a Lead takes a page from Knowledge out", "only an administrator takes a webhook source out"
	for name, c := range map[string]struct {
		who  Actor
		link Link
		why  string
	}{
		"a Lead takes a page out":                  {priya, page("zoe@example.com", time.Hour), ""},
		"an administrator takes a page out":        {admin, page("zoe@example.com", time.Hour), ""},
		"a Member does not":                        {sam, page("zoe@example.com", time.Minute), lead},
		"a Member takes back what they just added": {sam, page("Sam@example.com", time.Minute), ""},
		"but not later":                            {sam, page(sam.Email, 11*time.Minute), lead},
		"a Viewer never":                           {vera, page(vera.Email, time.Minute), "unlinking an item"},
		"a Lead leaves a webhook source":           {priya, hook, administrator},
		"an administrator takes a source out":      {admin, hook, ""},
		"a Member takes anything else out":         {sam, asset, ""},
	} {
		t.Run(name, func(t *testing.T) {
			svc, repo, id := setup(t, c.link)
			err := svc.Unlink(ctx, c.who, id, c.link.Kind, c.link.ItemID)
			if c.why == "" {
				require.NoError(t, err)
				assert.Empty(t, repo.links)
				return
			}
			require.ErrorIs(t, err, ErrNotAllowed)
			assert.ErrorContains(t, err, c.why)
			assert.Len(t, repo.links, 1, "it stays")
		})
	}

	svc, repo, id := setup(t, page("zoe@example.com", time.Hour), asset)
	got, err := svc.LinkMany(ctx, sam, id, []LinkItem{{KindKnowledgePage, "kp_1"}, {KindAsset, "logo"}}, true)
	require.NoError(t, err)
	assert.Equal(t, []LinkItem{{KindAsset, "logo"}}, got.Applied)
	require.Len(t, got.Skipped, 1)
	assert.Contains(t, got.Skipped[0].Reason, lead)
	assert.Len(t, repo.links, 1)
}

func TestLinkMany_Refusals(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Bulk"})
	require.NoError(t, err)
	_, err = svc.LinkMany(ctx, priya, p.ID, nil, false)
	assert.ErrorContains(t, err, "names no item")
	many := make([]LinkItem, MaxBulkItems+1)
	_, err = svc.LinkMany(ctx, priya, p.ID, many, false)
	assert.ErrorContains(t, err, fmt.Sprintf("at most %d", MaxBulkItems))
	_, err = svc.LinkMany(ctx, sam, p.ID, []LinkItem{{KindSite, "acme-web"}}, true)
	require.Error(t, err, "someone not on the team changes nothing")
	assert.True(t, strings.Contains(err.Error(), "not") || errors.Is(err, ErrNotFound))
}

func TestReasonOf(t *testing.T) {
	assert.Equal(t, "x", reasonOf(refused("x")))
	assert.Contains(t, reasonOf(notAllowed("only an administrator")), "only an administrator")
	assert.Equal(t, "the change could not be saved; try again", reasonOf(errors.New("boom")))
}
