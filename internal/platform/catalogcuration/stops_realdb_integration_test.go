//go:build integration

package catalogcuration

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

func (w world) make(t *testing.T, in Create) catalog.Ref {
	t.Helper()
	in.By = dana
	d, err := w.Create(w.ctx, in)
	require.NoError(t, err)
	ref, err := catalog.ParseRef(d.Reference)
	require.NoError(t, err)
	return ref
}

// TestAChangeOfTheCatalogIsWholeOrNotThere_RealDB: at whichever statement the
// database fails, a change says so and keeps nothing: no name without its
// history, no tag gone from one table and not from the next.
func TestAChangeOfTheCatalogIsWholeOrNotThere_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	w := newWorldOn(t, db)
	stopping, stops := testdb.Stopping(t, dsn)
	s := New(stopping)
	state := func() string {
		var out string
		require.NoError(t, db.QueryRow(`SELECT string_agg(v, E'\n' ORDER BY v) FROM (
			SELECT x::text FROM catalog_entities x UNION ALL SELECT x::text FROM catalog_aspects x UNION ALL SELECT x::text FROM catalog_aspect_history x
			UNION ALL SELECT x::text FROM catalog_definition_changes x UNION ALL SELECT x::text FROM catalog_former_keys x
			UNION ALL SELECT x::text FROM catalog_product_members x) all_of_it(v)`).Scan(&out))
		return out
	}
	w.write(t, sales, catalog.AspectTags, `["vip","loose"]`)
	w.write(t, stores, catalog.AspectTags, `["vip"]`)
	finance := w.make(t, Create{Kind: catalog.KindGlossaryNode, Name: "Finance"})
	inner := w.make(t, Create{Kind: catalog.KindGlossaryNode, Name: "Sales", Parent: finance.String()})
	term := w.make(t, Create{Kind: catalog.KindGlossaryTerm, Name: "Return", Parent: inner.String(), Description: "Goods brought back."})
	domain := w.make(t, Create{Kind: catalog.KindDomain, Name: "Shops"})
	product := w.make(t, Create{Kind: catalog.KindDataProduct, Name: "Daily sales"})
	both := []string{sales.String(), stores.String()}

	var merged *Merged
	var snap *Snapshot
	keep := func(_ context.Context, now *Snapshot) error { snap = now; return nil }
	edit := func(in Edit) func() error {
		in.By = dana
		return func() error { _, err := s.Edit(w.ctx, in); return err }
	}
	put := func(ref catalog.Ref, on bool) func() error {
		return func() error { _, err := s.Put(w.ctx, ref, both, on, dana); return err }
	}
	remove := func(ref catalog.Ref) func() error {
		return func() error { return s.Delete(w.ctx, ref, member, dana, keep) }
	}
	restore := func() error { return s.Restore(w.ctx, snap, member, dana) }
	for _, c := range []struct {
		name   string
		change func() error
	}{
		{"add a term", func() error {
			_, err := s.Create(w.ctx, Create{Kind: catalog.KindGlossaryTerm, Name: "Refund", Parent: inner.String(), Description: "Money back.", By: dana})
			return err
		}},
		{"rename a tag on two tables", edit(Edit{Ref: tagRef("vip"), Name: ptr("gold"), Description: ptr("Buys often.")})},
		{"describe a tag that only a table has", edit(Edit{Ref: tagRef("loose"), Description: ptr("Not sorted yet.")})},
		{"move and rename a term", edit(Edit{Ref: term, Name: ptr("Goods returned"), Parent: ptr(finance.String()), Base: map[string]string{"name": "1", "parent": "0"}})},
		{"clear a description", edit(Edit{Ref: term, Description: ptr("")})},
		{"put a domain on", put(domain, true)},
		{"take a domain off", put(domain, false)},
		{"put a data product on", put(product, true)},
		{"add one tag", func() error {
			_, err := s.EditItem(w.ctx, ItemEdit{Ref: stores, Aspect: catalog.AspectTags, Action: ItemAdd, Item: json.RawMessage(`"new"`), By: dana})
			return err
		}},
		{"put two tags together", func() (err error) {
			merged, err = s.Merge(w.ctx, tagRef("gold"), tagRef("loose"), member, dana)
			return err
		}},
		{"put them apart", func() error {
			return s.PutBack(w.ctx, PutBackInput{tagRef("loose"), merged.ChangeID, true, member, dana})
		}},
		{"delete a group", remove(finance)},
		{"put the group back", restore},
		{"delete a data product", remove(product)},
		{"put the data product back", restore},
		{"delete a tag", remove(tagRef("gold"))},
		{"put the tag back", restore},
	} {
		t.Run(c.name, func(t *testing.T) { stops.EachStatement(t, state, c.change) })
	}
	assert.Equal(t, []string{"loose", "gold"}, w.tags(t, sales))
	assert.Equal(t, []string{"new", "gold"}, w.tags(t, stores))
	moved, err := w.base.GetDefinition(w.ctx, inner)
	require.NoError(t, err)
	assert.Equal(t, finance.String(), moved.Parent)
	uses, err := w.Uses(w.ctx, product, member, ask(t, "", UsesFields()))
	require.NoError(t, err)
	assert.Len(t, uses.Items, 2)
}

// TestACatalogThatCannotBeReadIsNoEmptyOne_RealDB: whichever part of a list
// fails, the reader is told, and is not shown the rest as if it were all.
func TestACatalogThatCannotBeReadIsNoEmptyOne_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	w := newWorldOn(t, db)
	stopping, stops := testdb.Stopping(t, dsn)
	s := New(stopping)
	w.write(t, sales, catalog.AspectTags, `["vip"]`)
	w.write(t, amount, catalog.AspectDescription, `"In euros"`)
	domain := w.make(t, Create{Kind: catalog.KindDomain, Name: "Shops"})
	product := w.make(t, Create{Kind: catalog.KindDataProduct, Name: "Daily sales"})
	for _, ref := range []catalog.Ref{domain, product} {
		_, err := w.Put(w.ctx, ref, []string{sales.String()}, true, dana)
		require.NoError(t, err)
	}
	_, err := w.Edit(w.ctx, Edit{Ref: tagRef("vip"), Name: ptr("gold"), By: dana})
	require.NoError(t, err)
	_, err = w.base.PutDefinition(w.ctx, catalog.DefinitionInput{Kind: catalog.KindTag, Name: "silver"})
	require.NoError(t, err)
	_, err = w.Merge(w.ctx, tagRef("silver"), tagRef("gold"), member, dana)
	require.NoError(t, err)
	for name, read := range map[string]func() error{
		"history of a tag":     func() error { _, err := s.History(w.ctx, tagRef("gold"), member); return err },
		"history of a product": func() error { _, err := s.History(w.ctx, product, member); return err },
		"tables": func() error {
			_, _, err := s.Tables(w.ctx, member, ask(t, "q=euros", TableFields()))
			return err
		},
		"columns": func() error {
			_, _, err := s.Columns(w.ctx, sales.String(), ask(t, "", ColumnFields()))
			return err
		},
		"definitions": func() error {
			_, _, err := s.Definitions(w.ctx, []catalog.Kind{catalog.KindTag}, member, ask(t, "", DefinitionFields()))
			return err
		},
		"names alike": func() error { _, _, err := s.Alike(w.ctx, catalog.KindTag, "gold", "", member); return err },
		"uses":        func() error { _, err := s.Uses(w.ctx, domain, member, ask(t, "", UsesFields())); return err },
		"last scan":   func() error { _, _, err := s.ScannedAt(w.ctx, "trino", "warehouse"); return err },
		"beyond":      func() error { _, err := s.Beyond(w.ctx, "gold", member); return err },
		"suggestions": func() error { _, err := s.Suggestions(w.ctx, SuggestFacts, member); return err },
	} {
		stops.EachRead(t, name, read)
	}
}

// TestWhatTheCatalogRefuses_RealDB: a change that makes no sense is refused
// for what it is, and one of something that is not there as not there.
func TestWhatTheCatalogRefuses_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectTags, `["vip"]`)
	group := w.make(t, Create{Kind: catalog.KindGlossaryNode, Name: "Finance"})
	term := w.make(t, Create{Kind: catalog.KindGlossaryTerm, Name: "Return"})
	domain := w.make(t, Create{Kind: catalog.KindDomain, Name: "Shops"})
	edit := func(ref catalog.Ref, in Edit) error {
		in.Ref, in.By = ref, dana
		_, err := w.Edit(w.ctx, in)
		return err
	}
	require.ErrorIs(t, edit(tagRef("none"), Edit{Description: ptr("x")}), catalog.ErrNotFound, "a tag that no table has")
	require.ErrorIs(t, edit(tagRef("vip"), Edit{Parent: ptr(group.String())}), catalog.ErrInvalidDefinition, "a tag is in no group")
	require.ErrorIs(t, edit(term, Edit{Parent: ptr(domain.String())}), catalog.ErrInvalidDefinition, "a domain is no group")
	require.ErrorIs(t, edit(term, Edit{Parent: ptr("mcp:glossary_node:gone")}), catalog.ErrNotFound)
	require.ErrorIs(t, edit(term, Edit{Name: ptr("!!!")}), catalog.ErrInvalidDefinition, "nothing to make an address of")
	require.ErrorIs(t, w.NameFree(w.ctx, catalog.KindTag, "x", "", "no reference"), catalog.ErrInvalidRef)

	_, err := w.Merge(w.ctx, tagRef("vip"), tagRef("vip"), member, dana)
	require.ErrorIs(t, err, catalog.ErrInvalidDefinition, "a tag with itself")
	assert.Equal(t, []string{"vip"}, w.tags(t, sales))
	_, err = w.Put(w.ctx, group, []string{sales.String()}, true, dana)
	require.ErrorIs(t, err, catalog.ErrInvalidDefinition, "a group is on no table")
	_, err = w.Suggestions(w.ctx, "titles", member)
	require.ErrorIs(t, err, catalog.ErrInvalidAspect)

	require.ErrorIs(t, w.PutBack(w.ctx, PutBackInput{term, "not an id", false, member, dana}), catalog.ErrNotFound)
	changes, err := w.History(w.ctx, term, member)
	require.NoError(t, err)
	require.ErrorIs(t, w.PutBack(w.ctx, PutBackInput{term, changes[0].ID, false, member, dana}), catalog.ErrNotFound, "its first name has none before it")

	assert.Equal(t, "It is also on 1 table you may not use. An administrator can do this.", (&HiddenUsesError{N: 1}).Error())
	assert.Equal(t, "It is also on 3 tables you may not use. An administrator can do this.", (&HiddenUsesError{N: 3}).Error())
}

// TestOneEntryIsChangedAsItWasRead_RealDB: a change of an entry names the one
// it was, and an entry without anything in it is none.
func TestOneEntryIsChangedAsItWasRead_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectTags, `["daily","checked"]`)
	facts, tags := catalog.AspectCustomProperties, catalog.AspectTags
	w.write(t, sales, facts, `{"Loaded at":"5 AM","Owner":"Dana"}`)
	edit := func(name catalog.AspectName, action, item, was string) error {
		_, err := w.EditItem(w.ctx, ItemEdit{Ref: sales, Aspect: name, Action: action, Item: json.RawMessage(item), Was: json.RawMessage(was), By: sam})
		return err
	}
	for name, err := range map[string]error{
		"no name":         edit(facts, ItemAdd, `{"name":" ","value":"x"}`, ""),
		"no tag":          edit(tags, ItemAdd, `""`, ""),
		"no note":         edit(catalog.AspectContextDocuments, ItemAdd, `"text"`, ""),
		"no such action":  edit(tags, "turn", `"daily"`, ""),
		"set without was": edit(tags, ItemSet, `"weekly"`, ""),
		"empty was":       edit(tags, ItemSet, `"weekly"`, `""`),
	} {
		require.ErrorIs(t, err, catalog.ErrInvalidAspect, name)
	}
	err := edit(facts, ItemSet, `{"name":"Owner","value":"6 AM"}`, `{"name":"Loaded at","value":"5 AM"}`)
	require.EqualError(t, err, `"Owner" is there already. Change that one, or choose another name.`)
	require.NoError(t, edit(tags, ItemRemove, `"weekly"`, ""), "it is not there, as wanted")
	assert.Equal(t, []string{"daily", "checked"}, w.tags(t, sales))
	require.NoError(t, edit(tags, ItemSet, `"weekly"`, `"daily"`))
	assert.Equal(t, []string{"weekly", "checked"}, w.tags(t, sales), "in its place")
	_, err = w.EditItem(w.ctx, ItemEdit{Ref: catalog.DatasetRef("trino", "warehouse", "hive", "gone"), Aspect: tags, Action: ItemAdd, Item: json.RawMessage(`"x"`), By: sam})
	require.ErrorIs(t, err, catalog.ErrNotFound)
}

// TestADomainPutOnSinceStays_RealDB: a domain that comes back does not take a
// table out of the one it was put into since, and a table taken out of a data
// product is told in its history.
func TestADomainPutOnSinceStays_RealDB(t *testing.T) {
	w := newWorld(t)
	shops, goods := w.make(t, Create{Kind: catalog.KindDomain, Name: "Shops"}), w.make(t, Create{Kind: catalog.KindDomain, Name: "Goods"})
	put := func(ref catalog.Ref, on bool, refs ...string) {
		_, err := w.Put(w.ctx, ref, refs, on, dana)
		require.NoError(t, err)
	}
	put(shops, true, sales.String(), stores.String())
	var snap *Snapshot
	require.NoError(t, w.Delete(w.ctx, shops, member, dana, func(_ context.Context, s *Snapshot) error { snap = s; return nil }))
	put(goods, true, sales.String())
	require.NoError(t, w.Restore(w.ctx, snap, member, dana))
	assert.Equal(t, goods.String(), w.aspects(t, sales).Domain)
	assert.Equal(t, shops.String(), w.aspects(t, stores).Domain)
	require.ErrorIs(t, w.Restore(w.ctx, snap, member, dana), undo.ErrChanged)

	_, counts, err := w.Tables(w.ctx, member, ask(t, "", TableFields()))
	require.NoError(t, err)
	labels := map[string]string{}
	for _, v := range counts.Filters["domain"] {
		labels[v.Value] = v.Label
	}
	assert.Equal(t, "Goods", labels[goods.String()])

	product := w.make(t, Create{Kind: catalog.KindDataProduct, Name: "Daily sales"})
	put(product, true, sales.String(), stores.String())
	put(product, false, sales.String())
	changes, err := w.History(w.ctx, product, member)
	require.NoError(t, err)
	require.Len(t, changes[0].Removed, 1)
	assert.Equal(t, sales.String(), changes[0].Removed[0].Reference)
	assert.Empty(t, changes[0].Added)
}

// TestWhenAConnectionWasLookedAt_RealDB: never, until a scan is done.
func TestWhenAConnectionWasLookedAt_RealDB(t *testing.T) {
	w := newWorld(t)
	_, scanned, err := w.ScannedAt(w.ctx, "trino", "warehouse")
	require.NoError(t, err)
	assert.False(t, scanned)
}
