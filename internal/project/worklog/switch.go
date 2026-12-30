package worklog

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
)

// ProjectLog is a log as a project's settings show it.
type ProjectLog struct {
	Log          string   `json:"log" example:"time"`
	Label        string   `json:"label" example:"Time"`
	Description  string   `json:"description"`
	On           []string `json:"on"`
	EveryProject bool     `json:"every_project"`
	IsOn         bool     `json:"is_on"`
}

// InProject is every log and whether it is on in a project the actor opens.
func (s *Service) InProject(ctx context.Context, actor project.Actor, id string) ([]ProjectLog, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !r.Opens(id) {
		return nil, ErrNotFound
	}
	return s.switches(ctx, r.Logs, id)
}

// switches is every one of logs, and whether it is on in a project.
func (s *Service) switches(ctx context.Context, logs []logdef.Log, id string) ([]ProjectLog, error) {
	on, err := s.Logs.Where(ctx, logs, []string{id})
	if err != nil {
		return nil, err
	}
	out := make([]ProjectLog, 0, len(logs))
	for _, l := range logs {
		out = append(out, ProjectLog{Log: l.Key, Label: l.Label, Description: l.Description, On: l.On, EveryProject: l.EveryProject, IsOn: on[l.ID][id]})
	}
	return out, nil
}

// Turn turns a log on or off for a project and the ones below it that do not
// say otherwise. Its Lead does. Turned off, a log takes no more entries, and the
// ones it has stay and count.
func (s *Service) Turn(ctx context.Context, actor project.Actor, id, key string, on bool) ([]ProjectLog, error) {
	r, err := s.Read(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !r.Opens(id) {
		return nil, ErrNotFound
	}
	if !r.Leads(id) {
		return nil, notAllowed("a Lead of this project turns its logs on or off")
	}
	l, err := r.Log(key)
	if err != nil {
		return nil, err
	}
	was, err := s.Logs.Where(ctx, r.Logs, []string{id})
	if err != nil {
		return nil, err
	}
	if was[l.ID][id] != on {
		if err := s.Logs.Turn(ctx, actor.Email, id, l, on); err != nil {
			return nil, err
		}
		s.record(ctx, actor, "turn_log", map[string]any{"project": id, detailLog: l.Key, "on": on})
	}
	return s.switches(ctx, r.Logs, id)
}
