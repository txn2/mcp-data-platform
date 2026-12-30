package projectwire

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// A project's links of one kind are read in one statement per batchSize ids
// where the kind's store reads a set (#3000), and the kinds read one item at
// a time read perItemReads at once. batchSize is the most a portal list
// answers.
const (
	batchSize    = portaldomain.MaxLimit
	perItemReads = 8
)

// batchReads are the stores that read a set of ids in one statement. Each
// is nil where the deployment lacks the store, and its kind is then read one
// item at a time, or not at all.
type batchReads struct {
	assets interface {
		List(ctx context.Context, f portaldomain.AssetFilter) ([]portaldomain.Asset, int, error)
	}
	collections interface {
		List(ctx context.Context, f portaldomain.CollectionFilter) ([]portaldomain.Collection, int, error)
	}
	resources interface {
		GetByIDs(ctx context.Context, ids []string) (map[string]*resource.Resource, error)
	}
}

// Resolve answers the items of one kind the actor may open, each by the
// same rule one would be: a kind whose store reads a set reads it in one
// statement and judges each item in turn, and every other kind reads its
// items a few at a time.
func (i *items) Resolve(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	got, batched := i.resolveBatch(ctx, actor, kind, ids)
	if !batched {
		got = i.resolveEach(ctx, actor, kind, ids)
	}
	out := make(map[string]project.Item, len(got))
	for id, it := range got {
		it.Kind, it.ID = kind, id
		if it.Facts == nil {
			it.Facts = map[string]any{}
		}
		out[id] = it
	}
	return out, nil
}

// resolveEach reads a kind's items perItemReads at a time.
func (i *items) resolveEach(ctx context.Context, actor project.Actor, kind string, ids []string) map[string]project.Item {
	out := map[string]project.Item{}
	judge(out, len(ids), func(n int) (string, project.Item, bool) {
		it, ok := i.one(ctx, actor, kind, ids[n])
		return ids[n], it, ok
	})
	return out
}

// resolveBatch reads a kind whose store reads a set, reporting false for a
// kind read one item at a time. A set that fails to read resolves to
// nothing, as one item that fails to read does.
func (i *items) resolveBatch(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string]project.Item, bool) {
	out := map[string]project.Item{}
	switch {
	case kind == project.KindAsset && i.batch.assets != nil:
		i.assetSet(ctx, actor, ids, out)
	case kind == project.KindCollection && i.batch.collections != nil:
		i.collectionSet(ctx, actor, ids, out)
	case kind == project.KindResource && i.batch.resources != nil:
		i.resourceSet(ctx, actor, ids, out)
	case kind == project.KindAutomation && i.scriptList != nil:
		i.automationSet(ctx, ids, out)
	default:
		return nil, false
	}
	return out, true
}

// assetSet adds the assets of ids the actor may open, batchSize a statement.
func (i *items) assetSet(ctx context.Context, actor project.Actor, ids []string, out map[string]project.Item) {
	for _, chunk := range chunks(ids) {
		list, _, err := i.batch.assets.List(ctx, portaldomain.AssetFilter{IDs: chunk, Limit: len(chunk)})
		if err != nil {
			continue
		}
		judge(out, len(list), func(n int) (string, project.Item, bool) {
			it, ok := i.assetItem(ctx, actor, &list[n])
			return list[n].ID, it, ok
		})
	}
}

// collectionSet adds the collections of ids the actor may open, batchSize
// a statement.
func (i *items) collectionSet(ctx context.Context, actor project.Actor, ids []string, out map[string]project.Item) {
	for _, chunk := range chunks(ids) {
		list, _, err := i.batch.collections.List(ctx, portaldomain.CollectionFilter{IDs: chunk, Limit: len(chunk)})
		if err != nil {
			continue
		}
		judge(out, len(list), func(n int) (string, project.Item, bool) {
			it, ok := i.collectionItem(ctx, actor, &list[n])
			return list[n].ID, it, ok
		})
	}
}

// resourceSet adds the Resources files of ids the actor may open, in one
// statement.
func (i *items) resourceSet(ctx context.Context, actor project.Actor, ids []string, out map[string]project.Item) {
	got, err := i.batch.resources.GetByIDs(ctx, ids)
	if err != nil {
		return
	}
	for id, r := range got {
		if it, ok := resourceItem(actor, r); ok {
			out[id] = it
		}
	}
}

// automationSet adds the automations of ids, batchSize a statement: a
// script's definition is readable by everyone signed in.
func (i *items) automationSet(ctx context.Context, ids []string, out map[string]project.Item) {
	for _, chunk := range chunks(ids) {
		list, err := i.scriptList.List(ctx, script.ListFilter{IDs: chunk, Limit: len(chunk)})
		if err != nil {
			continue
		}
		for n := range list {
			out[list[n].ID] = automationItem(&list[n])
		}
	}
}

// judge adds to out each of n items one may open, judging perItemReads at
// once: an item's check reads its shares.
func judge[T any](out map[string]T, n int, one func(n int) (string, T, bool)) {
	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(perItemReads)
	for k := range n {
		g.Go(func() error {
			if id, it, ok := one(k); ok {
				mu.Lock()
				out[id] = it
				mu.Unlock()
			}
			return nil
		})
	}
	_ = g.Wait() // each check reports through ok, never an error
}

// chunks splits ids into sets of at most batchSize.
func chunks(ids []string) [][]string {
	var out [][]string
	for len(ids) > batchSize {
		out = append(out, ids[:batchSize])
		ids = ids[batchSize:]
	}
	if len(ids) > 0 {
		out = append(out, ids)
	}
	return out
}

// reach is the connections actor's personas reach, listed once per read
// of a project (#3000): every linked connection, every connection the work
// uses and every table's connection is looked up in it.
func (i *items) reach(ctx context.Context, actor project.Actor) []connreach.Connection {
	persona := strings.Join(actor.Personas, personaname.Separator)
	return project.Remember(ctx, reachKey(persona, actor.Admin), func() []connreach.Connection {
		return i.conns.ForPersona(ctx, persona, actor.Admin)
	})
}

// reachKey names one list of connections: every connection when
// unrestricted, which ignores the persona, and a persona's otherwise.
func reachKey(persona string, unrestricted bool) string {
	if unrestricted {
		return "connections\x00*"
	}
	return "connections\x00" + strconv.Quote(persona)
}

// connectionVisible reports whether actor reaches the connection with a name.
func (i *items) connectionVisible(ctx context.Context, actor project.Actor, name string) bool {
	return slices.ContainsFunc(i.reach(ctx, actor), func(c connreach.Connection) bool { return c.Name == name })
}
