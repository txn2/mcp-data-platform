//go:build integration

package catalogcuration

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

const (
	dana = "dana@example.com"
	sam  = "sam@example.com"
)

var (
	member = Reach{Connections: []string{"trino/warehouse"}}
	admin  = Reach{All: true}
	sales  = catalog.DatasetRef("trino", "warehouse", "hive", "sales", "receipts_daily")
	stores = catalog.DatasetRef("trino", "warehouse", "hive", "sales", "stores")
	hidden = catalog.DatasetRef("trino", "payroll", "hive", "people", "salaries")
	amount = catalog.ColumnRef(sales, "amount")
)

type world struct {
	*Store
	ctx  context.Context
	base *catalogstore.Store
}

func newWorld(t *testing.T) world {
	t.Helper()
	return newWorldOn(t, testdb.New(t))
}

func newWorldOn(t *testing.T, db *sql.DB) world {
	t.Helper()
	w := world{Store: New(db), ctx: context.Background(), base: catalogstore.New(db)}
	for _, ref := range []catalog.Ref{sales, stores, hidden} {
		_, err := w.base.PutDataset(w.ctx, catalog.DatasetInput{
			Ref: ref, Type: "table", Columns: []catalog.ColumnInput{{Name: "id", DataType: "integer"}, {Name: "amount", DataType: "decimal"}},
		})
		require.NoError(t, err)
	}
	return w
}

func (w world) write(t *testing.T, ref catalog.Ref, name catalog.AspectName, value string) {
	t.Helper()
	_, err := w.base.WriteAspect(w.ctx, ref, name, json.RawMessage(value), dana)
	require.NoError(t, err)
}

func (w world) tags(t *testing.T, ref catalog.Ref) []string {
	t.Helper()
	return w.aspects(t, ref).Tags
}

func (w world) aspects(t *testing.T, ref catalog.Ref) catalog.Aspects {
	t.Helper()
	d, err := w.base.GetDataset(w.ctx, ref.Dataset())
	require.NoError(t, err)
	if ref.Kind == catalog.KindDataset {
		return d.Aspects
	}
	for _, c := range d.Columns {
		if c.Name == ref.Column {
			return c.Aspects
		}
	}
	t.Fatalf("no column %s", ref)
	return catalog.Aspects{}
}

func ask(t *testing.T, query string, has listquery.Fields) listquery.Request {
	t.Helper()
	req, err := listquery.Read(httptest.NewRequest("GET", "/x?"+query, nil), has)
	require.NoError(t, err)
	return req
}

func values(l []listquery.Value) map[string]int {
	out := map[string]int{}
	for _, v := range l {
		out[v.Value] = v.Count
	}
	return out
}

func tagRef(name string) catalog.Ref { return catalog.KeyRef(catalog.KindTag, name) }

func ptr(s string) *string { return &s }

func TestTheListOfTagsCountsWhatTheCallerReaches_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectTags, `["returns","daily"]`)
	w.write(t, amount, catalog.AspectTags, `["returns"]`)
	w.write(t, hidden, catalog.AspectTags, `["returns","only hidden"]`)
	_, err := w.Create(w.ctx, Create{Kind: catalog.KindTag, Name: "returns", Description: "Brought back.", By: sam})
	require.NoError(t, err)

	kinds := []catalog.Kind{catalog.KindTag}
	items, counts, err := w.Definitions(w.ctx, kinds, member, ask(t, "sort=-used", DefinitionFields()))
	require.NoError(t, err)
	require.Len(t, items, 2, "a tag that is only on tables out of reach is not there")
	assert.Equal(t, "returns", items[0].Name)
	assert.Equal(t, []int{1, 1, 1}, []int{items[0].Tables, items[0].Columns, items[0].Hidden})
	assert.Equal(t, sam, items[0].ChangedBy)
	assert.True(t, items[0].Declared)
	assert.False(t, items[1].Declared, "daily is on a table and has no entry")
	assert.Equal(t, map[string]int{"written": 1, "nothing": 1}, values(counts.Filters["meaning"]))

	items, _, err = w.Definitions(w.ctx, kinds, admin, ask(t, "", DefinitionFields()))
	require.NoError(t, err)
	assert.Len(t, items, 3)

	uses, err := w.Uses(w.ctx, tagRef("returns"), member, ask(t, "q=receipts", UsesFields()))
	require.NoError(t, err)
	require.Len(t, uses.Items, 2)
	assert.Equal(t, 1, uses.Hidden)
	assert.Equal(t, map[string]int{"dataset": 1, "column": 1}, values(uses.Filters["kind"]))

	_, err = w.UndeclaredTag(w.ctx, "only hidden", member)
	require.ErrorIs(t, err, catalog.ErrNotFound)
	def, err := w.UndeclaredTag(w.ctx, "daily", member)
	require.NoError(t, err)
	assert.Equal(t, "mcp:tag:daily", def.Reference)
}

func TestRenamingATagKeepsItEverywhere_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectTags, `["retuns","daily"]`)
	w.write(t, stores, catalog.AspectTags, `["returns","retuns"]`)
	w.write(t, hidden, catalog.AspectTags, `["retuns"]`)

	_, near, err := w.Alike(w.ctx, catalog.KindTag, "retuns", "mcp:tag:retuns", member)
	require.NoError(t, err)
	require.Len(t, near, 1)
	assert.Equal(t, "returns", near[0].Name)

	def, err := w.Edit(w.ctx, Edit{Ref: tagRef("retuns"), Name: ptr("brought back"), Description: ptr("Text."), By: dana, Base: map[string]string{"description": "0"}})
	require.NoError(t, err)
	assert.Equal(t, "mcp:tag:brought back", def.Reference)
	assert.Equal(t, "Text.", def.Aspects.Description)
	assert.Equal(t, []string{"brought back", "daily"}, w.tags(t, sales), "it keeps its place")
	assert.Equal(t, []string{"brought back"}, w.tags(t, hidden))

	old, err := w.base.GetDefinition(w.ctx, tagRef("retuns"))
	require.NoError(t, err, "a link with the old name still leads there")
	assert.Equal(t, def.ID, old.ID)

	versions, err := w.Versions(w.ctx, def.Reference, false)
	require.NoError(t, err)
	assert.Equal(t, "2", versions[def.Reference]["name"].Version, "made, then renamed")
	assert.Equal(t, "1", versions[def.Reference]["description"].Version)

	_, err = w.Edit(w.ctx, Edit{Ref: tagRef("brought back"), Name: ptr("x"), By: sam, Base: map[string]string{"name": "1"}})
	var stale *basedon.StaleError
	require.ErrorAs(t, err, &stale)
	assert.Equal(t, dana, stale.By)
	_, err = w.Edit(w.ctx, Edit{Ref: tagRef("brought back"), Description: ptr("Other."), By: sam, Base: map[string]string{"description": "0"}})
	require.ErrorAs(t, err, &stale)

	var taken *TakenError
	w.write(t, stores, catalog.AspectTags, `["returns"]`)
	_, err = w.Create(w.ctx, Create{Kind: catalog.KindTag, Name: "returns", By: dana})
	require.NoError(t, err)
	_, err = w.Edit(w.ctx, Edit{Ref: tagRef("brought back"), Name: ptr("Returns"), By: dana})
	require.ErrorAs(t, err, &taken)
	_, err = w.Edit(w.ctx, Edit{Ref: tagRef("brought back"), Name: ptr(strings.Repeat("é", 51)), By: dana})
	require.ErrorIs(t, err, catalog.ErrInvalidDefinition)

	require.NoError(t, w.PutBack(w.ctx, PutBackInput{tagRef("brought back"), historyID(t, w, "brought back", "name"), false, admin, dana}))
	assert.Equal(t, []string{"retuns", "daily"}, w.tags(t, sales))
}

// A tag that only tables carry is a tag as well: a rename to its name would put
// the two together without the check, the warning and the way back of a merge.
func TestATagIsNotRenamedToOneThatTablesCarry_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectTags, `["retuns"]`)
	w.write(t, stores, catalog.AspectTags, `["returns"]`)
	w.write(t, amount, catalog.AspectTags, `["of a column"]`)
	w.write(t, hidden, catalog.AspectTags, `["retuns","out of reach"]`)
	for _, name := range []string{"returns", "RETURNS", "of a column", "out of reach"} {
		_, err := w.Edit(w.ctx, Edit{Ref: tagRef("retuns"), Name: &name, By: dana})
		var taken *TakenError
		require.ErrorAs(t, err, &taken, name)
		assert.NotContains(t, err.Error(), "reach")
		require.ErrorAs(t, w.NameFree(w.ctx, catalog.KindTag, name, "", "mcp:tag:retuns"), &taken, name)
		require.NoError(t, w.NameFree(w.ctx, catalog.KindTag, name, "", ""), "a definition can be made for it")
	}
	assert.Equal(t, []string{"retuns"}, w.tags(t, sales))
	assert.Equal(t, []string{"returns"}, w.tags(t, stores))
	assert.Equal(t, []string{"retuns", "out of reach"}, w.tags(t, hidden))

	// Its own name in another case is free, and a rename is taken back whole.
	require.NoError(t, w.NameFree(w.ctx, catalog.KindTag, "Retuns", "", "mcp:tag:retuns"))
	for _, name := range []string{"Retuns", "brought back"} {
		_, err := w.Edit(w.ctx, Edit{Ref: tagRef("retuns"), Name: &name, By: dana})
		require.NoError(t, err)
		_, err = w.Edit(w.ctx, Edit{Ref: tagRef(name), Name: ptr("retuns"), By: dana})
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"returns"}, w.tags(t, stores))
	assert.Equal(t, []string{"retuns", "out of reach"}, w.tags(t, hidden))

	// So is one that was taken back after the old name got in use again.
	_, err := w.Edit(w.ctx, Edit{Ref: tagRef("retuns"), Name: ptr("brought back"), By: dana})
	require.NoError(t, err)
	w.write(t, stores, catalog.AspectTags, `["retuns"]`)
	require.ErrorAs(t, w.PutBack(w.ctx, PutBackInput{tagRef("brought back"), historyID(t, w, "brought back", "name"), false, admin, dana}), new(*TakenError))
	assert.Equal(t, []string{"retuns"}, w.tags(t, stores))
}

// Two spellings of a name that tables have are two tags, so a change of upper
// and lower case can put two together as well.
func TestATagIsNotRenamedToItsOtherSpellingOnTables_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectTags, `["vip"]`)
	w.write(t, stores, catalog.AspectTags, `["Pay"]`)
	w.write(t, hidden, catalog.AspectTags, `["VIP","pay"]`)
	for from, to := range map[string]string{"vip": "VIP", "Pay": "pay"} {
		_, err := w.Edit(w.ctx, Edit{Ref: tagRef(from), Name: &to, By: dana})
		require.ErrorAs(t, err, new(*TakenError), to)
		require.ErrorAs(t, w.NameFree(w.ctx, catalog.KindTag, to, "", "mcp:tag:"+from), new(*TakenError), to)
		_, err = w.Create(w.ctx, Create{Kind: catalog.KindTag, Name: from, By: dana})
		require.NoError(t, err)
		_, err = w.Edit(w.ctx, Edit{Ref: tagRef(from), Name: &to, By: dana})
		require.ErrorAs(t, err, new(*TakenError), "%s with a definition", to)
		require.ErrorAs(t, w.NameFree(w.ctx, catalog.KindTag, " "+to+" ", "", "mcp:tag:"+from), new(*TakenError), to)
		require.NoError(t, w.NameFree(w.ctx, catalog.KindTag, from, "", "mcp:tag:"+from), "its own name")
	}
	assert.Equal(t, []string{"VIP", "pay"}, w.tags(t, hidden))
	assert.Equal(t, []string{"vip"}, w.tags(t, sales))

	// A spelling that no table has is free, and the way back is as well.
	for _, step := range [][2]string{{"vip", "Vip"}, {"Vip", "vip"}} {
		require.NoError(t, w.NameFree(w.ctx, catalog.KindTag, step[1], "", "mcp:tag:"+step[0]))
		_, err := w.Edit(w.ctx, Edit{Ref: tagRef(step[0]), Name: &step[1], By: dana})
		require.NoError(t, err)
	}
	assert.Equal(t, []string{"VIP", "pay"}, w.tags(t, hidden))

	// What the page offers instead: the two are put together, and taken apart.
	got, err := w.Merge(w.ctx, tagRef("vip"), tagRef("VIP"), member, dana)
	require.NoError(t, err)
	assert.Equal(t, []string{"VIP"}, w.tags(t, sales))
	require.NoError(t, w.PutBack(w.ctx, PutBackInput{tagRef("VIP"), got.ChangeID, true, member, dana}))
	assert.Equal(t, []string{"vip"}, w.tags(t, sales))
	assert.Equal(t, []string{"VIP", "pay"}, w.tags(t, hidden))

	// Deleting one of the two is undone as well.
	var snap *Snapshot
	keep := func(_ context.Context, s *Snapshot) error { snap = s; return nil }
	require.NoError(t, w.Delete(w.ctx, tagRef("vip"), member, dana, keep))
	require.NoError(t, w.Restore(w.ctx, snap, member, dana))
	assert.Equal(t, []string{"vip"}, w.tags(t, sales))
	require.NoError(t, w.Delete(w.ctx, tagRef("vip"), member, dana, keep))
	w.write(t, stores, catalog.AspectTags, `["Vip"]`)
	_, err = w.Merge(w.ctx, tagRef("Vip"), tagRef("VIP"), member, dana)
	require.NoError(t, err)
	require.NoError(t, w.Restore(w.ctx, snap, member, dana), "the one beside it is the same as before")
}

// A spelling that has a definition and is on no table is taken as well.
func TestATagIsNotRenamedToAnotherDefinition_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectTags, `["vip"]`)
	w.write(t, stores, catalog.AspectTags, `["VIP"]`)
	_, err := w.Merge(w.ctx, tagRef("vip"), tagRef("VIP"), member, dana)
	require.NoError(t, err)
	w.write(t, stores, catalog.AspectTags, `["vip"]`)
	w.write(t, sales, catalog.AspectTags, `[]`)
	_, err = w.Edit(w.ctx, Edit{Ref: tagRef("VIP"), Description: ptr("Buys often."), By: dana})
	require.NoError(t, err)
	_, err = w.base.PutDefinition(w.ctx, catalog.DefinitionInput{Kind: catalog.KindTag, Name: "vip"})
	require.NoError(t, err)
	require.ErrorAs(t, w.NameFree(w.ctx, catalog.KindTag, "VIP", "", "mcp:tag:vip"), new(*TakenError))
	_, err = w.Edit(w.ctx, Edit{Ref: tagRef("vip"), Name: ptr("VIP"), By: dana})
	require.ErrorAs(t, err, new(*TakenError))
}

// Undoing a deletion passes over what had the name before, and over nothing
// that came to it since.
func TestADeletionIsUndoneBesideWhatWasThere_RealDB(t *testing.T) {
	w := newWorld(t)
	var snap *Snapshot
	keep := func(_ context.Context, s *Snapshot) error { snap = s; return nil }

	// The other spelling was on a table, and is described only afterwards.
	w.write(t, sales, catalog.AspectTags, `["vip"]`)
	w.write(t, stores, catalog.AspectTags, `["VIP"]`)
	require.NoError(t, w.Delete(w.ctx, tagRef("vip"), member, dana, keep))
	_, err := w.Edit(w.ctx, Edit{Ref: tagRef("VIP"), Description: ptr("Buys often."), By: dana})
	require.NoError(t, err)
	require.NoError(t, w.Restore(w.ctx, snap, member, dana))
	assert.Equal(t, []string{"vip"}, w.tags(t, sales))
	assert.Equal(t, []string{"VIP"}, w.tags(t, stores))

	// One that nothing had before is another tag of that name.
	require.NoError(t, w.Delete(w.ctx, tagRef("vip"), member, dana, keep))
	_, err = w.base.PutDefinition(w.ctx, catalog.DefinitionInput{Kind: catalog.KindTag, Name: "Vip"})
	require.NoError(t, err)
	require.ErrorIs(t, w.Restore(w.ctx, snap, member, dana), undo.ErrChanged)

	// A term of the same name in another group moves into this one.
	add := func(kind catalog.Kind, name, parent string) catalog.Ref {
		d, err := w.Create(w.ctx, Create{Kind: kind, Name: name, Parent: parent, By: dana})
		require.NoError(t, err)
		ref, err := catalog.ParseRef(d.Reference)
		require.NoError(t, err)
		return ref
	}
	finance, shops := add(catalog.KindGlossaryNode, "Finance", "").String(), add(catalog.KindGlossaryNode, "Shops", "").String()
	first, second := add(catalog.KindGlossaryTerm, "Return", finance), add(catalog.KindGlossaryTerm, "return", shops)
	require.NoError(t, w.Delete(w.ctx, first, member, dana, keep))
	_, err = w.Edit(w.ctx, Edit{Ref: second, Parent: &finance, By: dana})
	require.NoError(t, err)
	require.ErrorIs(t, w.Restore(w.ctx, snap, member, dana), undo.ErrChanged)
	_, err = w.Edit(w.ctx, Edit{Ref: second, Parent: &shops, By: dana})
	require.NoError(t, err)
	require.NoError(t, w.Restore(w.ctx, snap, member, dana))
}

func historyID(t *testing.T, w world, tag, what string) string {
	t.Helper()
	changes, err := w.History(w.ctx, tagRef(tag), member)
	require.NoError(t, err)
	for _, c := range changes {
		if c.What == what {
			return c.ID
		}
	}
	t.Fatalf("no %s in %+v", what, changes)
	return ""
}

func TestPuttingTagsTogetherAndApart_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectTags, `["retuns"]`)
	w.write(t, stores, catalog.AspectTags, `["retuns","returns"]`)
	w.write(t, hidden, catalog.AspectTags, `["retuns"]`)
	_, err := w.Merge(w.ctx, tagRef("retuns"), tagRef("returns"), member, dana)
	var out *HiddenUsesError
	require.ErrorAs(t, err, &out)
	assert.Equal(t, 1, out.N)
	assert.Equal(t, []string{"retuns"}, w.tags(t, sales), "nothing was changed")

	got, err := w.Merge(w.ctx, tagRef("retuns"), tagRef("returns"), admin, dana)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 1}, []int{got.Changed, got.Same})
	assert.Equal(t, []string{"returns"}, w.tags(t, stores))
	old, err := w.base.GetDefinition(w.ctx, tagRef("retuns"))
	require.NoError(t, err)
	assert.Equal(t, "returns", old.Name)

	changes, err := w.History(w.ctx, tagRef("returns"), member)
	require.NoError(t, err)
	require.Equal(t, "merged", changes[0].What)
	assert.Equal(t, "retuns", changes[0].Merged.Name)
	assert.False(t, changes[0].Merged.Back)
	assert.Empty(t, changes[0].Value, "what it would take to restore it is not shown")

	for _, everything := range []bool{false, true} {
		require.ErrorAs(t, w.PutBack(w.ctx, PutBackInput{tagRef("returns"), got.ChangeID, everything, member, dana}), &out, "it was also on a table the caller does not reach")
		assert.Equal(t, 1, out.N)
	}
	assert.Equal(t, []string{"returns"}, w.tags(t, hidden), "nothing was changed")
	beyond, err := w.Beyond(w.ctx, "returns", member)
	require.NoError(t, err)
	assert.Equal(t, 1, beyond)

	require.NoError(t, w.PutBack(w.ctx, PutBackInput{tagRef("returns"), got.ChangeID, true, admin, dana}))
	assert.Equal(t, []string{"retuns"}, w.tags(t, sales))
	assert.ElementsMatch(t, []string{"returns", "retuns"}, w.tags(t, stores))
	old, err = w.base.GetDefinition(w.ctx, tagRef("retuns"))
	require.NoError(t, err)
	assert.Equal(t, "retuns", old.Name)
	require.ErrorIs(t, w.PutBack(w.ctx, PutBackInput{tagRef("returns"), got.ChangeID, true, admin, dana}), undo.ErrChanged, "only once")
}

func TestTheGlossary_RealDB(t *testing.T) {
	w := newWorld(t)
	group := func(name, parent string) *catalog.Definition {
		d, err := w.Create(w.ctx, Create{Kind: catalog.KindGlossaryNode, Name: name, Parent: parent, By: dana})
		require.NoError(t, err)
		return d
	}
	finance := group("Finance", "")
	inner := group("Sales", finance.Reference)
	term, err := w.Create(w.ctx, Create{Kind: catalog.KindGlossaryTerm, Name: "Return", Parent: inner.Reference, By: dana})
	require.NoError(t, err)
	other, err := w.Create(w.ctx, Create{Kind: catalog.KindGlossaryTerm, Name: "return", By: dana})
	require.NoError(t, err, "the same word in another group")
	assert.NotEqual(t, term.Slug, other.Slug)
	require.ErrorAs(t, w.NameFree(w.ctx, catalog.KindGlossaryTerm, "RETURN", inner.Reference, ""), new(*TakenError))
	require.NoError(t, w.NameFree(w.ctx, catalog.KindGlossaryTerm, "Return", inner.Reference, term.Reference), "its own name")

	financeRef, _ := catalog.ParseRef(finance.Reference)
	termRef, _ := catalog.ParseRef(term.Reference)
	innerRef, _ := catalog.ParseRef(inner.Reference)
	_, err = w.Edit(w.ctx, Edit{Ref: financeRef, Parent: &inner.Reference, By: dana})
	require.ErrorAs(t, err, &IntoItselfError{})
	_, err = w.Edit(w.ctx, Edit{Ref: termRef, Parent: ptr(""), By: dana})
	require.ErrorAs(t, err, new(*TakenError), "its name is taken there")

	kinds := []catalog.Kind{catalog.KindGlossaryTerm, catalog.KindGlossaryNode}
	items, counts, err := w.Definitions(w.ctx, kinds, member, ask(t, "f.group="+finance.Reference, DefinitionFields()))
	require.NoError(t, err)
	assert.Len(t, items, 2, "what is in a group inside it counts")
	for _, v := range counts.Filters["group"] {
		if v.Value == inner.Reference {
			assert.Equal(t, "Finance › Sales", v.Label)
		}
	}
	items, counts, err = w.Definitions(w.ctx, kinds[:1], member, ask(t, "f.group="+finance.Reference, DefinitionFields()))
	require.NoError(t, err)
	require.Len(t, items, 1, "a list of terms alone knows their groups")
	assert.Equal(t, []string{"Finance", "Sales"}, items[0].Path)
	assert.Equal(t, 2, counts.All, "and the groups are not counted in it")

	w.write(t, sales, catalog.AspectGlossaryTerms, `["`+term.Reference+`"]`)
	var snap *Snapshot
	keep := func(_ context.Context, s *Snapshot) error { snap = s; return nil }
	require.NoError(t, w.Delete(w.ctx, innerRef, member, dana, keep))
	moved, err := w.base.GetDefinition(w.ctx, termRef)
	require.NoError(t, err)
	assert.Equal(t, finance.Reference, moved.Parent)
	raw, err := json.Marshal(snap)
	require.NoError(t, err)
	var back Snapshot
	require.NoError(t, json.Unmarshal(raw, &back))
	require.NoError(t, w.Restore(w.ctx, &back, member, dana))
	moved, err = w.base.GetDefinition(w.ctx, termRef)
	require.NoError(t, err)
	assert.Equal(t, inner.Reference, moved.Parent)

	require.NoError(t, w.Delete(w.ctx, termRef, member, dana, keep))
	assert.Empty(t, w.aspects(t, sales).GlossaryTerms)
	var hiddenUses *HiddenUsesError
	require.ErrorAs(t, w.Restore(w.ctx, snap, Reach{}, dana), &hiddenUses, "who does not reach the table any more")
	assert.Empty(t, w.aspects(t, sales).GlossaryTerms)
	require.NoError(t, w.Restore(w.ctx, snap, member, dana))
	assert.Equal(t, []string{term.Reference}, w.aspects(t, sales).GlossaryTerms)
	require.ErrorIs(t, w.Restore(w.ctx, snap, member, dana), undo.ErrChanged)
	changes, err := w.History(w.ctx, termRef, member)
	require.NoError(t, err)
	assert.Equal(t, "name", changes[len(changes)-1].What, "its history came back with it")
}

func TestAGroupIsDeletedWithANameThatIsThenThereTwice_RealDB(t *testing.T) {
	w := newWorld(t)
	add := func(kind catalog.Kind, name, parent string) *catalog.Definition {
		d, err := w.Create(w.ctx, Create{Kind: kind, Name: name, Parent: parent, By: dana})
		require.NoError(t, err)
		return d
	}
	finance := add(catalog.KindGlossaryNode, "Finance", "")
	inner := add(catalog.KindGlossaryNode, "Sales", finance.Reference)
	twin := add(catalog.KindGlossaryTerm, "Return", inner.Reference)
	add(catalog.KindGlossaryTerm, "Margin", inner.Reference)
	add(catalog.KindGlossaryNode, "Margin", finance.Reference) // a group is no term
	twice, err := w.TwiceWithout(w.ctx, inner.ID)
	require.NoError(t, err)
	assert.Empty(t, twice)
	first := add(catalog.KindGlossaryTerm, "return", finance.Reference)
	add(catalog.KindGlossaryTerm, "return", "")
	twice, err = w.TwiceWithout(w.ctx, inner.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Return"}, twice)

	innerRef, err := catalog.ParseRef(inner.Reference)
	require.NoError(t, err)
	require.NoError(t, w.Delete(w.ctx, innerRef, member, dana, func(context.Context, *Snapshot) error { return nil }))
	equal, _, err := w.Alike(w.ctx, catalog.KindGlossaryTerm, "Return", twin.Reference, member)
	require.NoError(t, err)
	assert.Contains(t, equal, Like{Reference: first.Reference, Name: "return", Parent: finance.Reference, ParentName: "Finance"})

	// Each of the two can still be written, renamed and moved.
	twinRef, err := catalog.ParseRef(twin.Reference)
	require.NoError(t, err)
	require.NoError(t, w.NameFree(w.ctx, catalog.KindGlossaryTerm, "Return", finance.Reference, twin.Reference))
	require.ErrorAs(t, w.NameFree(w.ctx, catalog.KindGlossaryTerm, "Return", "", twin.Reference), new(*TakenError))
	d, err := w.Edit(w.ctx, Edit{Ref: twinRef, Name: ptr("Return"), Parent: &finance.Reference, Description: ptr("Goods that come back."), By: dana})
	require.NoError(t, err)
	assert.Equal(t, "Goods that come back.", d.Aspects.Description)
	_, err = w.Edit(w.ctx, Edit{Ref: twinRef, Name: ptr("Return"), Parent: ptr(""), By: dana})
	require.ErrorAs(t, err, new(*TakenError))
	_, err = w.Edit(w.ctx, Edit{Ref: twinRef, Name: ptr("margin"), By: dana})
	require.ErrorAs(t, err, new(*TakenError))
	_, err = w.Edit(w.ctx, Edit{Ref: twinRef, Name: ptr("Goods return"), By: dana})
	require.NoError(t, err)
}

func TestDomainsAndDataProducts_RealDB(t *testing.T) {
	w := newWorld(t)
	make := func(kind catalog.Kind, name string) catalog.Ref {
		d, err := w.Create(w.ctx, Create{Kind: kind, Name: name, By: dana})
		require.NoError(t, err)
		ref, err := catalog.ParseRef(d.Reference)
		require.NoError(t, err)
		return ref
	}
	finance, goods := make(catalog.KindDomain, "Finance"), make(catalog.KindDomain, "Goods")
	got, err := w.Put(w.ctx, finance, []string{sales.String(), "mcp:dataset:(trino,warehouse,none)"}, true, dana)
	require.NoError(t, err)
	assert.Equal(t, []string{sales.String()}, got.Changed)
	assert.Len(t, got.Missing, 1)
	got, err = w.Put(w.ctx, goods, []string{sales.String(), stores.String()}, true, sam)
	require.NoError(t, err)
	assert.Equal(t, []Moved{{Reference: sales.String(), From: finance.String()}}, got.Moved)
	got, err = w.Put(w.ctx, finance, []string{sales.String()}, false, dana)
	require.NoError(t, err)
	assert.Equal(t, []string{sales.String()}, got.Same, "it is in another domain, which stays")
	assert.Equal(t, goods.String(), w.aspects(t, sales).Domain)

	changes, err := w.History(w.ctx, goods, member)
	require.NoError(t, err)
	require.Equal(t, "uses", changes[0].What)
	assert.Len(t, changes[0].Added, 2, "one change of two tables is one entry")

	product := make(catalog.KindDataProduct, "Daily sales")
	got, err = w.Put(w.ctx, product, []string{sales.String(), hidden.String()}, true, dana)
	require.NoError(t, err)
	assert.Len(t, got.Changed, 2)
	uses, err := w.Uses(w.ctx, product, member, ask(t, "", UsesFields()))
	require.NoError(t, err)
	assert.Len(t, uses.Items, 1)
	assert.Equal(t, 1, uses.Hidden)
	inUse := &catalog.InUseError{}
	require.ErrorAs(t, w.base.DeleteDefinition(w.ctx, product), &inUse)
	carried, err := w.base.Uses(w.ctx, product, 10)
	require.NoError(t, err)
	assert.Len(t, carried, 2, "a fetch of a data product lists its tables")
	changes, err = w.History(w.ctx, product, member)
	require.NoError(t, err)
	assert.Len(t, changes[0].Added, 1)
	assert.Equal(t, 1, changes[0].Hidden)
}

func TestOneEntryAtATime_RealDB(t *testing.T) {
	w := newWorld(t)
	edit := func(name catalog.AspectName, action, item, was, by string) error {
		_, err := w.EditItem(w.ctx, ItemEdit{Ref: sales, Aspect: name, Action: action, Item: json.RawMessage(item), Was: json.RawMessage(was), By: by})
		return err
	}
	require.NoError(t, edit(catalog.AspectTags, ItemAdd, `"daily"`, "", dana))
	require.NoError(t, edit(catalog.AspectTags, ItemAdd, `"checked"`, "", sam))
	require.NoError(t, edit(catalog.AspectTags, ItemAdd, `"checked"`, "", sam))
	assert.Equal(t, []string{"daily", "checked"}, w.tags(t, sales), "neither took the other's away")
	require.Error(t, edit(catalog.AspectTags, ItemAdd, `"`+strings.Repeat("x", 51)+`"`, "", sam))

	require.NoError(t, edit(catalog.AspectCustomProperties, ItemAdd, `{"name":"Loaded at","value":"5:10 AM"}`, "", dana))
	require.ErrorAs(t, edit(catalog.AspectCustomProperties, ItemAdd, `{"name":"Loaded at","value":"6 AM"}`, "", sam), new(*AlreadyThereError))
	require.NoError(t, edit(catalog.AspectCustomProperties, ItemSet, `{"name":"Loaded","value":"6 AM"}`, `{"name":"Loaded at","value":"5:10 AM"}`, sam))
	assert.Equal(t, map[string]string{"Loaded": "6 AM"}, w.aspects(t, sales).CustomProperties)
	stale := &basedon.StaleError{}
	require.ErrorAs(t, edit(catalog.AspectCustomProperties, ItemSet, `{"name":"Loaded","value":"7 AM"}`, `{"name":"Loaded","value":"5 AM"}`, dana), &stale)
	assert.Equal(t, sam, stale.By)

	require.NoError(t, edit(catalog.AspectContextDocuments, ItemAdd, `{"title":"How to add up amounts","content":"Take total."}`, "", dana))
	doc := w.aspects(t, sales).ContextDocuments[0]
	require.NotEmpty(t, doc.ID)
	require.NoError(t, edit(catalog.AspectContextDocuments, ItemRemove, `{"id":"`+doc.ID+`"}`, "", dana))
	require.NoError(t, edit(catalog.AspectOwners, ItemAdd, `{"owner":"dana@example.com","type":"technical_owner"}`, "", dana))
	require.ErrorIs(t, edit(catalog.AspectDescription, ItemAdd, `"x"`, "", dana), catalog.ErrInvalidAspect)

	history, err := w.base.History(w.ctx, sales, catalog.AspectTags)
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.NoError(t, w.PutBack(w.ctx, PutBackInput{sales, history[1].ID, false, admin, dana}), "the older of the two")
	assert.Equal(t, []string{"checked"}, w.tags(t, sales), "the newer one stays")
	require.ErrorIs(t, w.PutBack(w.ctx, PutBackInput{stores, history[0].ID, false, admin, dana}), catalog.ErrNotFound, "a change of another table")
}

func TestATableIsFoundByItsColumns_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, amount, catalog.AspectDescription, `"Before tax, 100% of it."`)
	w.write(t, catalog.ColumnRef(hidden, "amount"), catalog.AspectDescription, `"Before tax."`)
	w.write(t, stores, catalog.AspectDescription, `"Where tax is paid."`)
	names := func(items []Table) (out []string) {
		for _, i := range items {
			out = append(out, i.Name)
		}
		return out
	}

	items, counts, err := w.Tables(w.ctx, member, ask(t, "q=tax", TableFields()))
	require.NoError(t, err)
	assert.Equal(t, []string{"stores", "receipts_daily"}, names(items), "found only by a column is last")
	assert.Equal(t, 2, counts.Total, "a table that may not be used is not counted")
	assert.Empty(t, items[0].FoundColumns)
	assert.Equal(t, []FoundColumn{{Reference: amount.String(), Name: "amount", Description: "Before tax, 100% of it."}}, items[1].FoundColumns)
	assert.Equal(t, 1, items[1].FoundColumnsTotal)

	items, _, err = w.Tables(w.ctx, member, ask(t, "q=receipts+AMOUNT", TableFields()))
	require.NoError(t, err)
	assert.Equal(t, []string{"receipts_daily"}, names(items), "one word is in the table and one in a column")
	items, _, err = w.Tables(w.ctx, member, ask(t, "q=100%25+id", TableFields()))
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, 2, items[0].FoundColumnsTotal)
	items, _, err = w.Tables(w.ctx, member, ask(t, "q=1%25t", TableFields()))
	require.NoError(t, err)
	assert.Empty(t, items, "a percent sign stands for itself")
	items, _, err = w.Tables(w.ctx, member, ask(t, "", TableFields()))
	require.NoError(t, err)
	assert.Empty(t, items[0].FoundColumns)

	many := catalog.DatasetRef("trino", "warehouse", "hive", "sales", "wide")
	columns := []catalog.ColumnInput{}
	for _, n := range []string{"fee_a", "fee_b", "fee_c", "fee_d", "fee_e", "fee_f", "tax_fee"} {
		columns = append(columns, catalog.ColumnInput{Name: n, DataType: "integer"})
	}
	_, err = w.base.PutDataset(w.ctx, catalog.DatasetInput{Ref: many, Type: "table", Columns: columns})
	require.NoError(t, err)
	items, _, err = w.Tables(w.ctx, member, ask(t, "q=fee+tax", TableFields()))
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Len(t, items[0].FoundColumns, maxFoundColumns)
	assert.Equal(t, "tax_fee", items[0].FoundColumns[0].Name, "the column with both words is first")
	assert.Equal(t, 7, items[0].FoundColumnsTotal)
}

func TestTheListOfTables_RealDB(t *testing.T) {
	w := newWorld(t)
	w.write(t, sales, catalog.AspectDescription, `"One row for each receipt."`)
	w.write(t, sales, catalog.AspectTags, `["daily"]`)
	w.write(t, sales, catalog.AspectOwners, `[{"owner":"dana@example.com","type":"technical_owner"}]`)
	w.write(t, amount, catalog.AspectDescription, `"Before tax."`)
	w.write(t, sales, catalog.AspectCustomProperties, `{"Loaded at":"5 AM"}`)
	w.write(t, hidden, catalog.AspectCustomProperties, `{"Secret fact":"x"}`)
	w.write(t, sales, catalog.AspectContextDocuments, `[{"id":"1","title":"T","content":"","category":"Known issues"}]`)
	require.NoError(t, w.base.MarkDatasetRemoved(w.ctx, stores))

	items, counts, err := w.Tables(w.ctx, member, ask(t, "", TableFields()))
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, 2, counts.All)
	assert.Equal(t, []int{2, 1}, []int{items[0].Columns, items[0].ColumnsDescribed})
	assert.Equal(t, map[string]int{"daily": 1, "": 1}, values(counts.Filters["tag"]))
	assert.Equal(t, map[string]int{dana: 1, "": 1}, values(counts.Filters["owner"]))
	assert.Equal(t, map[string]int{"yes": 1, "no": 1}, values(counts.Filters["found"]))
	assert.Equal(t, map[string]int{"trino/warehouse": 2}, values(counts.Filters["connection"]), "another connection is not counted")
	assert.Equal(t, "warehouse", counts.Filters["connection"][0].Label)

	items, _, err = w.Tables(w.ctx, admin, ask(t, "f.description=nothing&f.found=yes&sort=undescribed&f.changed=24h", TableFields()))
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "salaries", items[0].Name)

	columns, counts, err := w.Columns(w.ctx, sales.String(), ask(t, "f.description=nothing", ColumnFields()))
	require.NoError(t, err)
	require.Len(t, columns, 1)
	assert.Equal(t, "id", columns[0].Name)
	assert.Equal(t, 2, counts.All)

	facts, err := w.Suggestions(w.ctx, SuggestFacts, member)
	require.NoError(t, err)
	assert.Equal(t, []Suggestion{{"Loaded at", 1}}, facts)
	headings, err := w.Suggestions(w.ctx, SuggestHeadings, admin)
	require.NoError(t, err)
	assert.Equal(t, []Suggestion{{"Known issues", 1}}, headings)
	_, scanned, err := w.ScannedAt(w.ctx, "trino", "warehouse")
	require.NoError(t, err)
	assert.False(t, scanned)
}
