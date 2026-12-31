// Package sitelist is the list of sites one person can open (#3378): what is
// different in each, its address, who can open it, and how much it is used.
package sitelist

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitedomain"
	"github.com/txn2/mcp-data-platform/internal/site/sitenames"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
)

// What is different in a site, the most serious first.
const (
	NoteDomain   = "domain"
	NoteOffline  = "offline"
	NoteRedirect = "redirect"
	NoteBehind   = "behind"
	NoteNotLive  = "not_live"
	NoteBranch   = "branch"
	NoteNew      = "new"
	// noteNone is a site with nothing to say about it.
	noteNone = "up_to_date"
)

// weights order the list by status.
var weights = map[string]int{NoteDomain: 6, NoteOffline: 5, NoteRedirect: 4, NoteBehind: 3, NoteNotLive: 2, NoteBranch: 2, NoteNew: 1}

// Who can open a site.
const (
	openAnyone = "anyone"
	openPeople = "people"
)

// fieldOwner is a site's owner, as a filter and an order.
const fieldOwner = "owner"

// Note is one thing that is different in a site.
type Note struct {
	Kind string `json:"kind" enums:"domain,offline,redirect,behind,not_live,branch,new"`
	// Environment is the one it is about; Behind how many releases it is
	// behind dev; Of the site a branch belongs to.
	Environment string `json:"environment,omitempty"`
	Behind      int    `json:"behind,omitempty"`
	Of          string `json:"of,omitempty"`
}

// Environment is one environment of a listed site.
type Environment struct {
	Name    string `json:"name" example:"prod"`
	Release int    `json:"release" example:"12"`
	Status  string `json:"status" enums:"online,offline,redirect"`
}

// Site is one row.
type Site struct {
	ID          string    `json:"id"`
	Name        string    `json:"name" example:"store-finder"`
	Description string    `json:"description"`
	OwnerEmail  string    `json:"owner_email" example:"jane@example.com"`
	CreatedAt   time.Time `json:"created_at"`
	// Status is what is different, the most serious first; empty is up to
	// date.
	Status []Note `json:"status"`
	// Address is where visitors reach it, "" while no release is in the last
	// environment or it has no address, and MoreAddresses how many other
	// domains that environment has.
	Address       string `json:"address"`
	MoreAddresses int    `json:"more_addresses"`
	// OwnAddresses are the domains of its own, of every environment the caller
	// may know of. A search finds the site by them, and by no part of the
	// domain all sites share.
	OwnAddresses []string `json:"own_addresses,omitempty" example:"www.example.org"`
	// OpenTo is anyone when an environment has a public domain.
	OpenTo string `json:"open_to" enums:"anyone,people"`
	// Requests are of the last 24 hours; absent where traffic is not recorded.
	Requests     *int64        `json:"requests_24h,omitempty"`
	Environments []Environment `json:"environments"`
	// PictureOf is the environment whose picture stands for the site, "" for
	// none to show.
	PictureOf  string                    `json:"picture_of,omitempty"`
	Projects   []project.Ref             `json:"projects"`
	Attributes []linkfilter.RowAttribute `json:"attributes"`
	// Manage, Own and Delete are what the caller may do.
	Manage bool `json:"manage"`
	Own    bool `json:"own"`
	Delete bool `json:"delete"`
}

// Page is one page of the list.
type Page struct {
	Items []Site `json:"items"`
	listquery.Counts
	// NeedAttention is how many of all the caller's sites have an environment
	// offline or a domain that does not work.
	NeedAttention int `json:"need_attention"`
	// Groups is set for group=project: the sites of each project, the ones in
	// no project last.
	Groups []Group `json:"groups,omitempty"`
	// Removed are the filters left out because the caller cannot open what
	// they name.
	Removed []string `json:"removed_filters"`
	// PagesDomain is the domain sites get their addresses on, "" for none.
	PagesDomain string `json:"pages_domain" example:"pages.example.com"`
	CanCreate   bool   `json:"can_create"`
	Admin       bool   `json:"admin"`
}

// Group is the sites in one project; Items are the first of them.
type Group struct {
	ProjectID string `json:"project_id"`
	Project   string `json:"project"`
	Total     int    `json:"total"`
	Items     []Site `json:"items"`
}

// inGroup is how many sites a group shows; f.project gives the others.
const inGroup = 10

// Store reads sites.
type Store interface {
	List(ctx context.Context) ([]site.Site, error)
	Domains(ctx context.Context) ([]site.Domain, error)
	Reaches(ctx context.Context, email, persona string) (map[string]*site.Reach, error)
}

// Lister lists sites.
type Lister struct {
	Sites *sitesvc.Service
	Store Store
	// Decorate reads the certificate and the routing of domains.
	Decorate func(ctx context.Context, domains []site.Domain) []site.Domain
	// Traffic is the requests of each site and environment since a time, nil
	// where they are not recorded.
	Traffic func(ctx context.Context, kind string, since time.Time) (map[string]map[string]sitetraffic.Counts, error)
	People  sitenames.Reader
}

// Asked is a request for a page.
type Asked struct {
	listquery.Request
	// Only narrows to the named sites, when Narrows is set.
	Only    []string
	Narrows bool
	Group   bool
}

// Fields are the filters and orders of the list.
func Fields() listquery.Fields { return memory(nil, nil).Fields() }

// Page is one page of the sites actor can open.
func (l *Lister) Page(ctx context.Context, actor sitesvc.Actor, in Asked) (*Page, error) {
	rows, err := l.rows(ctx, actor)
	if err != nil {
		return nil, err
	}
	projects, err := linkfilter.ProjectsOf(ctx, linkfilter.KindSite, "")
	if err != nil {
		return nil, err
	}
	people, err := l.people(ctx, rows)
	if err != nil {
		return nil, err
	}
	out := &Page{Removed: []string{}, Admin: actor.Admin}
	for i := range rows {
		if attention(rows[i]) {
			out.NeedAttention++
		}
	}
	if projects.Keep(&in.Request) {
		out.Removed = append(out.Removed, linkfilter.ProjectFilter)
	}
	if in.Narrows {
		rows = slices.DeleteFunc(rows, func(r Site) bool { return !slices.Contains(in.Only, r.Name) })
	}
	m, all := memory(projects, people), len(rows)
	rows = m.Searched(rows, in.Query)
	if err := linked(ctx, rows); err != nil {
		return nil, err
	}
	if in.Group {
		out.Groups = groups(m.Every(rows, in.Request))
	}
	out.Items, out.Counts = m.Of(rows, in.Request)
	out.All = all
	return out, nil
}

// people are the names of the sites' owners.
func (l *Lister) people(ctx context.Context, rows []Site) (map[string]string, error) {
	emails := make([]string, len(rows))
	for i := range rows {
		emails[i] = rows[i].OwnerEmail
	}
	return sitenames.Of(ctx, l.People, emails)
}

// linked adds the projects and attributes of each site.
func linked(ctx context.Context, rows []Site) error {
	names := make([]string, len(rows))
	for i := range rows {
		names[i] = rows[i].Name
	}
	links, err := linkfilter.Rows(ctx, linkfilter.KindSite, names)
	if err != nil {
		return err
	}
	for i := range rows {
		r := links[rows[i].Name]
		rows[i].Projects, rows[i].Attributes = append([]project.Ref{}, r.Projects...), append([]linkfilter.RowAttribute{}, r.Attributes...)
	}
	return nil
}

// rows are the sites actor can open, with the environments and domains they
// may know of.
func (l *Lister) rows(ctx context.Context, actor sitesvc.Actor) ([]Site, error) {
	var (
		sites   []site.Site
		domains []site.Domain
		reaches map[string]*site.Reach
		traffic map[string]map[string]sitetraffic.Counts
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		sites, err = l.Store.List(gctx)
		return err
	})
	g.Go(func() (err error) {
		if domains, err = l.Store.Domains(gctx); err == nil {
			domains = l.Decorate(gctx, domains)
		}
		return err
	})
	g.Go(func() (err error) {
		reaches, err = l.Store.Reaches(gctx, actor.Email, actor.Persona)
		return err
	})
	g.Go(func() (err error) {
		traffic, err = l.Traffic(gctx, sitetraffic.KindSite, time.Now().UTC().Truncate(time.Hour).Add(-23*time.Hour))
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("listing sites: %w", err)
	}
	seen, err := l.Sites.Visible(ctx, actor, sites, reaches)
	if err != nil {
		return nil, err
	}
	bySite := map[string][]site.Domain{}
	for i := range domains {
		bySite[domains[i].SiteID] = append(bySite[domains[i].SiteID], domains[i])
	}
	now, at, out := time.Now(), l.Sites.Addressing(), make([]Site, 0, len(seen))
	for i := range seen {
		st := &seen[i].Site
		own := slices.DeleteFunc(bySite[st.ID], func(d site.Domain) bool { return st.Environment(d.Environment) == nil })
		r := rowOf(st, own, at, now)
		r.Manage, r.Own, r.Delete = seen[i].Perms.Manage, seen[i].Perms.Own, seen[i].Perms.Delete
		if traffic != nil {
			var c sitetraffic.Counts
			for _, e := range st.Environments {
				c.Add(traffic[st.ID][e.Name])
			}
			n := sitetraffic.TotalsOf(c).Requests
			r.Requests = &n
		}
		out = append(out, r)
	}
	return out, nil
}

// AddressOf is where visitors reach a site, for somebody who may know of the
// environments called known: the address its row has in the list.
func AddressOf(st *site.Site, known []string, domains []site.Domain, at site.Addressing) string {
	st = st.Only(slices.DeleteFunc(slices.Clone(st.Environments), func(e site.Environment) bool { return !slices.Contains(known, e.Name) }))
	domains = slices.DeleteFunc(slices.Clone(domains), func(d site.Domain) bool { return !slices.Contains(known, d.Environment) })
	address, _ := productionOf(st, domains, at)
	return address
}

// productionOf is a site's address and how many others it has, "" while its last
// environment has no release or it has no address.
func productionOf(st *site.Site, domains []site.Domain, at site.Addressing) (address string, more int) {
	if e := last(st); e == nil || e.Release == 0 {
		return "", 0
	}
	return at.ProductionAddress(st, domains)
}

// rowOf is a site as the list shows it. st and domains hold only what the
// caller may know of.
func rowOf(st *site.Site, domains []site.Domain, at site.Addressing, now time.Time) Site {
	r := Site{
		ID: st.ID, Name: st.Name, Description: st.Description, OwnerEmail: st.OwnerEmail, CreatedAt: st.CreatedAt,
		Environments: []Environment{}, OpenTo: openPeople, Status: notes(st, domains, now),
	}
	for i := range st.Environments {
		e := &st.Environments[i]
		r.Environments = append(r.Environments, Environment{Name: e.Name, Release: e.Release, Status: e.Status})
		if e.AnswersAnyone() {
			r.OpenTo = openAnyone
		}
	}
	r.Address, r.MoreAddresses = productionOf(st, domains, at)
	r.PictureOf = pictureOf(st)
	for i := range domains {
		r.OwnAddresses = append(r.OwnAddresses, domains[i].Hostname)
	}
	return r
}

func last(st *site.Site) *site.Environment {
	if len(st.Environments) == 0 {
		return nil
	}
	return &st.Environments[len(st.Environments)-1]
}

// pictureOf is the last environment with a release, unless visitors are told
// something else there.
func pictureOf(st *site.Site) string {
	if e := last(st); e == nil || !e.Online() {
		return ""
	}
	for i := len(st.Environments) - 1; i >= 0; i-- {
		if e := &st.Environments[i]; e.Release > 0 && e.Online() {
			return e.Name
		}
	}
	return ""
}

// notes is everything that is different in a site, the most serious first.
func notes(st *site.Site, domains []site.Domain, now time.Time) []Note {
	out := []Note{}
	for i := range domains {
		d := &domains[i]
		if state := sitedomain.Of(d, now); d.RedirectsTo == "" && !state.Works && !state.OnlyWaits() {
			out = append(out, Note{Kind: NoteDomain, Environment: d.Environment})
			break
		}
	}
	for i := range st.Environments {
		if e := &st.Environments[i]; e.Status == site.StatusOffline {
			out = append(out, Note{Kind: NoteOffline, Environment: e.Name})
		}
	}
	for i := range st.Environments {
		if e := &st.Environments[i]; e.Status == site.StatusRedirect {
			out = append(out, Note{Kind: NoteRedirect, Environment: e.Name})
		}
	}
	if n := progress(st); n != nil {
		out = append(out, *n)
	}
	return out
}

// progress is how far the site's releases have come, nil when all of it is
// where visitors are.
func progress(st *site.Site) *Note {
	end := last(st)
	switch {
	case !slices.ContainsFunc(st.Environments, func(e site.Environment) bool { return e.Release > 0 }):
		return &Note{Kind: NoteNew}
	case st.Branch != nil:
		return &Note{Kind: NoteBranch, Of: st.Branch.Original}
	case end.Release == 0:
		return &Note{Kind: NoteNotLive, Environment: end.Name}
	case end.Online() && st.Environments[0].Release > end.Release:
		return &Note{Kind: NoteBehind, Environment: end.Name, Behind: st.Environments[0].Release - end.Release}
	}
	return nil
}

func attention(r Site) bool {
	return slices.ContainsFunc(r.Status, func(n Note) bool { return n.Kind == NoteDomain || n.Kind == NoteOffline })
}

func kinds(r Site) []string {
	if len(r.Status) == 0 {
		return []string{noteNone}
	}
	out := make([]string, len(r.Status))
	for i, n := range r.Status {
		out[i] = n.Kind
	}
	return out
}

func memory(projects *linkfilter.Projects, people map[string]string) listquery.Memory[Site] {
	owner := func(r Site) string { return strings.ToLower(r.OwnerEmail) }
	ownerName := func(r Site) string { return cmp.Or(people[owner(r)], owner(r)) }
	count := func(r Site) int64 {
		if r.Requests == nil {
			return 0
		}
		return *r.Requests
	}
	weight := func(r Site) int { return weights[kinds(r)[0]] }
	byName := func(a, b Site) int { return cmp.Or(namesort.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) }
	return listquery.Memory[Site]{
		Text: func(r Site) []string { return append([]string{r.Name, r.Description}, r.OwnAddresses...) },
		Owners: func(r Site) []listquery.Owner {
			return []listquery.Owner{{Address: r.OwnerEmail, Name: people[owner(r)]}}
		},
		Name: func(r Site) []string { return []string{r.Name} },
		Filters: map[string]func(Site) []string{
			linkfilter.ProjectFilter: func(r Site) []string { return projects.ValuesOf(r.Projects) },
			"status":                 kinds,
			"open_to":                func(r Site) []string { return []string{r.OpenTo} },
			fieldOwner:               func(r Site) []string { return []string{owner(r)} },
			"attention":              func(r Site) []string { return []string{map[bool]string{true: "yes", false: "no"}[attention(r)]} },
		},
		Sorts: map[string]func(a, b Site) int{
			"name":     byName,
			"status":   func(a, b Site) int { return cmp.Compare(weight(a), weight(b)) },
			"address":  func(a, b Site) int { return cmp.Compare(a.Address, b.Address) },
			"open_to":  func(a, b Site) int { return cmp.Compare(a.OpenTo, b.OpenTo) },
			"requests": func(a, b Site) int { return cmp.Compare(count(a), count(b)) },
			fieldOwner: func(a, b Site) int { return namesort.Compare(ownerName(a), ownerName(b)) },
		},
		Default: byName,
		Labels: map[string]func(string) string{
			linkfilter.ProjectFilter: func(v string) string { return projects.Label(v) },
			fieldOwner:               func(v string) string { return people[v] },
		},
	}
}

// groups are the sites of each project by the project's name, a site in two
// projects in both, and those in no project last.
func groups(rows []Site) []Group {
	by, out := map[string]*Group{}, []*Group{}
	add := func(id, name string, r Site) {
		g := by[id]
		if g == nil {
			g = &Group{ProjectID: id, Project: name, Items: []Site{}}
			by[id], out = g, append(out, g)
		}
		g.Total++
		if len(g.Items) < inGroup {
			g.Items = append(g.Items, r)
		}
	}
	for _, r := range rows {
		for _, p := range r.Projects {
			add(p.ID, p.Name, r)
		}
		if len(r.Projects) == 0 {
			add("", "", r)
		}
	}
	slices.SortFunc(out, func(a, b *Group) int {
		return cmp.Or(cmp.Compare(yes(a.ProjectID == ""), yes(b.ProjectID == "")), namesort.Compare(a.Project, b.Project), cmp.Compare(a.ProjectID, b.ProjectID))
	})
	list := make([]Group, len(out))
	for i, g := range out {
		list[i] = *g
	}
	return list
}

func yes(b bool) int {
	if b {
		return 1
	}
	return 0
}
