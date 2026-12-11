package projectwire

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// listed answers a set read from a fixed map and counts the statements,
// failing a set holding the id "broken".
type listed[T any] struct {
	rows  map[string]T
	calls *atomic.Int32
}

func (l listed[T]) pick(ids []string) ([]T, error) {
	l.calls.Add(1)
	if slices.Contains(ids, "broken") {
		return nil, errGone
	}
	out := []T{}
	for _, id := range ids {
		if r, ok := l.rows[id]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

type assetLister struct{ listed[portaldomain.Asset] }

func (l assetLister) List(_ context.Context, f portaldomain.AssetFilter) ([]portaldomain.Asset, int, error) {
	out, err := l.pick(f.IDs)
	return out, len(out), err
}

type collectionLister struct {
	listed[portaldomain.Collection]
}

func (l collectionLister) List(_ context.Context, f portaldomain.CollectionFilter) ([]portaldomain.Collection, int, error) {
	out, err := l.pick(f.IDs)
	return out, len(out), err
}

type resourceSet struct{ listed[*resource.Resource] }

func (l resourceSet) GetByIDs(_ context.Context, ids []string) (map[string]*resource.Resource, error) {
	rows, err := l.pick(ids)
	out := map[string]*resource.Resource{}
	for _, r := range rows {
		out[r.ID] = r
	}
	return out, err
}

type scriptSet struct{ listed[script.Script] }

func (l scriptSet) List(_ context.Context, f script.ListFilter) ([]script.Script, error) {
	return l.pick(f.IDs)
}

func batchResolver(calls *atomic.Int32) *items {
	gone := time.Now()
	return &items{
		checker: viewers{priya + "/a1": true, priya + "/c1": true},
		batch: batchReads{
			assets: assetLister{listed[portaldomain.Asset]{calls: calls, rows: map[string]portaldomain.Asset{
				"a1": {ID: "a1", Name: "Q3 report", OwnerEmail: omar},
				"a2": {ID: "a2", Name: "Not shared", OwnerEmail: omar},
				"a3": {ID: "a3", Name: "In the trash", OwnerEmail: omar, DeletedAt: &gone},
			}}},
			collections: collectionLister{listed[portaldomain.Collection]{calls: calls, rows: map[string]portaldomain.Collection{
				"c1": {ID: "c1", Name: "Launch", OwnerEmail: omar},
				"c2": {ID: "c2", Name: "Deleted", OwnerEmail: omar, DeletedAt: &gone},
			}}},
			resources: resourceSet{listed[*resource.Resource]{calls: calls, rows: map[string]*resource.Resource{
				"r1": {ID: "r1", Scope: resource.ScopeGlobal, Filename: "plan.pdf", Path: "plans"},
				"r2": {ID: "r2", Scope: resource.ScopeUser, ScopeID: "someone-else", Filename: "private.txt"},
			}}},
		},
		scriptList: scriptSet{listed[script.Script]{calls: calls, rows: map[string]script.Script{
			"s1": {ID: "s1", Name: "nightly", DisplayName: "Nightly load"},
		}}},
	}
}

// TestResolve_BatchedKindsReadOnceAndJudgeEachItem is #3000's equivalence
// at the resolver: each kind whose store reads a set reads it in one
// statement, and each item is judged as it is one at a time: a deleted
// asset or collection, which the portal reads as gone, and one the reader
// may not open are left out.
func TestResolve_BatchedKindsReadOnceAndJudgeEachItem(t *testing.T) {
	ctx := context.Background()
	member := project.Actor{Email: priya}
	for _, c := range []struct {
		kind  string
		ids   []string
		actor project.Actor
		want  []string
	}{
		{project.KindAsset, []string{"a1", "a2", "a3", "a9"}, member, []string{"a1"}},
		{project.KindAsset, []string{"a1", "a2", "a3"}, project.Actor{Admin: true}, []string{"a1", "a2"}},
		{project.KindCollection, []string{"c1", "c2"}, member, []string{"c1"}},
		{project.KindResource, []string{"r1", "r2", "r9"}, member, []string{"r1"}},
		{project.KindAutomation, []string{"s1", "s9"}, member, []string{"s1"}},
	} {
		var calls atomic.Int32
		got, err := batchResolver(&calls).Resolve(ctx, c.actor, c.kind, c.ids)
		require.NoError(t, err)
		assert.ElementsMatch(t, c.want, keys(got), "%s for %v", c.kind, c.actor.Admin)
		assert.Equal(t, int32(1), calls.Load(), "%s reads its set in one statement", c.kind)
		for id, it := range got {
			assert.Equal(t, c.kind, it.Kind)
			assert.Equal(t, id, it.ID)
			assert.NotNil(t, it.Facts)
		}
	}
	var calls atomic.Int32
	got, err := batchResolver(&calls).Resolve(ctx, member, project.KindAutomation, []string{"s1"})
	require.NoError(t, err)
	assert.Equal(t, "Nightly load", got["s1"].Name)
	assert.Equal(t, "/portal/automations/s1", got["s1"].Path)
}

// TestResolve_ASetThatFailsResolvesToNothing, as one item that fails to
// read does; a larger set reads in chunks of the most a list answers.
func TestResolve_ASetThatFailsResolvesToNothing(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{project.KindAsset, project.KindCollection, project.KindResource, project.KindAutomation} {
		var calls atomic.Int32
		got, err := batchResolver(&calls).Resolve(ctx, project.Actor{Admin: true}, kind, []string{"broken"})
		require.NoError(t, err)
		assert.Empty(t, got, kind)
	}
	ids := make([]string, batchSize*2+1)
	for n := range ids {
		ids[n] = fmt.Sprintf("x%d", n)
	}
	ids[0] = "a1"
	var calls atomic.Int32
	got, err := batchResolver(&calls).Resolve(ctx, project.Actor{Admin: true}, project.KindAsset, ids)
	require.NoError(t, err)
	assert.Equal(t, []string{"a1"}, keys(got))
	assert.Equal(t, int32(3), calls.Load(), "%d ids read in three sets", len(ids))
	assert.Len(t, chunks(nil), 0)
}

// TestResolve_AKindWithoutASetStoreReadsEachItem: the one-at-a-time path
// answers the same as before for a kind no set store reads.
func TestResolve_AKindWithoutASetStoreReadsEachItem(t *testing.T) {
	it := resolver()
	got, err := it.Resolve(context.Background(), project.Actor{Email: priya}, project.KindAutomation, []string{"s1", "s2", "missing"})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"s1", "s2"}, keys(got))
	assert.Equal(t, "Nightly load", got["s1"].Name)
}

// countingLister counts how often the connection list is built.
type countingLister struct {
	conns []connreach.Connection
	calls atomic.Int32
}

func (l *countingLister) ForPersona(context.Context, string, bool) []connreach.Connection {
	l.calls.Add(1)
	return l.conns
}

// TestReach_ListedOncePerRead: every connection a read of a project looks
// up shares one list per reader (#3000); another reader, and another read,
// list their own.
func TestReach_ListedOncePerRead(t *testing.T) {
	l := &countingLister{conns: []connreach.Connection{{Name: "warehouse", Kind: "trino"}, {Name: "crm", Kind: "postgres"}}}
	it := &items{conns: l}
	ctx := project.WithReadMemo(context.Background())
	member := project.Actor{Email: priya, Personas: []string{"analyst"}}
	got, err := it.Resolve(ctx, member, project.KindConnection, []string{"trino/warehouse", "crm", "postgres/crm", "nope"})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"trino/warehouse", "crm", "postgres/crm"}, keys(got))
	assert.Len(t, it.connections(ctx, member), 2)
	assert.Equal(t, int32(1), l.calls.Load(), "one list for every lookup of one reader")

	_ = it.reach(ctx, project.Actor{Email: omar, Personas: []string{"sales"}})
	_ = it.reach(ctx, project.Actor{Admin: true})
	_ = it.reach(ctx, project.Actor{Admin: true, Personas: []string{"analyst"}})
	assert.Equal(t, int32(3), l.calls.Load(), "another persona lists its own; unrestricted is one list")

	_ = it.reach(project.WithReadMemo(context.Background()), member)
	assert.Equal(t, int32(4), l.calls.Load(), "another read lists afresh")
}

func keys(m map[string]project.Item) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
