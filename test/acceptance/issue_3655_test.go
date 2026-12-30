//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Issue #3655: the widget Waiting for you lists the kinds a person chose, and
// its number is of those kinds. GET /api/v1/portal/waiting takes kind more than
// once: total, kinds and unavailable are then of the chosen kinds alone, and a
// kind left out is neither listed nor counted. One kind keeps the numbers of
// all, which the Inbox's filter shows beside each kind.
//
// Wire forms: GET /api/v1/portal/waiting with kind absent, once and repeated as
// a query string, and limit as a number; it takes no body.

// asked3655 is the person's answer for the query.
func asked3655(t *testing.T, c *client, query string) (kinds []string, total float64, out map[string]any) {
	t.Helper()
	status, out := c.rest(http.MethodGet, "/api/v1/portal/waiting?limit=50"+query, http.NoBody)
	if status != http.StatusOK {
		t.Fatalf("reading what waits with %q: %d %v", query, status, out)
	}
	if _, ok := out["data"].([]any); !ok {
		t.Fatalf("data with %q is %v; want a list, never null", query, out["data"])
	}
	for _, e := range asList(out["data"]) {
		kinds = append(kinds, asString(e["kind"]))
	}
	slices.Sort(kinds)
	total, _ = out["total"].(float64)
	return kinds, total, out
}

// The kind insight is asked for as a page of an earlier release asks: nothing
// is listed or counted of it (#3600).
//
// TestIssue3655_TheNumberIsOfTheChosenKinds: a person with an approval, an
// access request, a thread and a mention waiting. All kinds named give the
// Inbox's number; two give two; one keeps the number of all; and a kind that
// is left out is not in the answer at all.
func TestIssue3655_TheNumberIsOfTheChosenKinds(t *testing.T) {
	w := newWorld2907(t, connect(t))
	_, inbox, _ := waiting2907(t, w.me.c)

	all := "&kind=approval&kind=access_request&kind=feedback&kind=mention&kind=validation&kind=insight"
	if kinds, total, _ := asked3655(t, w.me.c, all); total != inbox || len(kinds) != int(inbox) {
		t.Errorf("all kinds: %v of %v; want the Inbox's %v", kinds, total, inbox)
	}
	kinds, total, out := asked3655(t, w.me.c, "&kind=approval&kind=mention")
	if !slices.Equal(kinds, []string{"approval", "mention"}) || total != 2 {
		t.Errorf("approvals and mentions: %v of %v; want one of each, of 2", kinds, total)
	}
	counts, _ := out["kinds"].(map[string]any)
	for _, k := range []string{"access_request", "feedback", "validation", "insight"} {
		if _, there := counts[k]; there {
			t.Errorf("the numbers name %s, which was not chosen: %v", k, counts)
		}
	}
	if kinds, total, _ := asked3655(t, w.me.c, "&kind=mention"); !slices.Equal(kinds, []string{"mention"}) || total != inbox {
		t.Errorf("one kind: %v of %v; want the mention, and the number of all, %v", kinds, total, inbox)
	}
	// The number is of everything chosen, however few are listed.
	if status, few := w.me.c.rest(http.MethodGet, "/api/v1/portal/waiting?limit=1&kind=feedback&kind=mention&kind=approval", http.NoBody); status != http.StatusOK || len(asList(few["data"])) != 1 || few["total"] != float64(3) {
		t.Errorf("one of three: %d %v; want one row and a total of 3", status, few)
	}
}

// TestIssue3655_NobodySeesWhatWaitsForSomebodyElse: a colleague who asks for
// the same kinds is told of none of it.
func TestIssue3655_NobodySeesWhatWaitsForSomebodyElse(t *testing.T) {
	w := newWorld2907(t, connect(t))
	_, _, out := asked3655(t, w.peer, "&kind=approval&kind=access_request&kind=feedback&kind=mention")
	raw := asJSON(out)
	for _, id := range []string{w.appr, w.access, w.thread, w.mentionThread} {
		if strings.Contains(raw, id) {
			t.Errorf("the colleague's answer holds %s, which waits for another person", id)
		}
	}
}
