package project

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestArrangePages is #3145 at the service: a lead sets the order of the
// linked pages and pins one for every member; the order keeps only linked
// pages, each once; the pinned page is a linked one; a member is refused.
func TestArrangePages(t *testing.T) {
	ctx := context.Background()
	svc, repo, rec := fixture()
	p, err := svc.Create(ctx, priya, CreateInput{Name: "P"})
	require.NoError(t, err)
	assert.Equal(t, []string{}, p.PageOrder, "a new project has no order")
	for _, id := range []string{"kp_a", "kp_b", "kp_c"} {
		require.NoError(t, repo.AddLink(ctx, Link{ProjectID: p.ID, Kind: KindKnowledgePage, ItemID: id}))
	}
	require.NoError(t, repo.AddLink(ctx, Link{ProjectID: p.ID, Kind: KindSite, ItemID: "acme-web"}))

	got, err := svc.ArrangePages(ctx, priya, p.ID, PageArrangement{Order: []string{"kp_c", "kp_x", "kp_a", "kp_c", "acme-web"}, Pinned: "kp_b"})
	require.NoError(t, err)
	assert.Equal(t, []string{"kp_c", "kp_a"}, got.PageOrder)
	assert.Equal(t, "kp_b", got.PinnedPage)
	assert.Equal(t, "arrange_pages", (*rec)[len(*rec)-1].action)
	read, err := svc.Get(ctx, priya, p.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"kp_c", "kp_a"}, read.PageOrder)
	assert.Equal(t, "kp_b", read.PinnedPage)

	got, err = svc.ArrangePages(ctx, priya, p.ID, PageArrangement{})
	require.NoError(t, err)
	assert.Equal(t, []string{}, got.PageOrder, "an empty order lists by title")
	assert.Empty(t, got.PinnedPage)

	for _, pin := range []string{"kp_elsewhere", p.BriefPageID} {
		_, err = svc.ArrangePages(ctx, priya, p.ID, PageArrangement{Pinned: pin})
		require.ErrorContains(t, err, "pinned page is one linked", pin)
	}
	big := make([]string, MaxPageOrder+1)
	_, err = svc.ArrangePages(ctx, priya, p.ID, PageArrangement{Order: big})
	require.ErrorContains(t, err, "at most 500")

	_, err = svc.SetMember(ctx, priya, p.ID, MemberInput{Email: "sam@example.com", Role: RoleMember}, nil)
	require.NoError(t, err)
	_, err = svc.ArrangePages(ctx, sam, p.ID, PageArrangement{Pinned: "kp_a"})
	require.Error(t, err, "a member does not arrange the list")
	_, err = svc.ArrangePages(ctx, Actor{Email: "nobody@example.com"}, p.ID, PageArrangement{})
	require.ErrorIs(t, err, ErrNotFound)
}
