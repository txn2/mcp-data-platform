package filelist

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Person is somebody who has signed in.
type Person struct {
	Email, Name string
	// Subject is the id their files are kept by.
	Subject string
	// Persona and PersonaName are what they resolve to, and Outside whether
	// that is a persona for people from outside.
	Persona, PersonaName string
	Outside              bool
}

// PersonRow is somebody with the files they have.
type PersonRow struct {
	// Library is their library in ?library=, by their address.
	Library string `json:"library" example:"user:nora@example.com"`
	Email   string `json:"email" example:"nora@example.com"`
	Name    string `json:"name" example:"Nora Lind"`
	// ID is the id of somebody whose address is not known.
	ID          string `json:"id,omitempty" example:"7f3c2a91-e04b"`
	Persona     string `json:"persona,omitempty" example:"supplier"`
	PersonaName string `json:"persona_name,omitempty" example:"Supplier"`
	// Responsible is the address of the person who added them.
	Responsible string `json:"responsible,omitempty" example:"sam@example.com"`
	Holds
	MayChange bool `json:"may_change"`
}

// PeoplePage is a page of people.
type PeoplePage struct {
	Items []PersonRow `json:"items"`
	listquery.Counts
}

var peopleList = listquery.Memory[PersonRow]{
	Text: func(p PersonRow) []string { return []string{p.Name, p.Email, p.ID, p.PersonaName} },
	Filters: map[string]func(PersonRow) []string{
		"persona": func(p PersonRow) []string { return []string{p.Persona} },
		filterNew: func(p PersonRow) []string {
			if p.New > 0 {
				return []string{yes}
			}
			return nil
		},
	},
	Sorts: map[string]func(a, b PersonRow) int{
		"name":   func(a, b PersonRow) int { return strings.Compare(shown(a), shown(b)) },
		"files":  func(a, b PersonRow) int { return cmp.Compare(a.Files, b.Files) },
		"size":   func(a, b PersonRow) int { return cmp.Compare(a.SizeBytes, b.SizeBytes) },
		"newest": newestFirst,
	},
	Default: func(a, b PersonRow) int {
		return cmp.Or(newestFirst(b, a), strings.Compare(shown(a), shown(b)), strings.Compare(a.Library, b.Library))
	},
}

func shown(p PersonRow) string { return strings.ToLower(cmp.Or(p.Name, p.Email, p.ID)) }

func newestFirst(a, b PersonRow) int {
	at := func(t *time.Time) time.Time {
		if t == nil {
			return time.Time{}
		}
		return *t
	}
	return at(a.NewestAt).Compare(at(b.NewestAt))
}

// People lists the people from outside, or for an administrator the
// colleagues who have files, with what each has.
func (s *Store) People(ctx context.Context, c Caller, outside bool, req listquery.Request) (*PeoplePage, error) {
	var all []Person
	var by map[resource.ScopeFilter]Holds
	var added map[string]string
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { all, err = s.Everyone(gctx); return err })
	g.Go(func() (err error) { by, err = c.scopeRows(gctx, s.DB); return err })
	g.Go(func() (err error) { added, err = s.addedBy(gctx); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("listing people: %w", err)
	}
	rows, counts := peopleList.Of(c.persons(all, by, added, outside), req)
	return &PeoplePage{Items: rows, Counts: counts}, nil
}

// persons is a row for each person from outside, or for each colleague with
// files and each owner of files the directory does not have.
func (c Caller) persons(all []Person, by map[resource.ScopeFilter]Holds, added map[string]string, outside bool) []PersonRow {
	rows, taken := []PersonRow{}, map[string]bool{"": true}
	for _, id := range c.own() {
		taken[id] = true
	}
	claims := c.judged(nil)
	for _, p := range all {
		row := PersonRow{Library: "user:" + p.Email, Email: p.Email, Name: p.Name, Persona: p.Persona, PersonaName: p.PersonaName, Responsible: added[strings.ToLower(p.Email)]}
		for _, id := range []string{p.Email, p.Subject} {
			if taken[id] {
				continue
			}
			taken[id] = true
			row.add(by[resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: id}])
			row.MayChange = row.MayChange || resource.CanWriteScope(claims, resource.ScopeUser, id)
		}
		if p.Outside == outside && (outside || row.Files > 0) {
			rows = append(rows, row)
		}
	}
	if outside {
		return rows
	}
	return append(rows, unknown(by, taken)...)
}

// unknown is a row for each owner of files whom the directory does not have.
func unknown(by map[resource.ScopeFilter]Holds, taken map[string]bool) []PersonRow {
	var rows []PersonRow
	for l, h := range by {
		if l.Scope != resource.ScopeUser || taken[l.ScopeID] {
			continue
		}
		row := PersonRow{Library: "user:" + l.ScopeID, Holds: h, MayChange: true}
		if strings.Contains(l.ScopeID, "@") {
			row.Email = l.ScopeID
		} else {
			row.ID = l.ScopeID
		}
		rows = append(rows, row)
	}
	return rows
}

func (s *Store) addedBy(ctx context.Context) (map[string]string, error) {
	return s.pairs(ctx, `SELECT LOWER(email), added_by FROM users WHERE added_by LIKE '%@%' AND LOWER(added_by) <> LOWER(email)`)
}

// peopleNames is the name or the address of whose libraries the ids are.
func (s *Store) peopleNames(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	return s.pairs(ctx, namesSQL, pq.Array(ids))
}

// namesSQL reads the name of the person of each library.
var namesSQL = "SELECT resources.scope_id, " + listquery.NameOf(personOf) + " FROM unnest($1::text[]) resources(scope_id)"

func (s *Store) pairs(ctx context.Context, query string, args ...any) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading people: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("reading people: %w", err)
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading people: %w", err)
	}
	return out, nil
}
