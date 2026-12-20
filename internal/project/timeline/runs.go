package timeline

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// Run is one run of an automation, as whoever opens the automation sees it:
// when, how it ended and where to open it, and nothing it was given or printed.
type Run struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Status string    `json:"status" example:"failed"`
	Path   string    `json:"path" example:"/portal/automations/scr_1/runs/run_1"`
}

// Runs is the runs of a range, newest first. Total is how many there are when
// more than are returned.
type Runs struct {
	Runs  []Run `json:"runs"`
	Total int   `json:"total"`
}

// Runs is what a run row opens to: one linked automation's runs of q's range.
func (s *Service) Runs(ctx context.Context, actor project.Actor, q Query, automation string) (*Runs, error) {
	q.Kinds, q.Actions, q.Actor = []string{project.KindAutomation}, []string{ActionRan}, ""
	if err := q.check(); err != nil {
		return nil, err
	}
	if q.From.IsZero() || q.To.IsZero() {
		return nil, refused("from and to are required")
	}
	v, err := s.view(ctx, actor, &q)
	if err != nil {
		return nil, err
	}
	it, opens := v.names[ref(project.KindAutomation, automation)]
	if !opens {
		return nil, project.ErrNotFound
	}
	out := &Runs{Runs: []Run{}}
	err = s.each(ctx, "runs", `
		SELECT r.id, r.created_at, r.status, count(*) OVER ()::int FROM script_runs r
		 WHERE r.script_id = $1 AND r.created_at >= $2 AND r.created_at < $3 AND `+ranSQL+`
		 ORDER BY r.created_at DESC, r.id DESC LIMIT $4`, []any{automation, q.From, q.To, maxRuns}, func(scan scanner) error {
		var r Run
		if err := scan(&r.ID, &r.At, &r.Status, &out.Total); err != nil {
			return err
		}
		r.At, r.Path = r.At.UTC(), it.Path+"/runs/"+url.PathEscape(r.ID)
		out.Runs = append(out.Runs, r)
		return nil
	})
	return out, err
}

// Choices is what the entries a reader sees can be narrowed by.
type Choices struct {
	Kinds   []string `json:"kinds"`
	Actions []string `json:"actions"`
	People  []string `json:"people"`
}

func (q *Query) choicesSQL(v *view) (stmt string, values []any) {
	a, with := statement(v)
	return with + `
		SELECT DISTINCT kind, action, lower(actor) FROM (` + q.changes(a) + `) x
		UNION SELECT 'automation', 'ran', '' FROM i WHERE i.kind = 'automation' AND EXISTS (SELECT 1 FROM script_runs r WHERE r.script_id = i.uid AND ` + ranSQL + `)`,
		a.values
}

// Choices reads the kinds, the actions and the people of every entry q's
// project shows actor, so a filter offers nothing they cannot see.
func (s *Service) Choices(ctx context.Context, actor project.Actor, q Query) (*Choices, error) {
	q = Query{Project: q.Project, IncludeSubProjects: q.IncludeSubProjects}
	if err := q.check(); err != nil {
		return nil, err
	}
	v, err := s.view(ctx, actor, &q)
	if err != nil {
		return nil, err
	}
	stmt, values := q.choicesSQL(v)
	kinds, actions, people := map[string]bool{}, map[string]bool{}, map[string]bool{}
	err = s.each(ctx, "timeline filters", stmt, values, func(scan scanner) error {
		var kind, action, who string
		if err := scan(&kind, &action, &who); err != nil {
			return err
		}
		kinds[kind], actions[action], people[who] = true, true, who != ""
		return nil
	})
	return &Choices{Kinds: held(Kinds, kinds), Actions: held(Actions, actions), People: sorted(people)}, err
}

// held is the members of order in set, in order.
func held(order []string, set map[string]bool) []string {
	out := []string{}
	for _, o := range order {
		if set[o] {
			out = append(out, o)
		}
	}
	return out
}

func sorted(set map[string]bool) []string {
	out := slices.DeleteFunc(slices.Sorted(maps.Keys(set)), func(k string) bool { return !set[k] })
	if out == nil {
		out = []string{}
	}
	return out
}
