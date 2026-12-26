//go:build integration

package knowledgepage

// Real-Postgres tests of who reads and changes what belongs to a page, and of
// two people saving one page (#3336, #3337).

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcuration"
	"github.com/txn2/mcp-data-platform/internal/sharedtx"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

func TestUpdate_RealDB_TwoSavers(t *testing.T) {
	store := &postgresStore{db: sharedtx.Over(testdb.New(t))}
	ctx := t.Context()
	require.NoError(t, store.Insert(ctx, Page{ID: "p", Slug: "p", Title: "A page", CreatedBy: "ann@example.com"}))
	first, second := "The first text", "The second text"
	require.NoError(t, store.Update(basedon.With(ctx, "1"), "p", Update{Body: &first, UpdatedBy: "ben@example.com"}))
	err := store.Update(basedon.With(ctx, "1"), "p", Update{Body: &second, UpdatedBy: "ann@example.com"})
	stale := &basedon.StaleError{}
	require.ErrorAs(t, err, &stale)
	page, err := store.Get(ctx, "p")
	require.NoError(t, err)
	assert.Equal(t, first, page.Body)
	require.NoError(t, store.Update(ctx, "p", Update{Body: &second, UpdatedBy: "ann@example.com"}), "a client that sends no version saves as before")
}

// The slug is one for all pages, those that a caller cannot open too.
func TestATakenSlug_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := &postgresStore{db: sharedtx.Over(db)}
	_, err := db.Exec(`INSERT INTO projects (id, name, created_by) VALUES ('pr1', 'Stores', 'ann@example.com')`)
	require.NoError(t, err)
	require.NoError(t, store.Insert(t.Context(), Page{ID: "in", Slug: "returns", Title: "Of the project", ProjectID: "pr1"}))
	SetProjectScope(func(context.Context) ProjectAccess { return ProjectAccess{} })
	t.Cleanup(func() { SetProjectScope(nil) })
	_, err = store.GetBySlug(t.Context(), "returns")
	require.ErrorIs(t, err, ErrNotFound)
	require.ErrorIs(t, store.Insert(t.Context(), Page{ID: "mine", Slug: "returns", Title: "Mine"}), ErrSlugTaken)
	require.NoError(t, store.Insert(t.Context(), Page{ID: "mine", Title: "Mine"}))
	slug := "returns"
	require.ErrorIs(t, store.Update(t.Context(), "mine", Update{Slug: &slug}), ErrSlugTaken)
}

func TestReach_RealDB_VersionsBacklinksAndReferences(t *testing.T) {
	db := testdb.New(t)
	store := &postgresStore{db: sharedtx.Over(db)}
	ctx := t.Context()
	_, err := db.Exec(`INSERT INTO projects (id, name, created_by) VALUES ('pr1', 'Stores', 'ann@example.com')`)
	require.NoError(t, err)
	require.NoError(t, store.Insert(ctx, Page{ID: "all", Slug: "all", Title: "For everybody"}))
	require.NoError(t, store.Insert(ctx, Page{ID: "in", Slug: "in", Title: "Of the project", ProjectID: "pr1"}))
	cites := []EntityRef{{TargetType: RefTargetKnowledgePage, RefPageID: "all"}}
	require.NoError(t, store.AddEntityRefs(ctx, "in", cites))

	who := ProjectAccess{}
	SetProjectScope(func(context.Context) ProjectAccess { return who })
	t.Cleanup(func() { SetProjectScope(nil) })

	_, err = store.GetVersion(ctx, "in", 1)
	require.ErrorIs(t, err, ErrNotFound, "a version of a page is not read by who cannot read the page")
	_, total, err := store.ListVersions(ctx, "in", 10, 0)
	if err == nil {
		assert.Zero(t, total)
	}
	pages, err := store.ListPagesReferencing(ctx, cites[0])
	require.NoError(t, err)
	assert.Empty(t, pages, "its title is not told as a page that refers here")

	who = ProjectAccess{Projects: []string{"pr1"}} // a Viewer
	pages, err = store.ListPagesReferencing(ctx, cites[0])
	require.NoError(t, err)
	assert.Len(t, pages, 1)
	require.ErrorIs(t, store.ReplaceEntityRefs(ctx, "in", nil), ErrProjectReadOnly)
	require.ErrorIs(t, store.AddEntityRefs(ctx, "in", cites), ErrProjectReadOnly)
	who = ProjectAccess{Projects: []string{"pr1"}, Writes: []string{"pr1"}}
	require.NoError(t, store.ReplaceEntityRefs(ctx, "in", nil))
}

// A page that names a term by the key it had before it was renamed still
// counts as a page about it (#3345).
func TestReferencing_RealDB_FormerKey(t *testing.T) {
	db := testdb.New(t)
	store, curation := &postgresStore{db: sharedtx.Over(db)}, catalogcuration.New(db)
	ctx := t.Context()
	term, err := curation.Create(ctx, catalogcuration.Create{Kind: catalog.KindGlossaryTerm, Name: "Sale", By: "ann@example.com"})
	require.NoError(t, err)
	require.NoError(t, store.Insert(ctx, Page{ID: "p", Slug: "p", Title: "How we count"}))
	require.NoError(t, store.AddEntityRefs(ctx, "p", []EntityRef{{TargetType: RefTargetCatalog, EntityURN: "mcp:glossary_term:sale"}}))
	ref, err := catalog.ParseRef(term.Reference)
	require.NoError(t, err)
	name := "Paid sale"
	renamed, err := curation.Edit(ctx, catalogcuration.Edit{Ref: ref, Name: &name, By: "ann@example.com"})
	require.NoError(t, err)
	pages, err := store.ListPagesReferencing(ctx, EntityRef{TargetType: RefTargetCatalog, EntityURN: renamed.Reference})
	require.NoError(t, err)
	assert.Len(t, pages, 1, "%s was mcp:glossary_term:sale", renamed.Reference)
}
