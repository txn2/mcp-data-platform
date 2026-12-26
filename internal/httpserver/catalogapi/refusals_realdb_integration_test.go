//go:build integration

package catalogapi

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/catalogcuration"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

type call struct {
	method, path string
	body         any
}

// curationReads are the reads of the curated catalog, of the tag "daily" and
// the table ds.
func (f *curated) curationReads() []call {
	tag, ds := q("mcp:tag:daily"), q(f.ds.String())
	return []call{
		{http.MethodGet, "/definitions/list?kind=tag", nil},
		{http.MethodGet, "/definitions/name-available?kind=tag&name=weekly", nil},
		{http.MethodGet, "/definition?ref=" + tag, nil},
		{http.MethodGet, "/definition/uses/list?ref=" + tag, nil},
		{http.MethodGet, "/definition/history?ref=" + tag, nil},
		{http.MethodGet, "/dataset?ref=" + ds, nil},
		{http.MethodGet, "/dataset/columns/list?ref=" + ds, nil},
		{http.MethodGet, "/tables/list", nil},
		{http.MethodGet, "/suggestions?what=headings", nil},
	}
}

// curationWrites are changes of them that could be made.
func (f *curated) curationWrites() []call {
	const tag = "mcp:tag:daily"
	return []call{
		{http.MethodPost, "/definitions", m{"kind": "tag", "name": "weekly"}},
		{http.MethodPut, "/definition", m{"reference": tag, "description": "Each night."}},
		{http.MethodPost, "/definition/uses", m{"reference": tag, "add": []string{f.ds.String()}}},
		{http.MethodPost, "/definition/merge", m{"from": tag, "into": "mcp:tag:nightly"}},
		{http.MethodDelete, "/definition?take_off=true&ref=" + q(tag), nil},
		{http.MethodPost, "/item", m{"reference": f.ds.String(), "aspect": "tags", "action": "add", "item": "daily"}},
		{http.MethodPost, "/put-back", m{"reference": tag, "change_id": "3f0e7a52-8a35-4d2c-9d38-0d8a4f1f7c11"}},
	}
}

func newCuratedTags(t *testing.T) *curated {
	t.Helper()
	f := newCurated(t)
	for _, tag := range []string{"daily", "nightly"} {
		f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "tag", "name": tag})
	}
	return f
}

func TestTheCuratedCatalogNeedsAPerson_RealDB(t *testing.T) {
	f := newCuratedTags(t)
	for _, c := range f.curationReads() {
		f.ok(t, roleReader, c.method, c.path, c.body)
		f.refused(t, http.StatusUnauthorized, "", c.method, c.path, c.body)
	}
}

// A failure is told in words for a person, without those of the database.
func TestAFailingDatabase_RealDB(t *testing.T) {
	const words = "the catalog could not be read or updated"
	t.Run("of the curation", func(t *testing.T) {
		f, gone := newCuratedTags(t), newCurated(t)
		require.NoError(t, gone.db.Close())
		f.fixture.mux = http.NewServeMux()
		New(Deps{
			Store: f.store, Curation: catalogcuration.New(gone.db), Audit: f.audit,
			Connections: func() []Connection { return []Connection{{"trino", "acme"}} },
			IsAdmin:     func([]string) bool { return true },
		}).Register(f.fixture.mux)
		f.audit.events = nil
		writes := f.curationWrites()
		for _, c := range append(f.curationReads(), writes...) {
			assert.Equal(t, words, f.refused(t, http.StatusInternalServerError, roleAdmin, c.method, c.path, c.body))
		}
		require.Len(t, f.audit.events, len(writes), "a change that failed is on record too")
		for _, e := range f.audit.events {
			assert.False(t, e.Success, "%v", e.Parameters)
		}
	})
	t.Run("of the catalog", func(t *testing.T) {
		f := newCuratedTags(t)
		require.NoError(t, f.db.Close())
		aspects := call{http.MethodPut, "/aspects", m{"reference": f.ds.String(), "aspects": m{"description": "Mine."}}}
		for _, c := range append(append(f.curationReads(), f.curationWrites()...), aspects) {
			assert.Equal(t, words, f.refused(t, http.StatusInternalServerError, roleCurator, c.method, c.path, c.body))
		}
	})
}

func TestWhatACurationReadRefuses_RealDB(t *testing.T) {
	f := newCuratedTags(t)
	const kinds = "kind is glossary_term, glossary_node, tag, domain or data_product"
	const reference = "reference is the one of a glossary entry, tag, domain or data product"
	for path, want := range map[string]string{
		"/definitions/list":                                   kinds,
		"/definitions/list?kind=tag&kind=dataset":             kinds,
		"/definitions/name-available?name=x":                  kinds,
		"/definition/uses/list?ref=" + q(f.ds.String()):       reference,
		"/definition/history?ref=daily":                       reference,
		"/definitions/list?kind=tag&sort=colour":              "",
		"/definition/uses/list?sort=colour&ref=mcp:tag:daily": "",
		"/dataset/columns/list?f.x=1&ref=" + q(f.ds.String()): "",
		"/dataset/columns/list?ref=receipts":                  "",
		"/tables/list?sort=colour":                            "",
	} {
		said := f.refused(t, http.StatusBadRequest, roleReader, http.MethodGet, path, nil)
		assert.NotEmpty(t, said, path)
		if want != "" {
			assert.Equal(t, want, said, path)
		}
	}
	for _, path := range []string{"/definition/uses/list?ref=mcp:tag:none", "/definition/history?ref=mcp:tag:none", "/dataset/columns/list?ref=mcp:tag:daily"} {
		f.refused(t, http.StatusNotFound, roleReader, http.MethodGet, path, nil)
	}
}

func TestWhatACurationWriteRefuses_RealDB(t *testing.T) {
	f := newCuratedTags(t)
	const daily, none = "mcp:tag:daily", "mcp:tag:none"
	ds := f.ds.String()
	before := list(t, f.ok(t, roleReader, http.MethodGet, "/definitions/list?kind=tag", nil)["items"])
	f.audit.events = nil

	for _, c := range append(f.curationWrites(), call{http.MethodPut, "/aspects", nil}) {
		if c.method == http.MethodDelete {
			continue
		}
		assert.Contains(t, f.refused(t, http.StatusBadRequest, roleCurator, c.method, c.path, m{"colour": "red"}), "invalid request body", c.path)
	}
	many := make([]string, catalogcuration.MaxPutOn+1)
	for i := range many {
		many[i] = catalog.DatasetRef("trino", "acme", "hive", "sales", fmt.Sprint("t", i)).String()
	}
	for _, uses := range []m{{"reference": daily}, {"reference": daily, "add": many}, {"reference": daily, "add": many[:30], "remove": many[30:]}} {
		assert.Equal(t, "select between 1 and 50 tables or columns", f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPost, "/definition/uses", uses))
	}
	assert.Equal(t, "aspects is required", f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPut, "/aspects", m{"reference": ds}))
	assert.Equal(t, "select a person", f.refused(t, http.StatusBadRequest, roleCurator, http.MethodPost, "/item",
		m{"reference": ds, "aspect": "owners", "action": "add", "item": "dana@example.com"}))
	for _, c := range []call{
		{http.MethodPost, "/item", m{"reference": "receipts", "aspect": "tags", "action": "add", "item": "x"}},
		{http.MethodPut, "/aspects", m{"reference": "receipts", "aspects": m{"tags": []string{"x"}}}},
		{http.MethodPost, "/put-back", m{"reference": "receipts", "change_id": "x"}},
		{http.MethodPut, "/aspects", m{"reference": ds, "aspects": m{"colour": "red"}}},
	} {
		f.refused(t, http.StatusBadRequest, roleCurator, c.method, c.path, c.body)
	}
	for _, c := range []call{
		{http.MethodPost, "/definition/uses", m{"reference": none, "add": []string{ds}}},
		{http.MethodPost, "/definition/merge", m{"from": none, "into": daily}},
		{http.MethodPost, "/definition/merge", m{"from": daily, "into": none}},
		{http.MethodDelete, "/definition?take_off=true&ref=" + none, nil},
		{http.MethodPost, "/put-back", m{"reference": daily, "change_id": "3f0e7a52-8a35-4d2c-9d38-0d8a4f1f7c11"}},
	} {
		f.refused(t, http.StatusNotFound, roleCurator, c.method, c.path, c.body)
	}
	assert.Equal(t, before, list(t, f.ok(t, roleReader, http.MethodGet, "/definitions/list?kind=tag", nil)["items"]))
	for _, e := range f.audit.events {
		assert.False(t, e.Success, "%v", e.Parameters)
	}
}

func TestADomainIsForWholeTables_RealDB(t *testing.T) {
	f := newCurated(t)
	domain := func(name string) string {
		return str(f.ok(t, roleCurator, http.MethodPost, "/definitions", m{"kind": "domain", "name": name})["reference"])
	}
	sales, money := domain("Sales"), domain("Money")
	column := catalog.ColumnRef(f.ds, "id").String()
	got := f.ok(t, roleCurator, http.MethodPost, "/definition/uses", m{"reference": sales, "add": []string{f.ds.String(), column}})
	assert.Equal(t, []any{m{"reference": column, "reason": "This action applies to tables only."}}, got["skipped"])

	f.ok(t, roleCurator, http.MethodPost, "/definition/uses", m{"reference": money, "add": []string{f.ds.String()}})
	assert.EqualValues(t, 0, f.ok(t, roleReader, http.MethodGet, "/definition/uses/list?ref="+q(sales), nil)["total"], "a table is in one domain")
	history := f.ok(t, roleReader, http.MethodGet, "/definition/history?ref="+q(money), nil)
	assert.Equal(t, "Sales", history["names"].(m)[sales], "the domain it came from has its name")
}

// A step an administrator kept does not reach further than the person does
// when it is used.
func TestAnUndoReachesWhatThePersonReachesNow_RealDB(t *testing.T) {
	f := newCuratedTags(t)
	f.ok(t, roleAdmin, http.MethodPost, "/definition/uses", m{"reference": "mcp:tag:daily", "add": []string{f.ds.String(), f.other.String()}})
	ticket, _ := f.ok(t, roleAdmin, http.MethodDelete, "/definition?take_off=true&ref="+q("mcp:tag:daily"), nil)["undo"].(m)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/portal/undo/"+str(ticket["id"]), bytes.NewReader(nil))
	req = req.WithContext(portal.ContextWithUser(req.Context(), &portal.User{UserID: "admin-id", Email: roleAdmin + "@example.com", Roles: []string{roleCurator}}))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	f.refused(t, http.StatusNotFound, roleAdmin, http.MethodGet, "/definition?ref="+q("mcp:tag:daily"), nil)

	status, _ := f.do(t, roleAdmin, http.MethodPost, "/api/v1/portal/undo/"+str(ticket["id"]), nil)
	assert.Equal(t, http.StatusOK, status, "it is still there for an administrator")
	assert.EqualValues(t, 2, f.ok(t, roleAdmin, http.MethodGet, "/definition/uses/list?ref="+q("mcp:tag:daily"), nil)["total"])
}
