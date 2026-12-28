//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// Acceptance for #3668: the Sites widget of Home lists a person's websites with
// their address and state, those with a problem on request, and the requests
// where the platform counts them.
//
// Wire forms: GET /api/v1/portal/sites/list takes f.owner, f.attention, sort,
// q and per_page as strings in its query; POST .../domains/add takes a JSON
// object of strings.

const list3668 = "/api/v1/portal/sites/list?"

func sites3668(t *testing.T, c *client, query string) []map[string]any {
	t.Helper()
	return rows(t, c.got(list3668+query), "items")
}

func names3668(items []map[string]any) []string {
	out := []string{}
	for _, row := range items {
		out = append(out, asString(row["name"]))
	}
	return out
}

func TestIssue3668_ADomainProblemNeedsAttention(t *testing.T) {
	good := site3378(t, "acc3668a-", map[string]string{"index.html": "<h1>One</h1>"})
	bad := site3378(t, "acc3668b-", map[string]string{"index.html": "<h1>Two</h1>"})
	bad.ok3378(t, bad.key, http.MethodPost, "/domains/add", map[string]any{"hostname": bad.name + ".example.test", "environment": "prod"})
	c := connectAs(t, keyOwner2604)
	awaited(t, "the site with a domain that leads nowhere needs attention", func() bool {
		return slices.Contains(names3668(sites3668(t, c, "f.attention=yes&per_page=200")), bad.name)
	})
	items := sites3668(t, c, "f.attention=yes&q=acc3668&per_page=200")
	if slices.Contains(names3668(items), good.name) {
		t.Errorf("a site without a problem needs attention: %v", names3668(items))
	}
	row := named(items, "name", bad.name)
	if status := rows(t, row, "status"); len(status) == 0 || status[0]["kind"] != "domain" {
		t.Errorf("the most serious thing is not the domain: %v", row)
	}
}

func TestIssue3668_APersonsOwnSitesInBothOrders(t *testing.T) {
	first := site3378(t, "acc3668x-", map[string]string{"index.html": "<h1>One</h1>"})
	second := site3378(t, "acc3668y-", map[string]string{"index.html": "<h1>Two</h1>"})
	owner, peer := connectAs(t, keyOwner2604), connectAs(t, keyPeer2604)
	mine := "f.owner=" + url.QueryEscape(devOwnerEmail) + "&q=acc3668&per_page=200"
	byName := names3668(sites3668(t, owner, mine+"&sort=name"))
	if a, b := slices.Index(byName, first.name), slices.Index(byName, second.name); a < 0 || b < 0 || a > b {
		t.Errorf("by name: %v", byName)
	}
	items := sites3668(t, owner, mine+"&sort=-requests")
	last := -1
	counted := 0
	for _, row := range items {
		if row["requests_24h"] == nil {
			continue
		}
		counted++
		if n := number2588(row["requests_24h"]); last >= 0 && n > last {
			t.Errorf("most requests first: %d stands after %d", n, last)
		} else {
			last = n
		}
	}
	if counted != 0 && counted != len(items) {
		t.Errorf("requests are told for %d of %d sites", counted, len(items))
	}
	if counted == 0 && !slices.Equal(names3668(items), byName) {
		t.Errorf("where requests are not counted, the order is not the one by name: %v", names3668(items))
	}
	for _, query := range []string{"q=acc3668", "f.owner=" + url.QueryEscape(devOwnerEmail)} {
		if got := names3668(sites3668(t, peer, query+"&per_page=200")); slices.Contains(got, first.name) {
			t.Errorf("someone it is not shared with is told of it: %v", got)
		}
	}
}
