//go:build integration

package acceptance

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// Acceptance for #3734: a search of a list of things finds an owner by name or
// by the address before the @, never everybody at one domain, and the thing
// that is called what was typed is first. The Sites criteria list 60 sites at
// example.com, one of them called example, on a platform of their own; the
// domain that sites share is asked for on the development stack, where a site
// is published on it.
//
// What a person sees is the Sites page (ui/src/pages/sites). That the rows
// change within 100 ms of the last key with 200 sites is a measurement in a
// browser, of the page.
//
// Wire forms: GET /api/v1/portal/sites/list takes q, sort, group, per_page and
// f.<field> as strings in its query, and the lists of applications,
// automations, assets and collections take q and per_page.

const portal3734 = "/api/v1/portal"

// list3734 is a list as c's portal reads it.
func list3734(t *testing.T, c *client, path string, query url.Values) map[string]any {
	t.Helper()
	query.Set("per_page", "200")
	status, out := c.rest(http.MethodGet, portal3734+path+"?"+query.Encode(), http.NoBody)
	want2559(t, "listing "+path+" with "+query.Encode(), status, http.StatusOK, out)
	return out
}

// withFiles3734 is the portal with a store for files, which sites need. Its bucket
// does not exist: nothing here has a file, and the dev stack's own are another
// platform's.
func withFiles3734() string {
	return `portal:
  enabled: true
  s3_connection: acc-3734
  s3_bucket: acceptance-3734
toolkits:
  s3:
    enabled: true
    instances:
      acc-3734:
        enabled: true
        endpoint: "http://localhost:` + devS3Port2616() + `"
        region: "us-east-1"
        access_key_id: "dev-access-key"
        secret_access_key: "dev-secret-key"
        use_path_style: true
    default: acc-3734
`
}

func names3734(list any) []string {
	out := []string{}
	for _, row := range asList(list) {
		out = append(out, asString(row["name"]))
	}
	return out
}

// sites3734 is 60 sites of people at example.com in one platform: example in
// the middle of the order by name, one that holds the word in its description,
// five of Priya Patel, one whose production is offline, two in a project.
func sites3734(t *testing.T) *platform3698 {
	t.Helper()
	p := newPlatformOf3698(t, strings.Replace(config3698, "portal:\n  enabled: true\n", withFiles3734(), 1))
	p.exec(t,
		`INSERT INTO users (email, first_name, last_name, source) VALUES ('priya.patel@example.com', 'Priya', 'Patel', 'admin'), ('sam.ortiz@example.com', 'Sam', 'Ortiz', 'admin')`,
		`INSERT INTO sites (id, name, description, owner_email, created_by)
		   SELECT 's' || n, CASE WHEN n = 30 THEN 'example' WHEN n < 30 THEN 'bakery-' || n ELSE 'market-' || n END,
		          CASE WHEN n = 45 THEN 'An example for new staff' ELSE 'Opening hours and prices' END,
		          CASE WHEN n % 12 = 0 THEN 'priya.patel@example.com' ELSE 'sam.ortiz@example.com' END, 'admin3698@example.com'
		     FROM generate_series(1, 60) n`,
		`INSERT INTO site_environments (site_id, name, status) SELECT id, 'prod', CASE WHEN id = 's7' THEN 'offline' ELSE 'online' END FROM sites`,
		`INSERT INTO projects (id, name, created_by) VALUES ('prj_3734', 'Openings', 'admin3698@example.com')`,
		`INSERT INTO project_members (project_id, email, role, added_by) VALUES ('prj_3734', 'admin3698@example.com', 'lead', 'admin3698@example.com')`,
		`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('prj_3734', 'site', 'example', 'admin3698@example.com'), ('prj_3734', 'site', 'bakery-7', 'admin3698@example.com')`,
	)
	return p
}

func TestIssue3734_ASearchInSitesFindsWhatIsMeant(t *testing.T) {
	p := sites3734(t)
	search := func(q string) (map[string]any, []string) {
		out := list3734(t, p.admin, "/sites/list", url.Values{"q": {q}})
		return out, names3734(out["items"])
	}
	_, before := search("")
	if len(before) != 60 || slices.Index(before, "example") != 29 {
		t.Fatalf("without a search: %d sites, example at %d", len(before), slices.Index(before, "example"))
	}

	// The site with that name, then the one that says the word, and nobody's
	// only for the address of its owner.
	for _, q := range []string{"example", "EXAMPLE"} {
		if out, got := search(q); !slices.Equal(got, []string{"example", "market-45"}) || asInt(out["total"]) != 2 || asInt(out["all"]) != 60 {
			t.Errorf("%s found %v of %v: %v", q, out["total"], out["all"], got)
		}
	}
	if _, got := search("example.com"); len(got) != 0 {
		t.Errorf("the domain of everybody's address found %v", got)
	}

	// The owner, by the whole address, the name, a part of it and the address
	// before the @.
	hers := []string{"bakery-12", "bakery-24", "market-36", "market-48", "market-60"}
	for _, q := range []string{"priya.patel@example.com", "Priya Patel", "patel", "priya.patel"} {
		if _, got := search(q); !slices.Equal(got, hers) {
			t.Errorf("%s found %v, want %v", q, got, hers)
		}
	}
	if _, got := search("@example.com"); len(got) != 60 {
		t.Errorf("a domain typed with its @ found %d of 60", len(got))
	}

	if _, after := search(""); !slices.Equal(after, before) {
		t.Errorf("without words the order is another than before: %v", after)
	}
}

// TestIssue3734_TheNumbersAreOfWhatASearchFinds: the numbers beside the filters,
// the groups and Needs attention for a search are those of the sites it finds.
func TestIssue3734_TheNumbersAreOfWhatASearchFinds(t *testing.T) {
	p := sites3734(t)
	for _, q := range []string{"", "example", "bakery", "patel"} {
		out := list3734(t, p.admin, "/sites/list", url.Values{"q": {q}})
		rows, of := asList(out["items"]), map[string]map[string]int{"owner": {}, "status": {}, "project": {}}
		for _, row := range rows {
			of["owner"][asString(row["owner_email"])]++
			for _, note := range asList(row["status"]) {
				of["status"][asString(note["kind"])]++
			}
			in := asList(row["projects"])
			for _, pr := range in {
				of["project"][asString(pr["id"])]++
			}
			if len(in) == 0 {
				of["project"]["none"]++
			}
		}
		if asInt(out["total"]) != len(rows) || asInt(out["all"]) != 60 || asInt(out["need_attention"]) != 1 {
			t.Errorf("%q: %d rows, total %v of %v, %v need attention", q, len(rows), out["total"], out["all"], out["need_attention"])
		}
		for filter, want := range of {
			for _, v := range asList(asMap(out["filters"])[filter]) {
				if value := asString(v["value"]); asInt(v["count"]) != want[value] {
					t.Errorf("%q: %s %s says %v, the list has %d", q, filter, value, v["count"], want[value])
				}
			}
		}
		inGroups := 0
		for _, g := range asList(list3734(t, p.admin, "/sites/list", url.Values{"q": {q}, "group": {"project"}})["groups"]) {
			want := of["project"][asString(g["project_id"])]
			if asString(g["project_id"]) == "" {
				want = of["project"]["none"]
			}
			if inGroups += asInt(g["total"]); asInt(g["total"]) != want {
				t.Errorf("%q: the group %v says %v, the list has %d", q, g["project"], g["total"], want)
			}
		}
		if inGroups != len(rows) {
			t.Errorf("%q: %d sites in the groups, %d in the list", q, inGroups, len(rows))
		}
	}
	got := list3734(t, p.admin, "/sites/list", url.Values{"q": {"bakery"}, "f.attention": {"yes"}})
	if names := names3734(got["items"]); !slices.Equal(names, []string{"bakery-7"}) {
		t.Errorf("the bakeries that need attention: %v", names)
	}
}

// TestIssue3734_ADomainDoesNotFindEverythingElsewhere: the same rule in the
// other lists of things with an owner.
func TestIssue3734_ADomainDoesNotFindEverythingElsewhere(t *testing.T) {
	p := newPlatform3698(t)
	const owner = "admin3698@example.com"
	p.exec(t,
		`INSERT INTO applications (id, name, owner_email, created_by) SELECT 'p' || n, CASE WHEN n = 3 THEN 'example' ELSE 'orders-' || n END, '`+owner+`', '`+owner+`' FROM generate_series(1, 5) n`,
		`INSERT INTO scripts (id, name, owner_email, source_code) SELECT gen_random_uuid(), CASE WHEN n = 3 THEN 'example' ELSE 'count-' || n END, '`+owner+`', 'def main(): return 1' FROM generate_series(1, 5) n`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) SELECT 'a' || n, 'ADMIN', '`+owner+`', CASE WHEN n = 3 THEN 'example' ELSE 'Weekly figures ' || n END, 'text/csv', '', '' FROM generate_series(1, 5) n`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) SELECT 'c' || n, 'ADMIN', '`+owner+`', CASE WHEN n = 3 THEN 'example' ELSE 'Stores ' || n END FROM generate_series(1, 5) n`,
	)
	for _, path := range []string{"/application-list", "/scripts/list", "/assets/list", "/collections/list"} {
		for q, want := range map[string]int{"": 5, "example": 1, "example.com": 0, owner: 5} {
			out := list3734(t, p.admin, path, url.Values{"q": {q}})
			if got := names3734(out["items"]); len(got) != want || q == "example" && !slices.Equal(got, []string{"example"}) {
				t.Errorf("%s with %q found %v, want %d", path, q, got, want)
			}
		}
	}
}

// TestIssue3734_TheDomainSitesShareFindsNoSite: a published site is found by
// its name, and not by the domain every site has an address on.
func TestIssue3734_TheDomainSitesShareFindsNoSite(t *testing.T) {
	s := site3378(t, "acc3734-", map[string]string{"index.html": "<h1>One</h1>"})
	s.promote(t, "dev", "prod")
	page := listed3378(t, s.key, s.name, "")
	row, shared := find3378(asList(page["items"]), "name", s.name), asString(page["pages_domain"])
	if row == nil || shared == "" || !strings.Contains(asString(row["address"]), shared) {
		t.Fatalf("the site is not found by its name with an address on %q: %v", shared, row)
	}
	for _, q := range append(strings.Split(shared, "."), shared) {
		if find3378(asList(listed3378(t, s.key, q, "&per_page=200")["items"]), "name", s.name) != nil {
			t.Errorf("%q, of the domain all sites share, finds %s", q, s.name)
		}
	}
}
