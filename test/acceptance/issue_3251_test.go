//go:build integration

package acceptance

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// Issue #3251: the Assets page's search also matches the words that start
// with what a person types, a whole-word match ranks above a prefix, every
// word typed narrows, typed punctuation is text, and a person sees and counts
// only what they can open. The 50,000-asset cost criterion is
// TestTypedSearch_RealDB_MedianGrowsAtMost20PercentAt50000
// (internal/portal/portalstore), which measures both statements on one
// database.
//
// Each asset carries a made-up word of this run, so the searches find only
// this run's assets by their words.
//
// Wire forms: the portal search route's q is a query string, sent plain, with
// quotes, ":", "*", "&" and "|", and URL-escaped by net/url; scope is "mine"
// and "all".

func word3251() string {
	b := make([]byte, 8)
	for i := range b {
		b[i] = byte('a' + rand.IntN(26)) // #nosec G404 -- a unique word for the run, not a secret
	}
	return "zx" + string(b)
}

func search3251(t *testing.T, c *client, q, scope string) ([]string, int) {
	t.Helper()
	status, page := c.rest(http.MethodGet, "/api/v1/portal/assets/search?"+url.Values{"q": {q}, "scope": {scope}, "limit": {"50"}}.Encode(), nil)
	if status != http.StatusOK {
		t.Fatalf("searching %q answered %d: %v", q, status, page)
	}
	ids := []string{}
	rows, _ := page["data"].([]any)
	for _, r := range rows {
		row, _ := r.(map[string]any)
		asset, _ := row["asset"].(map[string]any)
		ids = append(ids, fmt.Sprint(asset["id"]))
	}
	total, _ := page["total"].(float64)
	return ids, int(total)
}

type assets3251 struct{ word, revenue, margin, quart string }

func seed3251(t *testing.T, admin *client) assets3251 {
	t.Helper()
	w := word3251()
	save := func(name string) string {
		return saveAsset2502(t, admin, name+" "+w, "text/markdown", "# "+name+" "+w+"\n", nil)
	}
	return assets3251{word: w, revenue: save("Quarterly revenue"), margin: save("Quarterly margin"), quart: save("Quart measures")}
}

func TestIssue3251_TheStartOfAWordFindsTheAsset(t *testing.T) {
	admin := connect(t)
	a := seed3251(t, admin)
	if ids, _ := search3251(t, admin, "quart "+a.word[:5], "mine"); !slices.Contains(ids, a.revenue) {
		t.Errorf("quart and the start of the run's word did not list Quarterly revenue: %v", ids)
	}
	if ids, _ := search3251(t, admin, "revenue quart "+a.word, "mine"); !slices.Contains(ids, a.revenue) {
		t.Errorf("revenue quart did not list Quarterly revenue: %v", ids)
	}
	ids, _ := search3251(t, admin, "quart margin "+a.word, "mine")
	if !slices.Contains(ids, a.margin) || slices.Contains(ids, a.revenue) {
		t.Errorf("quart margin did not list only the asset holding both: %v (margin %s, revenue %s)", ids, a.margin, a.revenue)
	}
}

// TestIssue3251_AStartEndingInYFindsTheAsset holds #3582: English stemming
// reads a final y as i, and what a person has typed so far can end in one.
func TestIssue3251_AStartEndingInYFindsTheAsset(t *testing.T) {
	admin := connect(t)
	w := "zxby" + word3251()
	id := saveAsset2502(t, admin, "Physical inventory "+w, "text/markdown", "# Physical inventory "+w+"\n", nil)
	for _, q := range []string{"zxby " + w, "phy " + w, "phy inventory " + w} {
		if ids, _ := search3251(t, admin, q, "mine"); !slices.Contains(ids, id) {
			t.Errorf("searching %q did not list Physical inventory: %v", q, ids)
		}
	}
}

func TestIssue3251_AWholeWordRanksAboveItsStart(t *testing.T) {
	admin := connect(t)
	a := seed3251(t, admin)
	ids, _ := search3251(t, admin, "quart "+a.word, "mine")
	whole, start := slices.Index(ids, a.quart), slices.Index(ids, a.revenue)
	if whole < 0 || start < 0 || whole > start {
		t.Errorf("Quart measures (at %d) does not rank above Quarterly revenue (at %d): %v", whole, start, ids)
	}
}

func TestIssue3251_PunctuationIsReadAsText(t *testing.T) {
	admin := connect(t)
	a := seed3251(t, admin)
	for _, q := range []string{`"quart" ` + a.word, "quart: " + a.word, "quart* " + a.word, "quart & " + a.word, "quart | " + a.word, `'quart' ` + a.word + ` \`} {
		if ids, _ := search3251(t, admin, q, "mine"); !slices.Contains(ids, a.revenue) {
			t.Errorf("searching %q did not list Quarterly revenue: %v", q, ids)
		}
	}
}

func TestIssue3251_APersonSeesAndCountsOnlyWhatTheyCanOpen(t *testing.T) {
	admin := connect(t)
	a := seed3251(t, admin)
	analyst := connectAs(t, analystKey1892)
	if ids, total := search3251(t, analyst, "quart "+a.word, "all"); len(ids) != 0 || total != 0 {
		t.Errorf("a person who can open none of the assets was shown %v (total %d)", ids, total)
	}
	share2502(t, admin, a.revenue, "rachel.thompson@example.com", "viewer")
	ids, total := search3251(t, analyst, "quart "+a.word, "all")
	if !slices.Equal(ids, []string{a.revenue}) || total != 1 {
		t.Errorf("with one asset shared, the person was shown %v (total %d); want only %s, total 1", ids, total, a.revenue)
	}
}
