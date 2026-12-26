//go:build integration

package pages_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/pages"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// refused is the sentence of a request that was not done.
func (s *site) refused(want int, user, method, path, body string) string {
	s.t.Helper()
	var out struct {
		Detail string `json:"detail"`
	}
	require.Equal(s.t, want, s.ask(user, method, path, body, &out), "%s %s", method, path)
	return out.Detail
}

var everyRoute = []struct{ method, path, body string }{
	{http.MethodGet, "/list", ""},
	{http.MethodGet, "/trash/list", ""},
	{http.MethodGet, "/similar?title=Sales", ""},
	{http.MethodGet, "/sale/place", ""},
	{http.MethodGet, "/sale/facts", ""},
	{http.MethodGet, "/sale/versions/list", ""},
	{http.MethodGet, "/sale/versions/1", ""},
	{http.MethodPost, "/sale/confirm", ""},
	{http.MethodPost, "/sale/restore", ""},
	{http.MethodPost, "/sale/refs", `{"add":["mcp:knowledge_page:old"]}`},
}

func TestEveryRouteNeedsAPerson_RealDB(t *testing.T) {
	s := open(t)
	for _, r := range everyRoute {
		assert.Equal(t, http.StatusUnauthorized, s.ask("", r.method, base+r.path, r.body, nil), "%s %s", r.method, r.path)
	}
	_, f := s.facts("ann", "sale")
	assert.Nil(t, f.ConfirmedAt)
}

// A failure is told in words for a person, without those of the database.
func TestAFailingDatabase_RealDB(t *testing.T) {
	s := open(t)
	require.NoError(t, s.db.Close())
	for _, r := range everyRoute {
		assert.Equal(t, "the knowledge pages could not be read",
			s.refused(http.StatusInternalServerError, "ann", r.method, base+r.path, r.body))
	}
}

func TestAFilterThatIsNotThere_RealDB(t *testing.T) {
	s := open(t)
	for _, path := range []string{"/sale/place?sort=body", "/trash/list?sort=body", "/trash/list?f.deleted=whenever", "/sale/place?f.updated=whenever"} {
		assert.NotEmpty(t, s.refused(http.StatusBadRequest, "ann", http.MethodGet, base+path, ""), path)
	}
}

func TestSearchWithoutAWord_RealDB(t *testing.T) {
	s := open(t)
	s.page("faq", "Which day? This one", "Text.", `[]`, "ann@example.com", "1 day")
	_, ids := s.list("ann", "q=%3F")
	assert.Equal(t, []string{"faq"}, ids, "a sign is looked for in the title")
	_, ids = s.list("ann", "q=%21%21")
	assert.Empty(t, ids)
}

func TestTheVendorsName_RealDB(t *testing.T) {
	s := open(t)
	label := func() string {
		all, _ := s.list("ann", "")
		for _, v := range all.Filters["from"] {
			if v.Value == "vendor:c1" {
				return v.Label
			}
		}
		return "no such value"
	}
	assert.Equal(t, "c1", label(), "a vendor without a name goes by its catalog")
	s.exec(`INSERT INTO api_catalogs (id, name, display_name) VALUES ('c1','vectorline','Vectorline API')`)
	s.exec(`INSERT INTO api_catalog_knowledge (catalog_id, url, vendor_name) VALUES ('c1','https://vendor.example.com/k.zip','Vectorline')`)
	assert.Equal(t, "Vectorline", label())
	_, f := s.facts("ben", "vend")
	assert.Equal(t, pages.Facts{State: "closed", From: "vendor:c1", Vendor: "Vectorline"}, f)
}

func TestAHiddenPageWhosePlaceIsTaken_RealDB(t *testing.T) {
	s := open(t)
	s.exec(`UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'built'`)
	s.page("mine", "Our own start", "Read this first.", `[]`, "ann@example.com", "1 day")
	s.exec(`UPDATE portal_knowledge_pages SET slug = 'built' WHERE id = 'mine'`)
	assert.Equal(t, http.StatusForbidden, s.ask("ben", http.MethodPost, base+"/built/restore", "", nil))
	assert.Equal(t, "somebody wrote a page of their own in place of this one, so this one cannot be brought back",
		s.refused(http.StatusConflict, "ann", http.MethodPost, base+"/built/restore", ""))
	assert.Zero(t, s.refreshed, "the release does not write a page that stays hidden")
	_, f := s.facts("ann", "built")
	assert.Equal(t, "hidden", f.State)
	_, f = s.facts("ann", "mine")
	assert.Equal(t, "live", f.State)
}

func TestConfirmAPageDeletedMeanwhile_RealDB(t *testing.T) {
	s := open(t)
	require.NoError(t, testdb.Meanwhile(t, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE id = 'old'`)
		return err
	}, func() error {
		if code := s.ask("ann", http.MethodPost, base+"/old/confirm", "", nil); code != http.StatusNotFound {
			return fmt.Errorf("status %d", code)
		}
		return nil
	}))
	_, f := s.facts("ann", "old")
	assert.Nil(t, f.ConfirmedAt)
}

// Who may no longer change a page does not take a confirmation of it back.
func TestAnUndoEndsWithTheRightToThePage_RealDB(t *testing.T) {
	s := open(t)
	var out struct {
		Undo undo.Ticket `json:"undo"`
	}
	require.Equal(t, http.StatusOK, s.ask("cy", http.MethodPost, base+"/old/confirm", "", &out))
	s.exec(`UPDATE portal_knowledge_pages SET project_id = 'p1' WHERE id = 'old'`)
	assert.Equal(t, http.StatusForbidden, s.ask("cy", http.MethodPost, "/api/v1/portal/undo/"+out.Undo.ID, "", nil))
	_, f := s.facts("cy", "old")
	assert.Equal(t, "cy@example.com", f.ConfirmedBy)
}

func TestMoreReferencesThanAPageTakes_RealDB(t *testing.T) {
	s := open(t)
	held := func() (n int) {
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM knowledge_page_entity_refs WHERE page_id = 'sale'`).Scan(&n))
		return n
	}
	urns := func(from, n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("mcp:knowledge_page:n%d", from+i)
		}
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		return string(raw)
	}
	s.exec(`INSERT INTO portal_knowledge_pages (id, slug, title, summary, body, tags, created_by, updated_by)
		SELECT 'n' || i, 'n' || i, 'Note ' || i, '', '', '[]', 'x', 'x' FROM generate_series(0, 101) i`)
	const most = "a page can be given at most 100 references"
	path := base + "/sale/refs"
	assert.Equal(t, most, strings.TrimSpace(s.refused(http.StatusBadRequest, "ann", http.MethodPost, path, `{"add":`+urns(0, 101)+`}`)))
	assert.Zero(t, held())
	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodPost, path, `{"add":`+urns(0, 100)+`}`, nil))
	assert.Equal(t, most, s.refused(http.StatusConflict, "ann", http.MethodPost, path, `{"add":`+urns(100, 1)+`}`))
	assert.Equal(t, 100, held())
	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodPost, path, `{"add":`+urns(100, 1)+`,"remove":`+urns(0, 1)+`}`, nil), "one goes for one that comes")
	assert.Equal(t, 100, held())
	require.Equal(t, http.StatusOK, s.ask("ann", http.MethodPost, path, `{"add":`+urns(100, 1)+`}`, nil), "one that is there already is no more")
}
