package sitesvc

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// endsDuringPublish is a store whose branch is released or closed between a
// publish's first check and its release being written.
type endsDuringPublish struct{ *memStore }

func (endsDuringPublish) RecordRelease(context.Context, *site.Release, *site.Pointer) error {
	return &site.BranchEndedError{Branch: site.Branch{Original: "shop", Status: site.BranchReleased}}
}

// TestAnEndedBranchTakesNoRelease pins #2893: a branch that was released or
// closed refuses a publish and a patch, writing no object and no release, and
// one that ends while a publish runs refuses it in the same words.
func TestAnEndedBranchTakesNoRelease(t *testing.T) {
	ctx := context.Background()
	svc, store, objects := seeded(t)
	stored, releases := len(objects.keys()), len(store.releases[siteID])
	files := []InputFile{{Path: "index.html", Body: []byte("<h1>Late</h1>")}}

	store.sites[siteID].Branch = &site.Branch{Original: "shop", Status: site.BranchClosed}
	_, err := svc.Publish(ctx, owner, PublishRequest{Site: "marketing", Files: files})
	require.ErrorContains(t, err, "this branch of shop was closed, so it is read-only")
	_, err = svc.PatchFile(ctx, owner, PatchRequest{Ref: homeRef, Edits: edit("$99", "$89")})
	require.ErrorContains(t, err, "so it is read-only")
	require.ErrorContains(t, svc.MayPublish(ctx, owner, "marketing", ""), "so it is read-only")
	assert.Len(t, objects.keys(), stored)
	assert.Len(t, store.releases[siteID], releases)

	store.sites[siteID].Branch.Status = site.BranchOpen
	svc.Store = endsDuringPublish{store}
	_, err = svc.Publish(ctx, owner, PublishRequest{Site: "marketing", Files: files})
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Contains(t, refused.Error(), "this branch was released into shop, so it is read-only")
}
