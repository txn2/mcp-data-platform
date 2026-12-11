package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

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
	assert.Equal(t, "could not be saved: boom", reasonOf(errors.New("boom")))
}
