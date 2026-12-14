package knowledge

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/catalogfake"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// followTo answers for a retired dataset with live, or a withheld copy when
// reach does not allow it.
type followTo struct {
	cat  *catalogfake.Store
	live catalog.Ref
	err  error
}

func (f followTo) Current(ctx context.Context, ref catalog.Ref, reach func(string) bool) (*catalog.Dataset, *semantic.RetiredCopy, error) {
	if f.err != nil {
		return nil, nil, f.err
	}
	d, err := f.cat.GetDataset(ctx, ref.Dataset())
	if err != nil || d.RemovedAt == nil {
		return d, nil, err //nolint:wrapcheck // the fake returns what the store does
	}
	rc := &semantic.RetiredCopy{Reference: d.Reference, RetiredAt: *d.RemovedAt, Note: "This copy was retired."}
	if f.live.Kind == "" {
		return d, rc, nil
	}
	if !reach(f.live.String()) {
		rc.Withheld = true
		return d, rc, nil
	}
	rc.LiveReference = f.live.String()
	d, err = f.cat.GetDataset(ctx, f.live)
	return d, rc, err //nolint:wrapcheck // as above
}

// retiredFixture is a toolkit whose test dataset is retired, and the live
// entry of the same table.
type retiredFixture struct {
	tk      *Toolkit
	cat     *catalogfake.Store
	csStore *spyChangesetStore
	live    catalog.Ref
}

func retiredToolkit(t *testing.T) retiredFixture {
	t.Helper()
	cat := testCatalog()
	live := cat.AddDataset("warehouse", "test.table", "amount")
	require.NoError(t, cat.MarkDatasetRemoved(context.Background(), testDataset))
	csStore := &spyChangesetStore{}
	tk := newApplyToolkit(t, &fullSpyStore{}, csStore, cat)
	tk.SetCatalogCopies(followTo{cat: cat, live: live})
	return retiredFixture{tk: tk, cat: cat, csStore: csStore, live: live}
}

func TestApplyToARetiredEntryWritesTheLiveOne(t *testing.T) {
	f := retiredToolkit(t)
	tk, cat, csStore, live := f.tk, f.cat, f.csStore, f.live
	out, cs := applyOK(t, tk, csStore, ApplyChange{ChangeType: "update_description", Detail: "Corrected."})
	assert.Equal(t, "Corrected.", cat.Aspects(live).Description)
	assert.Empty(t, cat.Aspects(testDataset).Description, "the retired entry is not written")
	assert.Equal(t, live.String(), cs.TargetURN)
	assert.Equal(t, live.String(), out["entity_urn"])
	assert.Contains(t, out["message"], "written to the table's live entry, "+live.String())
	assert.NotNil(t, out["retired_copy"])

	// A rollback that names the entity as the apply did still finds it.
	res, _, err := tk.handleApplyKnowledge(ctxWithUser("u", "s", "admin"), nil, applyKnowledgeInput{
		Action: "rollback", ChangesetID: cs.ID, EntityURN: testEntityURN,
	})
	require.NoError(t, err)
	require.False(t, res.IsError, resultText(res))
	assert.Empty(t, cat.Aspects(live).Description)
}

func TestApplyToARetiredColumnWritesTheLiveOne(t *testing.T) {
	f := retiredToolkit(t)
	tk, cat, live := f.tk, f.cat, f.live
	res, _, err := tk.handleApplyKnowledge(ctxWithUser("u", "s", "admin"), nil, applyKnowledgeInput{
		Action: "apply", EntityURN: catalog.ColumnRef(testDataset, "amount").String(),
		Changes: []ApplyChange{{ChangeType: "update_description", Detail: "In USD."}},
	})
	require.NoError(t, err)
	require.False(t, res.IsError, resultText(res))
	assert.Equal(t, "In USD.", cat.Aspects(catalog.ColumnRef(live, "amount")).Description)
}

func TestApplyToARetiredEntryWhoseLiveOneIsOutOfReachIsRefused(t *testing.T) {
	f := retiredToolkit(t)
	tk, cat, csStore, live := f.tk, f.cat, f.csStore, f.live
	tk.SetCatalogReach(func(_ context.Context, reference string) bool { return !strings.Contains(reference, "warehouse") })
	res, _, err := tk.handleApplyKnowledge(ctxWithUser("u", "s", "analyst"), nil, applyKnowledgeInput{
		Action: "apply", EntityURN: testEntityURN, Changes: []ApplyChange{{ChangeType: "add_tag", Detail: "x"}},
	})
	require.NoError(t, err)
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), "Nothing was written")
	assert.NotContains(t, resultText(res), "warehouse")
	assert.Empty(t, cat.Aspects(testDataset).Tags)
	assert.Empty(t, cat.Aspects(live).Tags)
	assert.Empty(t, csStore.Changesets)
	assert.Nil(t, tk.currentMetadata(context.Background(), testEntityURN), "a review shows neither entry's curation")
}

func TestApplyToTheOnlyEntrySaysItIsRetired(t *testing.T) {
	f := retiredToolkit(t)
	tk, cat, csStore := f.tk, f.cat, f.csStore
	tk.SetCatalogCopies(followTo{cat: cat})
	out, cs := applyOK(t, tk, csStore, ApplyChange{ChangeType: "update_description", Detail: "Kept."})
	assert.Equal(t, testEntityURN, cs.TargetURN)
	assert.Contains(t, out["message"], "This copy was retired.")
	assert.Equal(t, "Kept.", cat.Aspects(testDataset).Description)
}

func TestApplyReportsAFailedLookup(t *testing.T) {
	f := retiredToolkit(t)
	tk, cat, csStore := f.tk, f.cat, f.csStore
	tk.SetCatalogCopies(followTo{cat: cat, err: errors.New("db down")})
	res, _, err := tk.handleApplyKnowledge(ctxWithUser("u", "s", "admin"), nil, applyKnowledgeInput{
		Action: "apply", EntityURN: testEntityURN, Changes: []ApplyChange{{ChangeType: "add_tag", Detail: "x"}},
	})
	require.NoError(t, err)
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), "db down")
	assert.Empty(t, csStore.Changesets)
	assert.False(t, tk.isTarget(context.Background(), "mcp:dataset:(trino,warehouse,a.b.c)", "not a reference"))
}
