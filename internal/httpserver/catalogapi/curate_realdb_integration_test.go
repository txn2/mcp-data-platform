//go:build integration

package catalogapi

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcuration"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// curated is the portal catalog over a real database: "sales" on the
// connection acme, which everyone reaches, and "secret" on elsewhere, which
// only an administrator does.
type curated struct {
	*fixture
	db    *sql.DB
	store *catalogstore.Store
	// level is the persona the curator has right now.
	level string
}

func newCurated(t *testing.T) *curated {
	t.Helper()
	db := testdb.New(t)
	f := &curated{fixture: &fixture{audit: &recordingAudit{}, mux: http.NewServeMux()}, db: db, store: catalogstore.New(db), level: "apply_knowledge"}
	f.ds = catalog.DatasetRef("trino", "acme", "hive", "sales", "receipts")
	f.other = catalog.DatasetRef("trino", "elsewhere", "hive", "people", "secret")
	for _, ref := range []catalog.Ref{f.ds, f.other} {
		_, err := f.store.PutDataset(t.Context(), catalog.DatasetInput{Ref: ref, Type: "table", Columns: []catalog.ColumnInput{{Name: "id", DataType: "integer"}}})
		require.NoError(t, err)
	}
	steps := undo.New(db)
	New(Deps{
		Store: f.store, Curation: catalogcuration.New(db), Steps: steps, Audit: f.audit,
		Connections: func() []Connection { return []Connection{{"trino", "acme"}, {"trino", "elsewhere"}} },
		IsAdmin:     func(roles []string) bool { return roles[0] == roleAdmin },
		IsPerson:    func(_ context.Context, email string) bool { return email == "dana@example.com" },
		PersonaResolver: func(roles []string) *portal.PersonaInfo {
			info := &portal.PersonaInfo{Name: roles[0], Tools: []string{"fetch"}, ReachesCatalogRef: func(ref string) bool { return !strings.Contains(ref, "elsewhere") }}
			if roles[0] == roleCurator {
				info.Tools = append(info.Tools, f.level)
			}
			return info
		},
	}).Register(f.mux)
	steps.Mount(f.mux, undo.Portal{SignedIn: undotest.Open, Gate: undotest.Open, Who: func(r *http.Request) string { return portal.GetUser(r.Context()).Email }})
	guarded := http.NewServeMux()
	guarded.Handle("/", basedon.Guard("/api/v1/", f.mux))
	f.fixture.mux = guarded
	return f
}

func (f *curated) ok(t *testing.T, role, method, path string, body any) map[string]any {
	t.Helper()
	status, out := f.do(t, role, method, prefix+path, body)
	require.Less(t, status, 300, "%s %s: %v", method, path, out)
	return out
}

func (f *curated) refused(t *testing.T, want int, role, method, path string, body any) string {
	t.Helper()
	status, out := f.do(t, role, method, prefix+path, body)
	require.Equal(t, want, status, "%s %s: %v", method, path, out)
	return str(out["detail"])
}

func list(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	require.True(t, ok, "%v is no list", v)
	return l
}

type m = map[string]any

func TestEveryCurationWriteNeedsTheGrant_RealDB(t *testing.T) {
	f := newCurated(t)
	tag := str(f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "tag", "name": "daily"})["reference"])
	for _, w := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/definitions", m{"kind": "tag", "name": "x"}},
		{http.MethodPut, "/definition", m{"reference": tag, "name": "x"}},
		{http.MethodDelete, "/definition?take_off=true&ref=" + q(tag), nil},
		{http.MethodPost, "/definition/uses", m{"reference": tag, "add": []string{f.ds.String()}}},
		{http.MethodPost, "/definition/merge", m{"from": tag, "into": "mcp:tag:y"}},
		{http.MethodPost, "/item", m{"reference": f.ds.String(), "aspect": "tags", "action": "add", "item": "x"}},
		{http.MethodPut, "/aspects", m{"reference": f.ds.String(), "aspects": m{"tags": []string{"x"}}}},
		{http.MethodPost, "/put-back", m{"reference": tag, "change_id": "x"}},
	} {
		f.refused(t, http.StatusForbidden, roleReader, w.method, w.path, w.body)
		f.refused(t, http.StatusUnauthorized, "", w.method, w.path, w.body)
	}
	for _, w := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/item", m{"reference": f.other.String(), "aspect": "tags", "action": "add", "item": "x"}},
		{http.MethodPut, "/aspects", m{"reference": f.other.String(), "aspects": m{"tags": []string{"x"}}}},
		{http.MethodPost, "/put-back", m{"reference": f.other.String(), "change_id": "x"}},
		{http.MethodGet, "/dataset/columns/list?ref=" + q(f.other.String()), nil},
	} {
		f.refused(t, http.StatusNotFound, roleCurator, w.method, w.path, w.body)
	}
}

func TestATagFromTheFirstTableToTheLast_RealDB(t *testing.T) {
	f := newCurated(t)
	f.ok(t, roleAdmin, http.MethodPost, "/item", m{"reference": f.other.String(), "aspect": "tags", "action": "add", "item": "secret tag"})
	f.refused(t, http.StatusNotFound, roleCurator, http.MethodGet, "/definition?ref="+q("mcp:tag:secret tag"), nil)
	f.refused(t, http.StatusNotFound, roleCurator, http.MethodPut, "/definition", m{"reference": "mcp:tag:secret tag", "name": "x"})
	assert.Empty(t, f.ok(t, roleCurator, http.MethodGet, "/definitions/list?kind=tag", nil)["items"])

	f.ok(t, roleCurator, http.MethodPost, "/item", m{"reference": f.ds.String(), "aspect": "tags", "action": "add", "item": "daily"})
	view := f.ok(t, roleReader, http.MethodGet, "/definition?ref="+q("mcp:tag:daily"), nil)
	assert.Equal(t, false, view["declared"])
	assert.Len(t, list(t, f.ok(t, roleReader, http.MethodGet, "/definition/uses/list?ref="+q("mcp:tag:daily"), nil)["items"]), 1)
	assert.Empty(t, f.ok(t, roleReader, http.MethodGet, "/definition/history?ref="+q("mcp:tag:daily"), nil)["changes"])

	f.ok(t, roleCurator, http.MethodPut, "/definition", m{"reference": "mcp:tag:daily", "description": "Loaded each night.", "versions": m{"description": "0"}})
	view = f.ok(t, roleReader, http.MethodGet, "/definition?ref="+q("mcp:tag:daily"), nil)
	versions, _ := view["versions"].(m)
	written, _ := versions["description"].(m)
	assert.Equal(t, "1", written["version"])
	assert.Equal(t, roleCurator+"@example.com", written["changed_by"])
	assert.Contains(t, f.refused(t, http.StatusConflict, roleAdmin, http.MethodPut, "/definition",
		m{"reference": "mcp:tag:daily", "description": "Mine.", "versions": m{"description": "0"}}), roleCurator+"@example.com")

	got := f.ok(t, roleCurator, http.MethodPost, "/definition/uses", m{"reference": "mcp:tag:daily", "add": []string{f.other.String(), "mcp:dataset:(trino,acme,none)"}})
	skipped := list(t, got["skipped"])
	require.Len(t, skipped, 2)
	assert.Equal(t, headOf(skipped)["reason"], headOf(skipped[1:])["reason"], "out of reach answers as not there")

	f.ok(t, roleAdmin, http.MethodPost, "/definition/uses", m{"reference": "mcp:tag:daily", "add": []string{f.other.String()}})
	assert.Equal(t, "It is also on 1 table you may not use. An administrator can do this.",
		f.refused(t, http.StatusConflict, roleCurator, http.MethodDelete, "/definition?take_off=true&ref="+q("mcp:tag:daily"), nil))
	f.refused(t, http.StatusConflict, roleAdmin, http.MethodDelete, "/definition?ref="+q("mcp:tag:daily"), nil)

	ticket, _ := f.ok(t, roleAdmin, http.MethodDelete, "/definition?take_off=true&ref="+q("mcp:tag:daily"), nil)["undo"].(m)
	f.refused(t, http.StatusNotFound, roleAdmin, http.MethodGet, "/definition?ref="+q("mcp:tag:daily"), nil)
	status, _ := f.do(t, roleCurator, http.MethodPost, "/api/v1/portal/undo/"+str(ticket["id"]), nil)
	assert.Equal(t, http.StatusNotFound, status, "somebody else's")
	status, _ = f.do(t, roleAdmin, http.MethodPost, "/api/v1/portal/undo/"+str(ticket["id"]), nil)
	require.Equal(t, http.StatusOK, status)
	uses := f.ok(t, roleCurator, http.MethodGet, "/definition/uses/list?ref="+q("mcp:tag:daily"), nil)
	assert.EqualValues(t, 1, uses["total"])
	assert.EqualValues(t, 1, uses["hidden"])
}

// A person whose persona lost the grant cannot use an undo from before.
func TestAnUndoEndsWithTheGrant_RealDB(t *testing.T) {
	f := newCurated(t)
	f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "tag", "name": "daily"})
	ticket, _ := f.ok(t, roleCurator, http.MethodDelete, "/definition?take_off=true&ref="+q("mcp:tag:daily"), nil)["undo"].(m)
	f.level = "none"
	status, _ := f.do(t, roleCurator, http.MethodPost, "/api/v1/portal/undo/"+str(ticket["id"]), nil)
	assert.Equal(t, http.StatusForbidden, status)
}

func TestNamesOfDefinitions_RealDB(t *testing.T) {
	f := newCurated(t)
	group := f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "glossary_node", "name": "Sales"})
	term := f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "glossary_term", "name": "Return", "parent": group["reference"], "description": " Brought back. "})
	assert.Equal(t, "Brought back.", term["aspects"].(m)["description"])
	taken := "This name is already in use. Enter another name or open the existing entry."
	assert.Equal(t, taken, f.refused(t, http.StatusConflict, roleCurator, http.MethodPost, "/definitions", m{"kind": "glossary_term", "name": "return", "parent": group["reference"]}))
	f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPost, "/definitions", m{"kind": "tag", "name": " "})
	f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPost, "/definitions", m{"kind": "tag", "name": "pii", "parent": group["reference"]})
	assert.Equal(t, "the name has 121 characters. It can have at most 120",
		f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPost, "/definitions", m{"kind": "domain", "name": strings.Repeat("x", 121)}))

	inner := f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "glossary_node", "name": "Goods", "parent": group["reference"]})
	f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "glossary_term", "name": "return", "parent": inner["reference"]})
	view := f.ok(t, roleReader, http.MethodGet, "/definition?ref="+q(str(inner["reference"])), nil)
	assert.Equal(t, []any{"return"}, view["twice_after_delete"])
	f.ok(t, roleCurator, http.MethodDelete, "/definition?take_off=true&ref="+q(str(inner["reference"])), nil)

	// A tag that is only on a table out of reach: the name is taken, and
	// nothing says why.
	f.ok(t, roleAdmin, http.MethodPost, "/definitions", m{"kind": "tag", "name": "salaries"})
	f.ok(t, roleAdmin, http.MethodPost, "/definition/uses", m{"reference": "mcp:tag:salaries", "add": []string{f.other.String()}})
	_, err := f.db.ExecContext(t.Context(), `DELETE FROM catalog_entities WHERE reference = 'mcp:tag:salaries'`)
	require.NoError(t, err)
	f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "tag", "name": "pay"})
	assert.Equal(t, taken, f.refused(t, http.StatusConflict, roleCurator, http.MethodPut, "/definition", m{"reference": "mcp:tag:pay", "name": "salaries"}))
	named := f.ok(t, roleCurator, http.MethodGet, "/definitions/name-available?kind=tag&name=salaries&except="+q("mcp:tag:pay"), nil)
	assert.Equal(t, taken, named["reason"])
	assert.Empty(t, list(t, named["same_name"]))
	f.refused(t, http.StatusNotFound, roleCurator, http.MethodPost, "/definition/merge", m{"from": "mcp:tag:pay", "into": "mcp:tag:salaries"})

	free := f.ok(t, roleReader, http.MethodGet, "/definitions/name-available?kind=glossary_term&name=Return&parent="+q(str(group["reference"])), nil)
	assert.Equal(t, taken, free["reason"])
	free = f.ok(t, roleReader, http.MethodGet, "/definitions/name-available?kind=glossary_term&name=Retur", nil)
	assert.Equal(t, true, free["available"])
	assert.Equal(t, "Return", headOf(list(t, free["near"]))["name"])
	f.refused(t, http.StatusBadRequest, roleReader, http.MethodGet, "/definitions/name-available?kind=dataset&name=x", nil)
	assert.Equal(t, "A group cannot go into itself or into a group inside it.",
		f.refused(t, http.StatusConflict, roleCurator, http.MethodPut, "/definition", m{"reference": group["reference"], "parent": group["reference"]}))
}

func TestATableIsWrittenPartByPart_RealDB(t *testing.T) {
	f := newCurated(t)
	item := func(aspect, action string, item any) m {
		return m{"reference": f.ds.String(), "aspect": aspect, "action": action, "item": item}
	}
	assert.Equal(t, "There is no account with this address. Select a person from the list.",
		f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPost, "/item", item("owners", "add", m{"owner": "the sales team"})))
	f.ok(t, roleCurator, http.MethodPost, "/item", item("owners", "add", m{"owner": "dana@example.com", "type": "data_steward"}))
	f.ok(t, roleCurator, http.MethodPost, "/item", item("custom_properties", "add", m{"name": "Loaded at", "value": "5 AM"}))
	assert.Equal(t, `"Loaded at" already exists. Edit it or enter another name.`,
		f.refused(t, http.StatusConflict, roleCurator, http.MethodPost, "/item", item("custom_properties", "add", m{"name": "Loaded at", "value": "6 AM"})))
	assert.Contains(t, f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPost, "/item",
		item("custom_properties", "add", m{"name": "Kept for", "value": strings.Repeat("x", 501)})), "at most 500")

	column := catalog.ColumnRef(f.ds, "id").String()
	out := f.ok(t, roleCurator, http.MethodPut, "/aspects", m{"reference": column, "aspects": m{"description": "The number.", "tags": []string{"key"}}, "versions": m{"description": "0", "tags": "0"}})
	assert.Equal(t, "1", out["versions"].(m)["tags"].(m)["version"])
	f.refused(t, http.StatusConflict, roleCurator, http.MethodPut, "/aspects", m{"reference": column, "aspects": m{"description": "Other.", "tags": nil}, "versions": m{"description": "1", "tags": "0"}})
	view := f.ok(t, roleReader, http.MethodGet, "/dataset?ref="+q(f.ds.String()), nil)
	assert.Equal(t, "1", view["column_versions"].(m)["id"].(m)["description"].(m)["version"], "neither was written")
	assert.Contains(t, view["versions"], "owners")

	columns := f.ok(t, roleReader, http.MethodGet, "/dataset/columns/list?q=number&ref="+q(f.ds.String()), nil)
	assert.EqualValues(t, 1, columns["total"])
	tables := f.ok(t, roleReader, http.MethodGet, "/tables/list?f.owner=dana@example.com", nil)
	assert.EqualValues(t, 1, tables["total"])
	assert.EqualValues(t, 1, tables["all"], "a table out of reach is not counted")
	f.refused(t, http.StatusBadRequest, roleReader, http.MethodGet, "/tables/list?f.colour=red", nil)
	assert.Len(t, list(t, f.ok(t, roleReader, http.MethodGet, "/suggestions?what=facts", nil)["items"]), 1)
	f.refused(t, http.StatusBadRequest, roleReader, http.MethodGet, "/suggestions?what=passwords", nil)
}

func TestTagsAreMergedAndPutBack_RealDB(t *testing.T) {
	f := newCurated(t)
	for _, tag := range []string{"retuns", "returns", "own"} {
		f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "tag", "name": tag})
	}
	f.ok(t, roleCurator, http.MethodPost, "/definition/uses", m{"reference": "mcp:tag:retuns", "add": []string{f.ds.String()}})
	near := f.ok(t, roleReader, http.MethodGet, "/definition?ref="+q("mcp:tag:retuns"), nil)["near"]
	assert.Equal(t, "returns", headOf(list(t, near))["name"])
	got := f.ok(t, roleCurator, http.MethodPost, "/definition/merge", m{"from": "mcp:tag:retuns", "into": "mcp:tag:returns"})
	view := f.ok(t, roleReader, http.MethodGet, "/definition?ref="+q("mcp:tag:retuns"), nil)
	assert.Equal(t, "mcp:tag:returns", view["reference"], "the old link leads to the other one")
	history := list(t, f.ok(t, roleReader, http.MethodGet, "/definition/history?ref="+q("mcp:tag:returns"), nil)["changes"])
	assert.Equal(t, "merged", headOf(history)["what"])
	f.ok(t, roleCurator, http.MethodPost, "/put-back", m{"reference": "mcp:tag:returns", "change_id": got["change_id"], "everything": true})
	view = f.ok(t, roleReader, http.MethodGet, "/definition?ref="+q("mcp:tag:retuns"), nil)
	assert.Equal(t, "mcp:tag:retuns", view["reference"])
	f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPost, "/definition/merge", m{"from": "mcp:tag:returns", "into": "mcp:tag:returns"})
	assert.Nil(t, view["renamed_unseen"])

	f.ok(t, roleAdmin, http.MethodPost, "/definition/uses", m{"reference": "mcp:tag:retuns", "add": []string{f.other.String()}})
	assert.EqualValues(t, 1, f.ok(t, roleCurator, http.MethodGet, "/definition?ref="+q("mcp:tag:retuns"), nil)["renamed_unseen"], "a rename reaches it too")
	got = f.ok(t, roleAdmin, http.MethodPost, "/definition/merge", m{"from": "mcp:tag:retuns", "into": "mcp:tag:returns"})
	back := m{"reference": "mcp:tag:returns", "change_id": got["change_id"]}
	assert.Contains(t, f.refused(t, http.StatusConflict, roleCurator, http.MethodPost, "/put-back", back), "An administrator can do this")
	f.ok(t, roleAdmin, http.MethodPost, "/put-back", back)
	f.ok(t, roleCurator, http.MethodPost, "/definition/merge", m{"from": "mcp:tag:own", "into": "mcp:tag:returns"})

	f.audit.mu.Lock()
	defer f.audit.mu.Unlock()
	assert.Equal(t, "merge_tags", f.audit.events[len(f.audit.events)-1].Parameters["action"])
}
