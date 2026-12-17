package project

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// TestUpdatePage is #3128 at the service: the brief by default, a page by id
// with anchored edits, the refusals, and a save that lands between the read
// and the write.
func TestUpdatePage(t *testing.T) {
	ctx := context.Background()
	svc, _, rec := fixture()
	p, _ := svc.Create(ctx, priya, CreateInput{Name: "P"})

	brief, err := svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{Body: "## Goal\n\nBook rooms."})
	require.NoError(t, err)
	assert.Equal(t, p.BriefPageID, brief.ID)
	assert.Equal(t, 2, brief.Version)
	assert.Equal(t, "update_page", (*rec)[len(*rec)-1].action)

	edited, err := svc.UpdatePage(ctx, priya, p.ID, brief.ID, PageEdit{BaseVersion: 2, Edits: []textpatch.Edit{{Find: "rooms", Replace: "desks"}}})
	require.NoError(t, err)
	assert.Equal(t, "## Goal\n\nBook desks.", edited.Body)

	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{BaseVersion: 2, Body: "old"})
	require.ErrorContains(t, err, "base_version 2 is not the page's current version 3")
	_, err = svc.UpdatePage(ctx, sam, p.ID, "", PageEdit{Body: "x"})
	require.ErrorIs(t, err, ErrNotFound)
	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{})
	require.ErrorContains(t, err, "needs body")
	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{Body: "x", Edits: []textpatch.Edit{{Find: "a"}}})
	require.ErrorContains(t, err, "not both")
	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{Body: strings.Repeat("x", MaxPageBody+1)})
	require.ErrorContains(t, err, "at most")
	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{Edits: []textpatch.Edit{{Find: "absent", Replace: "x"}}})
	require.ErrorContains(t, err, "edit 0")
	_, err = svc.UpdatePage(ctx, priya, p.ID, "kp_other", PageEdit{Body: "x"})
	require.ErrorContains(t, err, `has no page "kp_other"`)

	store := svc.Pages
	svc.Pages = movedPages{store}
	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{Body: "raced"})
	require.ErrorContains(t, err, "saved by someone else")
	svc.Pages = failingPages{store}
	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{Body: "x"})
	require.ErrorIs(t, err, errPages)
	svc.Pages = brokenWrites{store}
	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{Body: "x"})
	require.ErrorIs(t, err, errPages)
	svc.Pages = nil
	_, err = svc.UpdatePage(ctx, priya, p.ID, "", PageEdit{Body: "x"})
	require.ErrorContains(t, err, "no knowledge pages")
}

// movedPages answers every write as one made against a version saved since.
type movedPages struct{ Pages }

func (movedPages) Update(context.Context, string, PageWrite) error {
	return ErrPageMoved
}

// brokenWrites fails every write.
type brokenWrites struct{ Pages }

func (brokenWrites) Update(context.Context, string, PageWrite) error {
	return errPages
}
