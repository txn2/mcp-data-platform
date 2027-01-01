package projectdate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkundo"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// The changes of a date that can be taken back.
const (
	kindAdded   = "project_date_added"
	kindChanged = "project_date_changed"
	kindRemoved = "project_date_removed"
)

// before is a date as it was, and the version the change made. A change made
// since refuses to take it back.
type before struct {
	Project string `json:"project"`
	Name    string `json:"name"`
	First   string `json:"first"`
	Last    string `json:"last,omitempty"`
	Note    string `json:"note,omitempty"`
	Link    string `json:"link,omitempty"`
	Made    int    `json:"made"`
}

// step is how the date is put back to what it is here, after a change that made
// it the version made.
func (d *stored) step(kind, by string, made int) undo.Step {
	return undo.Step{Kind: kind, Subject: d.ID, By: by, Before: before{
		Project: d.Project, Name: d.Name, First: d.First, Last: d.Last, Note: d.Note, Link: d.Link, Made: made,
	}}
}

func (s *Service) keep(ctx context.Context, tx *sql.Tx, step undo.Step) (*undo.Ticket, error) {
	t, err := s.Steps.Keep(ctx, tx, step)
	if err != nil {
		return nil, fmt.Errorf("keep how a date was: %w", err)
	}
	return t, nil
}

// Register names how each change is taken back. It is called while the server
// is put together; actor is the caller of a request.
func (s *Service) Register(actor func(ctx context.Context) (project.Actor, bool)) {
	door, may := undo.Route("POST", "/api/v1/portal/projects/{id}/dates"), linkundo.MayChange(s.Projects, actor, changing)
	s.Steps.Register(kindAdded, door, may, s.back(projectevent.DateRemoved))
	s.Steps.Register(kindChanged, door, may, s.back(projectevent.DateChanged))
	s.Steps.Register(kindRemoved, door, may, s.back(projectevent.DateRestored))
}

// back puts a date back to what it was before a change, which the history has as
// action. One that was added is deleted.
func (s *Service) back(action string) undo.Restore {
	return func(ctx context.Context, by, id string, raw json.RawMessage) error {
		var was before
		if err := json.Unmarshal(raw, &was); err != nil {
			return fmt.Errorf("read how a date was: %w", err)
		}
		return s.inTx(ctx, func(tx *sql.Tx) error {
			d, err := held(ctx, tx, was.Project, id)
			if errors.Is(err, ErrNotThere) || err == nil && d.Version != was.Made {
				return undo.ErrChanged
			}
			if err != nil {
				return err
			}
			now := d.days()
			d.Name, d.First, d.Last, d.Note, d.Link = was.Name, was.First, was.Last, was.Note, was.Link
			d.Deleted = action == projectevent.DateRemoved
			if err := d.put(ctx, tx, by); err != nil {
				return err
			}
			return d.tell(ctx, tx, action, by, now)
		})
	}
}
