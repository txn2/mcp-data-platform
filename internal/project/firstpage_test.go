package project

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// TestFirstPage_IsNamedAfterTheProject is #3590: the title of the first page
// follows the project's name until a person gives the page one of their own.
func TestFirstPage_IsNamedAfterTheProject(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	rename := func(ctx context.Context, id, name string) {
		t.Helper()
		_, err := svc.Update(ctx, priya, id, Patch{Name: &name})
		require.NoError(t, err)
	}
	first := func(id string) *Page {
		t.Helper()
		page, err := svc.ReadPage(ctx, priya, id, "")
		require.NoError(t, err)
		return page
	}

	p, err := svc.Create(ctx, priya, CreateInput{Name: "Harbor Street"})
	require.NoError(t, err)
	twin, err := svc.Create(ctx, priya, CreateInput{Name: "Harbor Street"})
	require.NoError(t, err)
	assert.Equal(t, "About Harbor Street", first(p.ID).Title)
	assert.Equal(t, "About Harbor Street", first(twin.ID).Title, "two projects may have one name")

	body := first(p.ID).Body
	rename(basedon.With(ctx, "the project's version, not the page's"), p.ID, "Pier 4")
	assert.Equal(t, "About Pier 4", first(p.ID).Title)
	assert.Equal(t, body, first(p.ID).Body, "the text stays")
	assert.Equal(t, "About Harbor Street", first(twin.ID).Title, "the other project's page stays")

	version := first(p.ID).Version
	purpose := "The new store."
	_, err = svc.Update(ctx, priya, p.ID, Patch{Description: &purpose})
	require.NoError(t, err)
	assert.Equal(t, version, first(p.ID).Version, "a change of something else saves no version")

	retitle(t, svc, first(p.ID), "Start here")
	rename(ctx, p.ID, "Pier 5")
	assert.Equal(t, "Start here", first(p.ID).Title, "a title a person gave is kept")

	retitle(t, svc, first(twin.ID), oldFirstTitle)
	rename(ctx, twin.ID, "Pier 6")
	assert.Equal(t, "About Pier 6", first(twin.ID).Title, "one an older replica made follows too")
}

// TestFirstPage_ARenameHoldsWhateverThePageDoes: a page saved meanwhile is
// titled against its new version, and one that cannot be written leaves the
// project renamed.
func TestFirstPage_ARenameHoldsWhateverThePageDoes(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		fails []error
		title string
	}{
		{"saved meanwhile", []error{ErrPageMoved}, "About Pier 4"},
		{"not written", []error{errors.New("no connection")}, "About Harbor Street"},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, _, _ := fixture()
			p, err := svc.Create(ctx, priya, CreateInput{Name: "Harbor Street"})
			require.NoError(t, err)
			svc.Pages = &flakyPages{Pages: svc.Pages, fails: c.fails}
			name := "Pier 4"
			got, err := svc.Update(ctx, priya, p.ID, Patch{Name: &name})
			require.NoError(t, err)
			assert.Equal(t, "Pier 4", got.Name)
			page, err := svc.ReadPage(ctx, priya, p.ID, "")
			require.NoError(t, err)
			assert.Equal(t, c.title, page.Title)
		})
	}
}

func retitle(t *testing.T, svc *Service, page *Page, title string) {
	t.Helper()
	require.NoError(t, svc.Pages.Update(context.Background(), "", PageWrite{PageID: page.ID, Title: &title, Base: page.Version, By: priya.Email}))
}

// flakyPages fails its first updates, one for each error.
type flakyPages struct {
	Pages
	fails []error
}

func (f *flakyPages) Update(ctx context.Context, project string, edit PageWrite) error {
	if len(f.fails) > 0 {
		err := f.fails[0]
		f.fails = f.fails[1:]
		return err
	}
	return f.Pages.Update(ctx, project, edit)
}
