package apicatalogs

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
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// Catalog is one catalog in the list.
type Catalog struct {
	ID          string `json:"id" example:"shop-3"`
	Name        string `json:"name" example:"Shop"`
	Version     string `json:"version,omitempty" example:"3"`
	Description string `json:"description,omitempty"`
	// State is that of its worst API description, the first that holds of
	// search_failed, change_waits, not_checked, no_description, no_operations,
	// search_waiting, search_preparing and ready.
	State        string                       `json:"state" example:"change_waits"`
	Operations   int                          `json:"operations" example:"16"`
	Descriptions int                          `json:"descriptions" example:"1"`
	Formats      []string                     `json:"formats" example:"openapi"`
	Connections  []apicatalog.UsingConnection `json:"connections"`
	// Portal is set for a catalog the portal keeps itself, which cannot be
	// changed.
	Portal    bool       `json:"portal,omitempty"`
	AddedBy   string     `json:"added_by,omitempty" example:"alex@example.com"`
	AddedAt   time.Time  `json:"added_at"`
	ChangedBy string     `json:"changed_by,omitempty" example:"alex@example.com"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	// Revision is what the next change of the catalog sends in If-Match.
	Revision string `json:"revision" example:"1766596800000000"`

	words []string
}

// Page is the page of catalogs asked for.
type Page struct {
	listquery.Counts
	Catalogs []Catalog `json:"catalogs"`
	// ByMeaning is false on a server without search by meaning.
	ByMeaning bool `json:"by_meaning"`
}

// List answers a request for the list.
func (s *Service) List(ctx context.Context, req listquery.Request) (Page, error) {
	readOwn(ctx, s.DB, nil)
	all, _, err := s.read(ctx)
	if err != nil {
		return Page{}, err
	}
	out := Page{ByMeaning: s.ByMeaning}
	out.Catalogs, out.Counts = s.catalogs().Of(all, req)
	return out, nil
}

// Fields are the filters and orders of the list.
func (s *Service) Fields() listquery.Fields { return s.catalogs().Fields() }

func (*Service) catalogs() listquery.Memory[Catalog] {
	return listquery.Memory[Catalog]{
		Text: func(c Catalog) []string { return c.words },
		Name: func(c Catalog) []string { return []string{c.Name} },
		Filters: map[string]func(Catalog) []string{
			byStateKey: func(c Catalog) []string { return []string{c.State} },
			"format":   func(c Catalog) []string { return c.Formats },
			"used": func(c Catalog) []string {
				if len(c.Connections) == 0 {
					return []string{"no"}
				}
				return []string{"yes"}
			},
		},
		Labels: map[string]func(string) string{
			byStateKey: func(v string) string { return stateWords[v] },
			"format":   func(v string) string { return labels[v] },
			"used":     func(v string) string { return map[string]string{"no": notUsed, "yes": "Used"}[v] },
		},
		Sorts: map[string]func(a, b Catalog) int{
			byStateKey:    byState,
			"name":        func(a, b Catalog) int { return namesort.Compare(a.Name, b.Name) },
			"version":     func(a, b Catalog) int { return namesort.Compare(a.Version, b.Version) },
			"operations":  func(a, b Catalog) int { return cmp.Compare(a.Operations, b.Operations) },
			"connections": func(a, b Catalog) int { return cmp.Compare(len(a.Connections), len(b.Connections)) },
			"added":       func(a, b Catalog) int { return a.AddedAt.Compare(b.AddedAt) },
		},
		Default: func(a, b Catalog) int {
			return cmp.Or(byState(a, b), namesort.Compare(a.Name, b.Name), namesort.Compare(b.Version, a.Version), strings.Compare(a.ID, b.ID))
		},
	}
}

const (
	notUsed = "Not used"
	// byStateKey names the filter and the order by state.
	byStateKey = "state"
)

// byState puts what needs an administrator first. The states nobody has to act
// on are one group, so a search being prepared does not move a catalog about.
func byState(a, b Catalog) int { return cmp.Compare(urgency(a.State), urgency(b.State)) }

func urgency(state string) int { return min(rank(state), rank(SearchWaiting)) }

func sortVersions(list []Catalog) {
	slices.SortFunc(list, func(a, b Catalog) int {
		return cmp.Or(namesort.Compare(b.Version, a.Version), strings.Compare(a.ID, b.ID))
	})
}

// read is every catalog, and the descriptions of each.
func (s *Service) read(ctx context.Context) ([]Catalog, map[string][]Description, error) {
	var all []Catalog
	var of map[string][]Description
	var users map[string][]apicatalog.UsingConnection
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { all, err = s.headers(gctx); return err })
	g.Go(func() (err error) { of, err = s.describe(gctx); return err })
	g.Go(func() (err error) {
		if users, err = s.Connections(gctx); err != nil {
			return fmt.Errorf("reading the connections of the catalogs: %w", err)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return nil, nil, fmt.Errorf("reading the catalogs: %w", err)
	}
	for i := range all {
		all[i].fill(of[all[i].ID], users[all[i].ID])
	}
	return all, of, nil
}

func (s *Service) headers(ctx context.Context) ([]Catalog, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, COALESCE(NULLIF(display_name, ''), name), version, description, created_by, created_at,
		updated_at, CASE WHEN changed_at = updated_at THEN changed_by ELSE '' END, changed_at FROM api_catalogs`)
	if err != nil {
		return nil, fmt.Errorf("reading the API catalogs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Catalog{}
	for rows.Next() {
		var c Catalog
		var updated time.Time
		if err := rows.Scan(&c.ID, &c.Name, &c.Version, &c.Description, &c.AddedBy, &c.AddedAt, &updated, &c.ChangedBy, &c.ChangedAt); err != nil {
			return nil, fmt.Errorf("reading an API catalog: %w", err)
		}
		c.Revision, c.Portal = catalogRevision(updated), apicatalog.BuiltIn(c.ID)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the API catalogs: %w", err)
	}
	return out, nil
}

func (c *Catalog) fill(list []Description, users []apicatalog.UsingConnection) {
	c.State, c.Descriptions, c.Formats = worst(list), len(list), []string{}
	c.Connections = append([]apicatalog.UsingConnection{}, users...)
	c.words = []string{c.Name, c.Version, "version " + c.Version, c.ID, c.Description, stateWords[c.State]}
	for _, d := range list {
		c.Operations += d.Operations
		c.words = append(c.words, d.Name, d.Title, labels[d.Format])
		if !slices.Contains(c.Formats, d.Format) {
			c.Formats = append(c.Formats, d.Format)
		}
	}
	slices.Sort(c.Formats)
	for _, u := range users {
		c.words = append(c.words, u.Name)
	}
	if len(users) == 0 {
		c.words = append(c.words, notUsed)
	}
}
