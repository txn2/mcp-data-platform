//go:build integration

package insights_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/insights"

	knowledge "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// everyRoute is every route of insights, with a body it accepts.
var everyRoute = []struct{ method, path, body string }{
	{http.MethodGet, "/list?of=everyone", ""},
	{http.MethodGet, "/i1", ""},
	{http.MethodGet, "/i1/place?of=review", ""},
	{http.MethodGet, "/i1/tables", ""},
	{http.MethodGet, "/i1/pages", ""},
	{http.MethodPut, "/i1", `{"text":"The amount is before tax."}`},
	{http.MethodPost, "/i1/take-back", ""},
	{http.MethodPost, "/i1/decision", `{"decision":"approve"}`},
	{http.MethodPost, "/bulk", `{"action":"approve","ids":["i1"]}`},
}

func TestWithoutASignIn_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "1 day")
	for _, route := range everyRoute {
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, httptest.NewRequest(route.method, base+route.path, strings.NewReader(route.body)))
		assert.Equal(t, http.StatusUnauthorized, w.Code, "%s %s", route.method, route.path)
		assert.NotContains(t, w.Body.String(), "before tax")
	}
	var one item
	require.Equal(t, http.StatusOK, s.get("lena", "/i1", &one))
	assert.Equal(t, insights.Waiting, one.Status, "nothing was decided")
}

// A database that does not answer is said in plain words, without its own.
func TestWhenTheDatabaseFails_RealDB(t *testing.T) {
	s := open(t)
	s.exec(`ALTER TABLE memory_records RENAME TO gone`)
	for _, route := range everyRoute {
		var p problem
		assert.Equal(t, http.StatusInternalServerError, s.send("lena", route.method, base+route.path, "", route.body, &p), "%s %s", route.method, route.path)
		assert.Equal(t, "Something went wrong. No changes were made.", p.Detail)
	}
}

func TestWhatIsAskedWrongly_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "lena", "The amount is before tax.", "1 day", receipts)
	many := make([]string, 501)
	for i := range many {
		many[i] = "i" + strconv.Itoa(i)
	}
	tooMany, err := json.Marshal(many)
	require.NoError(t, err)
	tables, err := json.Marshal(many[:11])
	require.NoError(t, err)
	for _, c := range []struct{ method, path, body, says string }{
		{http.MethodPut, "/i1", `text`, "the request must be JSON with text, kind and tables"},
		{http.MethodPut, "/i1", `{"tables":` + string(tables) + `}`, "An insight can refer to up to 10 tables."},
		{http.MethodPost, "/i1/decision", `approve`, "the request must be JSON with decision, note and replaced_by"},
		{http.MethodPost, "/i1/decision", `{"decision":"apply"}`, "The decision must be approve, decline or outdated."},
		{http.MethodPost, "/i1/decision", `{"decision":"decline","note":"` + strings.Repeat("ä", 2001) + `"}`, "The reason can have up to 2,000 characters."},
		{http.MethodPost, "/bulk", `["i1"]`, "the request must be JSON with action, ids and args"},
		{http.MethodPost, "/bulk", `{"action":"outdated","ids":["i1"]}`, "unknown action outdated: use approve or decline"},
		{http.MethodPost, "/bulk", `{"action":"approve","ids":[]}`, "ids names from 1 to 500 insights"},
		{http.MethodPost, "/bulk", `{"action":"approve","ids":` + string(tooMany) + `}`, "ids names from 1 to 500 insights"},
	} {
		var p problem
		assert.Equal(t, http.StatusBadRequest, s.send("lena", c.method, base+c.path, "", c.body, &p), c.says)
		assert.Equal(t, c.says, p.Detail)
	}
	for _, path := range []string{"/list?sort=color", "/i1/place?sort=color"} {
		var p problem
		assert.Equal(t, http.StatusBadRequest, s.get("lena", path, &p), path)
		assert.Contains(t, p.Detail, `this list has no order "color"`)
	}
	var one item
	require.Equal(t, http.StatusOK, s.get("lena", "/i1", &one))
	assert.Equal(t, insights.Waiting, one.Status)
	assert.Equal(t, receipts, one.Tables[0].Reference)
	assert.Equal(t, http.StatusOK, s.send("lena", http.MethodPost, base+"/i1/decision", "", `{"decision":"decline","note":"`+strings.Repeat("ä", 2000)+`"}`, nil))
}

// What an insight is about can be corrected with its table left in, which
// nobody has to reach again, and what is no table stays.
func TestCorrectKeepsWhatIsThere_RealDB(t *testing.T) {
	s := open(t)
	term := "mcp:glossary_term:sale"
	s.found("i1", "priya", "Salaries are paid on the 25th.", "1 day", secret, term)
	var one item
	require.Equal(t, http.StatusOK, s.send("priya", http.MethodPut, base+"/i1", "", `{"tables":["`+secret+`","`+secret+`"]}`, &one))
	require.Len(t, one.Tables, 1)
	assert.Equal(t, secret, one.Tables[0].Reference)
	kept, err := s.store.Get(t.Context(), "i1")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{term, secret}, kept.EntityURNs)

	require.NoError(t, s.store.UpdateStatus(t.Context(), "i1", knowledge.StatusApproved, "lena@example.com", ""))
	var p problem
	assert.Equal(t, http.StatusConflict, s.send("priya", http.MethodPut, base+"/i1", "", `{"text":"Salaries are paid on the 26th."}`, &p))
	assert.Equal(t, "A reviewer has already approved it, so it cannot be changed.", p.Detail)
}

// Who found an insight reads what happened to it when it can no longer be
// changed. A note that replaced it is no reviewer's decision, also when there
// was a review before, and is named to who may open it.
func TestWhyItCanNoLongerBeChanged_RealDB(t *testing.T) {
	for stands, c := range map[string]struct{ status, meta, why string }{
		"approved":            {"active", `{"insight_status":"approved","reviewed_by":"lena@example.com"}`, "A reviewer has already approved it"},
		"applied":             {"active", `{"insight_status":"applied","reviewed_by":"lena@example.com"}`, "It has already been added to a page or the catalog"},
		"marked as outdated":  {"superseded", `{"insight_status":"superseded","reviewed_by":"lena@example.com","superseded_by":"mcp:insight:own"}`, "A reviewer has already marked it as outdated"},
		"outdated, no reason": {"superseded", `{"insight_status":"superseded","reviewed_by":"lena@example.com","superseded_by":""}`, "A reviewer has already marked it as outdated"},
		"nobody wrote why":    {"superseded", `{}`, "It is already outdated"},
		"replaced by own":     {"superseded", `{"insight_status":"superseded","superseded_by":"own"}`, "It was replaced by another insight, “The amount includes tax since May”"},
		"reviewed before":     {"superseded", `{"insight_status":"superseded","superseded_by":"own","reviewed_by":"lena@example.com"}`, "It was replaced by another insight, “The amount includes tax since May”"},
		"replaced by other":   {"superseded", `{"insight_status":"superseded","superseded_by":"other"}`, "It was replaced by another insight"},
		"replaced by deleted": {"superseded", `{"insight_status":"superseded","superseded_by":"gone"}`, "It was replaced by another insight"},
	} {
		t.Run(stands, func(t *testing.T) {
			s := open(t)
			s.found("i1", "priya", "The amount is before tax.", "3 days")
			s.found("own", "priya", "The amount includes tax since May. Ask finance.", "1 day")
			s.found("other", "jordan", "Salaries are paid on the 25th.", "1 day")
			s.exec(`UPDATE memory_records SET status = $1, metadata = metadata || $2::jsonb WHERE id = 'i1'`, c.status, c.meta)
			var p problem
			assert.Equal(t, http.StatusConflict, s.send("priya", http.MethodPut, base+"/i1", "", `{"text":"The amount is after tax."}`, &p))
			assert.Equal(t, c.why+", so it cannot be changed.", p.Detail)
			assert.Equal(t, http.StatusConflict, s.send("priya", http.MethodPost, base+"/i1/take-back", "", "", &p))
			assert.Equal(t, c.why+", so it cannot be withdrawn.", p.Detail)
			assert.Equal(t, http.StatusNotFound, s.send("jordan", http.MethodPost, base+"/i1/take-back", "", "", &p), "somebody else's")
			var one item
			require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
			assert.Equal(t, strings.HasPrefix(c.why, "It was replaced") || c.meta == `{}`, one.Decision == nil, "the page names a reviewer only for a review")
		})
	}
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "3 days")
	require.NoError(t, s.store.UpdateStatus(t.Context(), "i1", knowledge.StatusRejected, "lena@example.com", "No."))
	var p problem
	assert.Equal(t, http.StatusConflict, s.send("priya", http.MethodPost, base+"/i1/take-back", "", "", &p))
	assert.Equal(t, "A reviewer has already declined it, so it cannot be withdrawn.", p.Detail)
}

func TestSorts_RealDB(t *testing.T) {
	s := open(t)
	s.found("a", "priya", "Zebra stores close early.", "3 days", stores)
	s.found("b", "jordan", "Amounts are before tax.", "2 days", receipts)
	s.found("c", "jordan", "Many stores open late.", "1 day")
	s.found("d", "jordan", "Orders come in at night.", "1 day")
	s.exec(`UPDATE memory_records SET created_at = (SELECT created_at FROM memory_records WHERE id = 'c') WHERE id = 'd'`)
	s.exec(`UPDATE memory_records SET category = 'usage_guidance', confidence = 'low' WHERE id = 'a'`)
	s.exec(`UPDATE memory_records SET category = 'enhancement', confidence = 'medium' WHERE id = 'c'`)
	s.exec(`UPDATE memory_records SET category = 'general' WHERE id = 'd'`)
	require.NoError(t, s.store.UpdateStatus(t.Context(), "a", knowledge.StatusApproved, "priya@example.com", ""))
	require.NoError(t, s.store.UpdateStatus(t.Context(), "b", knowledge.StatusRejected, "jordan@example.com", "No."))
	for sort, want := range map[string]string{
		"":            "c d b a", // of one moment, always in the same order
		"name":        "b c d a",
		"-name":       "a d c b",
		"status":      "c d a b", // as they go through the review, not by the alphabet
		"kind":        "b c d a",
		"sure":        "d b c a", // the surest first
		"found":       "a b c d",
		"reviewed_by": "c d b a",
		"table":       "b a c d", // those without one last
	} {
		var page insights.Page
		require.Equal(t, http.StatusOK, s.get("lena", "/list?of=everyone&sort="+sort, &page), sort)
		if sort == "sure" {
			// b and d are as sure as each other.
			assert.ElementsMatch(t, []string{"b", "d"}, ids(page)[:2])
			assert.Equal(t, []string{"c", "a"}, ids(page)[2:])
			continue
		}
		assert.Equal(t, want, strings.Join(ids(page), " "), sort)
	}
}

// An insight that a newer note replaced while it waited is outdated: nobody is
// asked to review it. One whose status nobody wrote down waits.
func TestWhereAnOldOneStands_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "3 days")
	s.found("i2", "priya", "The amount includes tax.", "2 days")
	s.exec(`UPDATE memory_records SET status = 'superseded' WHERE id = 'i1'`)
	s.exec(`UPDATE memory_records SET metadata = metadata - 'insight_status' WHERE id = 'i2'`)
	var page insights.Page
	require.Equal(t, http.StatusOK, s.get("lena", "/list?of=everyone", &page))
	require.Equal(t, []string{"i2", "i1"}, ids(page))
	assert.Equal(t, insights.Waiting, page.Items[0].Status)
	assert.Equal(t, insights.Outdated, page.Items[1].Status)
	assert.Equal(t, 1, page.Waiting.Count)
}

// How long a review takes is counted from when a declined insight was sent
// again.
func TestDecidedSoonAfterItWasSentAgain_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "1 day")
	for _, id := range []string{"d1", "d2", "d3"} {
		s.found(id, "priya", "This was decided before.", "60 days")
		s.exec(`UPDATE memory_records SET metadata = metadata || '{"insight_status":"approved","reviewed_at":"2026-06-10T00:00:00Z"}', created_at = '2026-04-01' WHERE id = $1`, id)
	}
	var one item
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.False(t, one.DecidedSoon)
	s.exec(`UPDATE memory_records SET metadata = metadata || '{"sent_at":"2026-06-08T00:00:00Z"}' WHERE id LIKE 'd%'`)
	one = item{}
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.True(t, one.DecidedSoon)
}

func TestTablesAndPagesNobodyMayRead_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "Adding up receipts is slow.", "1 day", receipts)
	s.rows[receipts] = 41
	assert.Equal(t, http.StatusNotFound, s.get("jordan", "/i1/tables", nil))
	assert.Equal(t, http.StatusNotFound, s.get("lena", "/none/pages", nil))
	var place listquery.Place
	require.Equal(t, http.StatusOK, s.get("jordan", "/i1/place", &place))
	assert.Equal(t, listquery.Place{}, place, "it is in no list of his, and not said to be in another")
	var now insights.Tables
	require.Equal(t, http.StatusOK, s.get("lena", "/i1/tables", &now))
	assert.Nil(t, now.Different, "a text without a number says nothing different")

	// A part above the first heading is the page's beginning.
	s.related = &knowledge.CandidateReview{
		Pages:    map[string][]knowledge.CandidatePage{"i1": {{ID: "kp1", Title: "How we count a sale", Section: "s0"}}},
		Sections: []knowledge.PageSection{{Key: "s0", PageID: "kp1", Text: "It counts when it is paid.\nNot before.", Truncated: true}},
	}
	var pages struct{ Items []insights.RelatedPage }
	require.Equal(t, http.StatusOK, s.get("lena", "/i1/pages", &pages))
	require.Len(t, pages.Items, 1)
	assert.Empty(t, pages.Items[0].Heading)
	assert.Equal(t, "It counts when it is paid.\nNot before.", pages.Items[0].Text)
	assert.True(t, pages.Items[0].Cut)

	s.unrelated = errors.New("the index at 10.0.0.7 is down")
	var p problem
	assert.Equal(t, http.StatusInternalServerError, s.get("lena", "/i1/pages", &p))
	assert.Equal(t, "Something went wrong. No changes were made.", p.Detail)
}

// What was replaced by a page that is gone has no name for it.
func TestReplacedByAPageThatIsGone_RealDB(t *testing.T) {
	s := open(t)
	s.found("i1", "priya", "The amount is before tax.", "3 days")
	s.exec(`UPDATE memory_records SET status = 'superseded', metadata = metadata || '{"insight_status":"superseded","superseded_by":"mcp:knowledge_page:none"}' WHERE id = 'i1'`)
	var one item
	require.Equal(t, http.StatusOK, s.get("priya", "/i1", &one))
	assert.Equal(t, &insights.Replacement{}, one.ReplacedBy)
}
