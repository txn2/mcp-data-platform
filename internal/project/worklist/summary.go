package worklist

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/url"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// Tally is how many work items there are, by where they stand.
type Tally struct {
	// Open is the backlog, to do and blocked items together, and Late those of
	// them that are past their due date.
	Open    int `json:"open" example:"12"`
	Backlog int `json:"backlog" example:"3"`
	Todo    int `json:"todo" example:"7"`
	Blocked int `json:"blocked" example:"2"`
	Late    int `json:"late" example:"1"`
	Closed  int `json:"closed" example:"5"`
}

func (t *Tally) add(more Tally) {
	t.Open += more.Open
	t.Backlog += more.Backlog
	t.Todo += more.Todo
	t.Blocked += more.Blocked
	t.Late += more.Late
	t.Closed += more.Closed
}

// SummaryRow is the work of one person or one project.
type SummaryRow struct {
	// Key is the person's address, empty for work assigned to nobody, or the
	// project's id.
	Key string `json:"key" example:"sam@example.com"`
	// Name is the person's or the project's name.
	Name string `json:"name" example:"Sam Ortiz"`
	// Parent is the id of the project above, when the reader opens it.
	Parent string `json:"parent,omitempty" example:"prj_7c1f..."`
	Tally
}

// Summary is who has what, or how much each project has.
type Summary struct {
	By    string       `json:"by" example:"person"`
	Rows  []SummaryRow `json:"rows"`
	Total Tally        `json:"total"`
}

// columns are the numbers of a Tally, in the order scan reads them.
var columns = []string{
	"count(*) FILTER (WHERE state <> 'closed')", "count(*) FILTER (WHERE state = 'backlog')", "count(*) FILTER (WHERE state = 'todo')",
	"count(*) FILTER (WHERE state = 'blocked')", "count(*) FILTER (WHERE late)", "count(*) FILTER (WHERE state = 'closed')",
}

// Summarize counts the work items a list with the same words would show, by
// person or by project. Only who or what has work has a row.
func (s *Service) Summarize(ctx context.Context, actor project.Actor, in Scope, by string, q url.Values) (*Summary, error) {
	if by = cmp.Or(by, person); by != person && by != byProject {
		return nil, &listquery.RefusedError{Msg: "by is person or project"}
	}
	a, err := s.ask(ctx, actor, in, q)
	if err != nil {
		return nil, err
	}
	if err := a.group(by, s.now()); err != nil {
		return nil, err
	}
	stmt, err := a.counted(columns...)
	if err != nil {
		return nil, err
	}
	out, names, above := &Summary{By: by, Rows: []SummaryRow{}}, a.names(), a.parents()
	if len(a.opens) == 0 {
		return out, nil
	}
	return out, a.Read(ctx, s.DB, stmt, func(rows *sql.Rows) error {
		var r SummaryRow
		if err := rows.Scan(&r.Key, &r.Name, &r.Open, &r.Backlog, &r.Todo, &r.Blocked, &r.Late, &r.Closed); err != nil {
			return fmt.Errorf("count work items: %w", err)
		}
		if by == byProject {
			r.Name, r.Parent = names[r.Key], above[r.Key]
		}
		out.Rows = append(out.Rows, r)
		out.Total.add(r.Tally)
		return nil
	})
}

// parents is the project above each one, where the reader opens both.
func (a *asked) parents() map[string]string {
	names, out := a.names(), map[string]string{}
	for _, p := range a.opens {
		if _, opens := names[p.ParentID]; opens {
			out[p.ID] = p.ParentID
		}
	}
	return out
}
