//go:build integration

package acceptance

import (
	"net/http"
	"slices"
	"testing"
)

// Issue #3659: the widget Favorites of Home lists what a person starred, of the
// kinds they chose, the last starred first or by name, and no more than the
// chosen number. A star taken off is off the list at the next read.
//
// Wire forms: GET /api/v1/portal/favorites takes kind absent, once and
// repeated, sort as added or name and limit as a number, all in the query; PUT
// and DELETE take kind and id in the path.

func TestIssue3659_KindsOrderAndNumber(t *testing.T) {
	c := connectAs(t, devOwnerAPIKey)
	// Those starred by the rest of the run stand between them: only the order of these counts.
	mark := func(kind, id string) string {
		c.does(http.StatusNoContent, http.MethodPut, favorites3654+"/"+kind+"/"+id, "", nil)
		t.Cleanup(func() { c.rest(http.MethodDelete, favorites3654+"/"+kind+"/"+id, http.NoBody) })
		return kind + " " + id
	}
	word := nonce("")
	zed := mark("project", project2892(t, c, "Zed "+word, ""))
	page := mark("page", c.page("Beta "+word, "How we count."))
	able := mark("project", project2892(t, c, "Able "+word, ""))
	mine := func(query string) []string {
		got, _ := list3654(t, c, favorites3654+"?limit=200"+query)
		return slices.DeleteFunc(got, func(is string) bool { return is != zed && is != page && is != able })
	}
	for query, want := range map[string][]string{
		"":                                  {able, page, zed},
		"&sort=added":                       {able, page, zed},
		"&sort=name":                        {able, page, zed},
		"&kind=project":                     {able, zed},
		"&kind=project&sort=name":           {able, zed},
		"&kind=page&kind=project&sort=name": {able, page, zed},
		"&kind=page":                        {page},
		"&kind=asset":                       {},
	} {
		if got := mine(query); !slices.Equal(got, want) {
			t.Errorf("with %q: %v, want %v", query, got, want)
		}
	}
	// Starred last, and in the middle by name.
	early := mark("project", project2892(t, c, "Mid "+word, ""))
	if got, _ := list3654(t, c, favorites3654+"?limit=2"); !slices.Equal(got, []string{early, able}) {
		t.Errorf("the last two: %v", got)
	}
	if got, _ := list3654(t, c, favorites3654+"?limit=200&sort=name&kind=project"); slices.Index(got, able) > slices.Index(got, early) || slices.Index(got, early) > slices.Index(got, zed) {
		t.Errorf("by name: %v", got)
	}

	c.does(http.StatusNoContent, http.MethodDelete, favorites3654+"/project/"+able[len("project "):], "", nil)
	if got := mine(""); !slices.Equal(got, []string{page, zed}) {
		t.Errorf("after a star was taken off: %v", got)
	}
	for _, query := range []string{"?sort=opened", "?kind=table"} {
		if status, _ := c.rest(http.MethodGet, favorites3654+query, http.NoBody); status != http.StatusBadRequest {
			t.Errorf("%s answers %d; want 400", query, status)
		}
	}
}
