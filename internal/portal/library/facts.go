package library

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"
)

// Facts is what a row shows of its kind besides the name and the owner (#3654).
// Each is left out for the kinds it says nothing of.
type Facts struct {
	// OpenItems and LateItems are the unfinished Work items of a project, and
	// those of them past their day.
	OpenItems *int `json:"open_items,omitempty" example:"14"`
	LateItems *int `json:"late_items,omitempty" example:"1"`
	// LeadEmail is a project's first Lead, or LeadPersona the persona that is.
	LeadEmail   string `json:"lead_email,omitempty" example:"jane@example.com"`
	LeadPersona string `json:"lead_persona,omitempty" example:"Analyst"`
	// ChangedBy is who last changed a knowledge page.
	ChangedBy string `json:"changed_by,omitempty" example:"jane@example.com"`
	// Library, LibraryName and Path are where a file is, in the words of
	// GET /resources/list, and SizeBytes how large it is.
	Library     string `json:"library,omitempty" example:"project:prj_01"`
	LibraryName string `json:"library_name,omitempty" example:"Harbor Street"`
	Path        string `json:"path,omitempty" example:"maps"`
	SizeBytes   *int64 `json:"size_bytes,omitempty" example:"57344"`
	// AvailableTo is who has a prompt: everyone, the people of some personas,
	// whom it was shared with, or its owner alone.
	AvailableTo string `json:"available_to,omitempty" enums:"everyone,personas,shared,owner" example:"everyone"`
	// Personas is what people call the personas a prompt is for.
	Personas []string `json:"personas,omitempty" example:"Analyst"`
	// Runs is how often a prompt was run, where runs are recorded.
	Runs *int64 `json:"runs,omitempty" example:"212"`
	// LastRun is how an automation's last finished run ended.
	LastRun string `json:"last_run,omitempty" enums:"succeeded,failed" example:"succeeded"`
	// Environment is the last environment of an application, and Release what
	// it runs, 0 for nothing yet.
	Environment string `json:"environment,omitempty" example:"prod"`
	Release     *int   `json:"release,omitempty" example:"12"`
	// Address is where visitors reach a site.
	Address string `json:"address,omitempty" example:"https://stores.example.com"`
}

const (
	collectionFacts = `
		SELECT cs.collection_id, count(DISTINCT ci.asset_id)
		  FROM portal_collection_sections cs
		  JOIN portal_collection_items ci ON ci.section_id = cs.id
		  JOIN portal_assets a ON a.id = ci.asset_id AND a.deleted_at IS NULL
		 WHERE cs.collection_id = ANY($1) GROUP BY 1`

	automationFacts = `
		SELECT s.id::text, r.status
		  FROM scripts s
		 CROSS JOIN LATERAL (SELECT r.status FROM script_runs r
		                      WHERE r.script_id = s.id AND r.status IN ('succeeded', 'failed')
		                      ORDER BY r.created_at DESC, r.id DESC LIMIT 1) r
		 WHERE s.id::text = ANY($1)`

	applicationFacts = `
		SELECT DISTINCT ON (a.name) a.name, e.name, e.release
		  FROM applications a JOIN application_environments e ON e.application_id = a.id
		 WHERE a.name = ANY($1) ORDER BY a.name, e.position DESC`

	// A project without a Lead of its own has those of the nearest one above
	// that names some, as the list of projects has it.
	projectFacts = `
		WITH RECURSIVE up AS (
			SELECT p.id AS of, p.id, p.parent_id, 0 AS far FROM projects p WHERE p.id = ANY($1)
			UNION ALL
			SELECT up.of, p.id, p.parent_id, up.far + 1 FROM up JOIN projects p ON p.id = up.parent_id WHERE up.far < 20
		)
		SELECT DISTINCT ON (up.of) up.of, m.email, m.persona
		  FROM up JOIN project_members m ON m.project_id = up.id AND m.role = 'lead'
		 ORDER BY up.of, up.far, lower(m.email), m.persona`
)

const errFact = "scanning what an entry shows: %w"

// kindFacts is a kind's statement, and what puts one row of it into the items.
type kindFacts struct {
	query string
	into  func(*sql.Rows, map[string]*Item) error
}

var factsByKind = map[Kind]kindFacts{
	KindCollection: {collectionFacts, func(rows *sql.Rows, of map[string]*Item) error {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return fmt.Errorf(errFact, err)
		}
		set(of, id, func(it *Item) { it.Assets = &n })
		return nil
	}},
	KindAutomation: {automationFacts, func(rows *sql.Rows, of map[string]*Item) error {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			return fmt.Errorf(errFact, err)
		}
		set(of, id, func(it *Item) { it.LastRun = status })
		return nil
	}},
	KindApplication: {applicationFacts, func(rows *sql.Rows, of map[string]*Item) error {
		var name, env string
		var release int
		if err := rows.Scan(&name, &env, &release); err != nil {
			return fmt.Errorf(errFact, err)
		}
		set(of, name, func(it *Item) { it.Environment, it.Release = env, &release })
		return nil
	}},
	KindProject: {projectFacts, func(rows *sql.Rows, of map[string]*Item) error {
		var id, email, persona string
		if err := rows.Scan(&id, &email, &persona); err != nil {
			return fmt.Errorf(errFact, err)
		}
		set(of, id, func(it *Item) { it.LeadEmail, it.LeadPersona = email, persona })
		return nil
	}},
}

// facts adds what this package's own statements say of the rows, one statement
// for each kind that is among them.
func (s *Store) facts(ctx context.Context, items []Item) error {
	g, gctx := errgroup.WithContext(ctx)
	for kind, read := range factsByKind {
		of := map[string]*Item{}
		for i := range items {
			if items[i].Kind == kind {
				of[items[i].ID] = &items[i]
			}
		}
		if len(of) == 0 {
			continue
		}
		g.Go(func() error { return s.factsOf(gctx, read.query, of, read.into) })
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("reading what the items of a library are: %w", err)
	}
	return nil
}

func set(of map[string]*Item, id string, to func(*Item)) {
	if it := of[id]; it != nil {
		to(it)
	}
}

func (s *Store) factsOf(ctx context.Context, query string, of map[string]*Item, into func(*sql.Rows, map[string]*Item) error) error {
	ids := make([]string, 0, len(of))
	for id, it := range of {
		ids = append(ids, id)
		if it.Kind == KindCollection {
			it.Assets = new(int) // one that holds nothing has no row
		}
	}
	rows, err := s.db.QueryContext(ctx, query, pq.Array(ids))
	if err != nil {
		return fmt.Errorf("asking for the facts of a kind: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := into(rows, of); err != nil {
			return err
		}
	}
	return ended(rows)
}
