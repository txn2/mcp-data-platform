package catalogsemantic

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

var retiredAt = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

// fakeCopies follows archived to the warehouse's entry, and withholds it when
// reach does not allow that.
type fakeCopies struct {
	store *fakeReader
	// follows maps a retired reference to its live one, "" for none.
	follows map[string]string
}

func (f fakeCopies) Current(ctx context.Context, ref catalog.Ref, reach func(string) bool) (*catalog.Dataset, *semantic.RetiredCopy, error) {
	d, err := f.store.GetDataset(ctx, ref)
	if err != nil {
		return nil, nil, err
	}
	live, retired := f.follows[ref.String()]
	if !retired {
		return d, nil, nil
	}
	rc := &semantic.RetiredCopy{Reference: ref.String(), RetiredAt: retiredAt, Note: "retired"}
	switch {
	case live == "":
		return d, rc, nil
	case !reach(live):
		rc.Withheld = true
		return &catalog.Dataset{Reference: d.Reference, Name: d.Name, Columns: []catalog.Column{{Name: "email", Aspects: catalog.Aspects{Tags: []string{"PII"}}}}}, rc, nil
	}
	rc.LiveReference = live
	return f.store.datasets[live], rc, nil
}

func retiredProvider(reach Reach, opts ...Option) (*Provider, *fakeReader) {
	store := fixture()
	store.hops = []catalog.Hop{{Source: "mcp:dataset:(trino,warehouse,a.b.c)", Target: archived.String(), Depth: 1}}
	copies := fakeCopies{store: store, follows: map[string]string{archived.String(): ordersRef.String()}}
	return New(store, nil, append(opts, WithCopies(copies, reach))...), store
}

func anyReach(context.Context, string) bool { return true }

func noReach(context.Context, string) bool { return false }

func TestARetiredEntryIsAnsweredByTheLiveOne(t *testing.T) {
	p, _ := retiredProvider(anyReach)
	ctx := withConnection("archive")
	tc, err := p.GetTableContext(ctx, orders)
	require.NoError(t, err)
	assert.Equal(t, ordersRef.String(), tc.URN)
	assert.Equal(t, "Storefront orders.", tc.Description)
	require.NotNil(t, tc.RetiredCopy)
	assert.Equal(t, archived.String(), tc.RetiredCopy.Reference)
	assert.Equal(t, ordersRef.String(), tc.RetiredCopy.LiveReference)

	cols, err := p.GetColumnsContext(ctx, orders)
	require.NoError(t, err)
	assert.Equal(t, "who", cols["email"].Description)

	n, err := p.GetCuratedQueryCount(ctx, archived.String())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}

func TestARetiredEntryWithAnUnreachableLiveOneServesNoCuration(t *testing.T) {
	p, store := retiredProvider(noReach, WithInheritance(nil))
	ctx := withConnection("archive")
	tc, err := p.GetTableContext(ctx, orders)
	require.NoError(t, err)
	assert.True(t, tc.RetiredCopy.Withheld)
	cols, err := p.GetColumnsContext(ctx, orders)
	require.NoError(t, err)
	lineage, err := p.GetLineage(ctx, orders, semantic.LineageUpstream, 2)
	require.NoError(t, err)
	assert.Empty(t, lineage.Entities)
	raw, err := json.Marshal([]any{tc, cols, lineage})
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "warehouse")
	assert.NotContains(t, string(raw), "Storefront")
	assert.NotContains(t, string(raw), "archived copy")
	assert.True(t, cols["email"].IsPII, "a consent check still sees the mark")
	assert.Zero(t, store.lineageAsks, "nothing is inherited into a withheld entry")
}

func TestARetiredSourceLendsItsLiveEntrysText(t *testing.T) {
	store := inheritFixture()
	// The nearer source is retired; its live entry is on another connection.
	live := catalog.DatasetRef("trino", "reporting", "pg", "crm", "customers")
	store.datasets[live.String()] = &catalog.Dataset{Reference: live.String(), Columns: []catalog.Column{
		{Name: "email", Aspects: catalog.Aspects{Description: "The corrected address."}},
	}}
	copies := fakeCopies{store: store, follows: map[string]string{sourceRef.String(): live.String()}}

	p := New(store, atSearch, WithInheritance(nil), WithCopies(copies, anyReach))
	cols, err := p.GetColumnsContext(withConnection("Search"), mirror)
	require.NoError(t, err)
	assert.Equal(t, "The corrected address.", cols["email"].Description)
	assert.Equal(t, live.String(), cols["email"].InheritedFrom.SourceURN)

	// Out of reach, the retired source lends nothing and the next one does.
	p = New(store, atSearch, WithInheritance(nil), WithCopies(copies, noReach))
	cols, err = p.GetColumnsContext(withConnection("Search"), mirror)
	require.NoError(t, err)
	assert.Equal(t, originRef.String(), cols["email"].InheritedFrom.SourceURN)
	assert.Empty(t, cols["region"].GlossaryTerms, "only the retired source had terms for it")

	// With no live entry anywhere, the retired source lends as before.
	copies.follows[sourceRef.String()] = ""
	p = New(store, atSearch, WithInheritance(nil), WithCopies(copies, anyReach))
	cols, err = p.GetColumnsContext(withConnection("Search"), mirror)
	require.NoError(t, err)
	assert.Equal(t, sourceRef.String(), cols["email"].InheritedFrom.SourceURN)
}

func TestATableIsNotItsOwnSource(t *testing.T) {
	store := inheritFixture()
	copies := fakeCopies{store: store, follows: map[string]string{sourceRef.String(): mirrorRef.String()}}
	p := New(store, atSearch, WithInheritance(nil), WithCopies(copies, anyReach))
	cols, err := p.GetColumnsContext(withConnection("Search"), mirror)
	require.NoError(t, err)
	assert.Equal(t, originRef.String(), cols["email"].InheritedFrom.SourceURN)
}
