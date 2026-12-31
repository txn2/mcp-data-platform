package sitelist

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
)

func envs(dev, prod int, status string) []site.Environment {
	return []site.Environment{{Name: "dev", Release: dev, Status: site.StatusOnline}, {Name: "prod", Release: prod, Status: status}}
}

// What a row says is different, the most serious first.
func TestNotes(t *testing.T) {
	broken := []site.Domain{{Hostname: "www.example.org", Environment: "prod"}}
	waits := []site.Domain{{
		Hostname: "www.example.org", Environment: "prod", Certificate: &site.Certificate{State: site.CertIssued},
		Routing: &site.Routing{Status: "pending", PendingSince: new(time.Now().Add(-2 * time.Hour)), Overdue: true},
	}}
	began := []site.Domain{{
		Hostname: "www.example.org", Environment: "prod", Certificate: &site.Certificate{Addresses: []string{"192.0.2.1"}},
		Routing: &site.Routing{Status: "pending", PendingSince: new(time.Now().Add(-2 * time.Minute))},
	}}
	for name, c := range map[string]struct {
		st      site.Site
		domains []site.Domain
		want    []Note
		picture string
	}{
		"nothing published":     {st: site.Site{Environments: envs(0, 0, site.StatusOnline)}, want: []Note{{Kind: NoteNew}}},
		"not in prod":           {st: site.Site{Environments: envs(3, 0, site.StatusOnline)}, want: []Note{{Kind: NoteNotLive, Environment: "prod"}}, picture: "dev"},
		"behind":                {st: site.Site{Environments: envs(3, 1, site.StatusOnline)}, want: []Note{{Kind: NoteBehind, Environment: "prod", Behind: 2}}, picture: "prod"},
		"the same":              {st: site.Site{Environments: envs(3, 3, site.StatusOnline)}, want: []Note{}, picture: "prod"},
		"offline is not behind": {st: site.Site{Environments: envs(3, 1, site.StatusOffline)}, want: []Note{{Kind: NoteOffline, Environment: "prod"}}},
		"redirects":             {st: site.Site{Environments: envs(3, 1, site.StatusRedirect)}, want: []Note{{Kind: NoteRedirect, Environment: "prod"}}},
		"a branch":              {st: site.Site{Branch: &site.Branch{Original: "shop"}, Environments: envs(1, 0, site.StatusOnline)}, want: []Note{{Kind: NoteBranch, Of: "shop"}}, picture: "dev"},
		"a domain first": {
			st: site.Site{Environments: envs(3, 1, site.StatusOffline)}, domains: broken,
			want: []Note{{Kind: NoteDomain, Environment: "prod"}, {Kind: NoteOffline, Environment: "prod"}},
		},
		"a domain that waits": {st: site.Site{Environments: envs(3, 3, site.StatusOnline)}, domains: began, want: []Note{}, picture: "prod"},
		"a domain that waits over an hour": {
			st: site.Site{Environments: envs(3, 3, site.StatusOnline)}, domains: waits, want: []Note{{Kind: NoteDomain, Environment: "prod"}}, picture: "prod",
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := rowOf(&c.st, c.domains, site.Addressing{Scheme: "https", PagesDomain: "pages.example.net"}, time.Now())
			assert.Equal(t, c.want, r.Status)
			assert.Equal(t, c.picture, r.PictureOf)
		})
	}
}

func TestOrderAndFilters(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	rows := []Site{
		{ID: "1", Name: "careers", OwnerEmail: "sam@example.com", OpenTo: openPeople, Requests: n(5), Projects: []project.Ref{{ID: "p1", Name: "Jobs"}, {ID: "p2", Name: "Brand"}}},
		{ID: "2", Name: "shop", OwnerEmail: "jo@example.com", OpenTo: openAnyone, Requests: n(900), Status: []Note{{Kind: NoteDomain}}, OwnAddresses: []string{"www.example.org"}},
		{ID: "3", Name: "atlas", OwnerEmail: "jo@example.com", OpenTo: openPeople, Status: []Note{{Kind: NoteBehind}}},
	}
	m := memory(&linkfilter.Projects{}, map[string]string{"jo@example.com": "Zoe Adams", "sam@example.com": "Bo Lind"})
	ask := func(q string, sort string, desc bool, filters map[string][]string) []string {
		got, _ := m.Of(rows, listquery.Request{Query: q, Sort: sort, Desc: desc, Filters: filters, Page: 1, PerPage: 50})
		out := make([]string, 0, len(got))
		for _, r := range got {
			out = append(out, r.Name)
		}
		return out
	}
	assert.Equal(t, []string{"atlas", "careers", "shop"}, ask("", "", false, nil))
	assert.Equal(t, []string{"shop", "atlas", "careers"}, ask("", "status", true, nil))
	assert.Equal(t, []string{"careers", "atlas", "shop"}, ask("", "owner", false, nil), "by the name, not the address")
	assert.Equal(t, []string{"shop", "careers", "atlas"}, ask("", "requests", true, nil))
	assert.Equal(t, []string{"shop"}, ask("zoe example.org", "", false, nil))
	assert.Equal(t, []string{"careers"}, ask("", "", false, map[string][]string{"status": {noteNone}}))
	assert.Equal(t, []string{"shop"}, ask("", "", false, map[string][]string{"attention": {"yes"}}))

	g := groups(rows)
	assert.Equal(t, []string{"Brand", "Jobs", ""}, []string{g[0].Project, g[1].Project, g[2].Project}, "in two projects, in both; in none, last")
	assert.Equal(t, 2, g[2].Total)
}

// Sixty sites at one company, on the domain all sites share, one of them named
// after the company (#3734).
func TestSearch_FindsASiteByWhatIsItsOwn(t *testing.T) {
	at := site.Addressing{Scheme: "https", PagesDomain: "pages.example.com"}
	rows := make([]Site, 0, 62)
	add := func(st site.Site, hosts ...string) {
		st.ID, st.MainEnvironment, st.Environments = st.Name, site.EnvProd, envs(1, 1, site.StatusOnline)
		domains := make([]site.Domain, len(hosts))
		for i, h := range hosts {
			domains[i] = site.Domain{Hostname: h, SiteID: st.ID, Environment: site.EnvProd}
		}
		rows = append(rows, rowOf(&st, domains, at, time.Now()))
	}
	for i := range 59 {
		add(site.Site{Name: fmt.Sprintf("a%02d", i), OwnerEmail: "sam.lind@example.com"})
	}
	add(site.Site{Name: "example", OwnerEmail: "sam.lind@example.com"})
	add(site.Site{Name: "careers", Description: "Jobs at Example", OwnerEmail: "jo@example.com"})
	add(site.Site{Name: "atlas", OwnerEmail: "jo@example.com"}, "maps.example.org", "atlas.test")
	m := memory(&linkfilter.Projects{}, map[string]string{"jo@example.com": "Zoe Adams"})
	for q, want := range map[string][]string{
		"example":        {"example", "atlas", "careers"},
		"EXAMPLE":        {"example", "atlas", "careers"},
		"pages":          {},
		"zoe":            {"atlas", "careers"},
		"jo@example.com": {"atlas", "careers"},
		"jo":             {"atlas", "careers"},
		"maps.example":   {"atlas"},
	} {
		every := m.Every(rows, listquery.Request{Query: q})
		got := make([]string, 0, len(every))
		for _, r := range every {
			got = append(got, r.Name)
		}
		assert.Equal(t, want, got, q)
	}
	assert.Len(t, m.Every(rows, listquery.Request{Query: "sam.lind"}), 60)
	assert.Equal(t, "a00", m.Every(rows, listquery.Request{})[0].Name, "in the order of the names again")
	assert.Equal(t, []string{"maps.example.org", "atlas.test"}, rows[61].OwnAddresses)
	assert.Equal(t, "https://careers.pages.example.com", rows[60].Address)
	assert.Empty(t, rows[60].OwnAddresses)
}

// The projects and attributes are read of the sites the text finds, and what
// counts all of the caller's sites counts them still (#3734).
func TestPage_ReadsMoreOnlyOfWhatTheTextFinds(t *testing.T) {
	w := sitetest.New()
	w.Store.Sites["site_b"] = &site.Site{ID: "site_b", Name: "atlas", OwnerEmail: sitetest.Jane.Email, Environments: envs(1, 1, site.StatusOffline)}
	var asked [][]string
	linkfilter.InstallRows(func(_ context.Context, _ string, ids []string) (map[string]linkfilter.Row, error) {
		asked = append(asked, ids)
		return map[string]linkfilter.Row{}, nil
	})
	t.Cleanup(func() { linkfilter.InstallRows(nil) })
	l := &Lister{
		Sites: w.Service, Store: w.Store, People: people{}, Decorate: func(_ context.Context, d []site.Domain) []site.Domain { return d },
		Traffic: func(context.Context, string, time.Time) (map[string]map[string]sitetraffic.Counts, error) {
			return map[string]map[string]sitetraffic.Counts{}, nil
		},
	}
	got, err := l.Page(t.Context(), sitetest.Jane, Asked{Query: "shop", Page: 1, PerPage: 50})
	require.NoError(t, err)
	require.Len(t, got.Items, 1)
	assert.Equal(t, [][]string{{"shop"}}, asked)
	assert.Equal(t, []int{1, 2, 1}, []int{got.Total, got.All, got.NeedAttention})
}

// people is a reader that knows jane.
type people struct{ err error }

func (p people) Names(context.Context, []string) (map[string]string, error) {
	return map[string]string{sitetest.Jane.Email: "Jane Doe"}, p.err
}

func TestPage_HoldsWhatTheReaderOpens(t *testing.T) {
	w := sitetest.New()
	ctx := t.Context()
	w.Store.Sites["site_b"] = &site.Site{ID: "site_b", Name: "hidden", OwnerEmail: sitetest.Joe.Email, Environments: envs(1, 1, site.StatusOnline)}
	w.Store.Sites[sitetest.ShopID].Environment(site.EnvProd).Status = site.StatusOffline
	w.Store.DomainList = []site.Domain{{Hostname: "www.example.org", SiteID: sitetest.ShopID, Environment: site.EnvProd}, {Hostname: "x.example.org", SiteID: sitetest.ShopID, Environment: "gone"}}
	l := &Lister{
		Sites: w.Service, Store: w.Store, People: people{}, Decorate: func(_ context.Context, d []site.Domain) []site.Domain { return d },
		Traffic: func(context.Context, string, time.Time) (map[string]map[string]sitetraffic.Counts, error) {
			c := sitetraffic.Counts{}
			c.Classes[0] = 7
			return map[string]map[string]sitetraffic.Counts{sitetest.ShopID: {site.EnvProd: c}}, nil
		},
	}
	page := func(by sitesvc.Actor, in Asked) *Page {
		in.Page, in.PerPage = 1, 50
		got, err := l.Page(ctx, by, in)
		require.NoError(t, err)
		return got
	}
	got := page(sitetest.Jane, Asked{Group: true})
	require.Len(t, got.Items, 1)
	assert.Equal(t, "shop", got.Items[0].Name)
	assert.True(t, got.Items[0].Own)
	assert.EqualValues(t, 7, *got.Items[0].Requests)
	assert.Equal(t, 1, got.NeedAttention)
	assert.Len(t, got.Groups, 1)
	assert.Equal(t, 1, got.All, "the site of somebody else is not counted either")
	assert.Equal(t, 1, page(sitetest.Vi, Asked{}).Total)
	assert.Equal(t, 1, page(sitetest.Joe, Asked{}).All)
	assert.Equal(t, 2, page(sitetest.Ada, Asked{}).All)
	assert.Empty(t, page(sitetest.Jane, Asked{Narrows: true}).Items)
	assert.Contains(t, Fields().Sorts, "requests")

	l.People = people{err: errors.New("down")}
	_, err := l.Page(ctx, sitetest.Jane, Asked{})
	require.Error(t, err)
	w.Store.Err = errors.New("down")
	_, err = l.Page(ctx, sitetest.Jane, Asked{})
	assert.Error(t, err)
}

// The address of a site for somebody who may know of some of its environments
// (#3654) is the one of its row.
func TestAddressOf(t *testing.T) {
	st := &site.Site{ID: "s1", Name: "stores", MainEnvironment: "prod", Environments: []site.Environment{{Name: "dev", Release: 3}, {Name: "prod", Release: 2}}}
	domains := []site.Domain{{SiteID: "s1", Environment: "prod", Hostname: "stores.example.com"}}
	at := site.Addressing{PagesDomain: "pages.example.com", Scheme: "https"}
	assert.Equal(t, at.Address(st, "prod", domains), AddressOf(st, []string{"dev", "prod"}, domains, at))
	assert.NotContains(t, AddressOf(st, []string{"dev"}, domains, at), "stores.example.com", "a domain of an environment they are not told of")
	assert.Empty(t, AddressOf(st, nil, domains, at))
	st.Environments[1].Release = 0
	assert.Empty(t, AddressOf(st, []string{"dev", "prod"}, domains, at), "nothing is released in the last environment")
	assert.Len(t, st.Environments, 2, "the site itself is left as it was")
}
