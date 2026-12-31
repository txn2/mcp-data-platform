// Package inproject keeps the handlers that run a script for what happens in a
// project (#3740), for the commands every kind of handler has. Who may have one
// is the project's to say (projectrun.Rules): a Lead for their own project, an
// administrator for any or for every one. A handler is of whoever set it last,
// and their right to it is asked again for each run.
package inproject

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/projectrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Handlers is scripthandler.Projects over a deployment's projects.
type Handlers struct {
	Store *projectrun.Store
	Rules *projectrun.Rules
}

// errNotLead refuses a project the caller does not lead and one that is not there
// in the same words, so the answer tells nobody which it is.
var errNotLead = fmt.Errorf("only a Lead of the project or an administrator can run an automation for what happens in it: %w", scripthandler.ErrNotAllowed)

// Set keeps the handler req describes.
func (s *Handlers) Set(ctx context.Context, req scripthandler.SetRequest, runs func(environment string) error) (*scripthandler.InProject, error) {
	want, err := s.wanted(ctx, req)
	if err != nil {
		return nil, err
	}
	if err := s.mayRunIn(ctx, req.Caller, want.Project); err != nil {
		return nil, err
	}
	if err := runs(want.Environment); err != nil {
		return nil, err
	}
	if want.ID != "" {
		if err := s.Store.Change(ctx, want); err != nil {
			return nil, noProject(err)
		}
		if want, err = s.Store.Handler(ctx, want.ID); err != nil {
			return nil, err
		}
		return answer(req.Script, want, fmt.Sprintf("Project handler %s is saved.", want.ID)), nil
	}
	if want, err = s.Store.Add(ctx, want); err != nil {
		return nil, noProject(err)
	}
	where := want.ProjectName
	if want.Project == "" {
		where = "every project"
	}
	return answer(req.Script, want, fmt.Sprintf("What happens in %s runs %s once for each call, with it on run.project_event.", where, req.Script.Name)), nil
}

func noProject(err error) error {
	if errors.Is(err, projectrun.ErrNoProject) {
		return fmt.Errorf("no project has that id; manage_project list says the ids: %w", scripthandler.ErrInvalid)
	}
	return err
}

// mayRunIn is the rule of who has a handler for a project.
func (s *Handlers) mayRunIn(ctx context.Context, c scripthandler.Caller, id string) error {
	a := s.Rules.Person(c.Email, c.Roles)
	a.Admin = a.Admin || c.Admin
	ok, err := s.Rules.Allows(ctx, a, id)
	switch {
	case err != nil || ok:
		return err
	case id == "":
		return fmt.Errorf("only an administrator can run an automation for every project; name one that you lead: %w", scripthandler.ErrNotAllowed)
	}
	return errNotLead
}

// wanted is the handler as req would have it: what the one there is keeps, and
// what req sets.
func (s *Handlers) wanted(ctx context.Context, req scripthandler.SetRequest) (*projectrun.Handler, error) {
	want, err := s.start(ctx, req)
	if err != nil {
		return nil, err
	}
	want.SetBy, want.SetRoles = req.Email, req.Roles
	if req.Project != nil {
		want.Project = *req.Project
	}
	if req.SubProjects != nil {
		want.SubProjects = *req.SubProjects
	}
	want.SubProjects = want.SubProjects && want.Project != ""
	if req.Enabled != nil {
		want.Enabled = *req.Enabled
	}
	if req.Environment != "" {
		want.Environment = req.Environment
	}
	return want, setWhat(req, want)
}

// start is the handler req changes, or a new one.
func (s *Handlers) start(ctx context.Context, req scripthandler.SetRequest) (*projectrun.Handler, error) {
	if req.Handler != "" {
		return s.Store.Handler(ctx, req.Handler)
	}
	if req.Project == nil {
		return nil, fmt.Errorf("project says where: a project's id, which manage_project list says, or all: %w", scripthandler.ErrInvalid)
	}
	held, err := s.Store.Count(ctx, req.Script.ID)
	if err != nil {
		return nil, err
	}
	if held >= scripthandler.MaxPerKind {
		return nil, fmt.Errorf("script %s already has %d project handlers, the most a script may hold: %w", req.Script.Name, held, scripthandler.ErrNotAllowed)
	}
	return &projectrun.Handler{ScriptID: req.Script.ID, Enabled: true}, nil
}

// setWhat sets what the handler runs for.
func setWhat(req scripthandler.SetRequest, want *projectrun.Handler) error {
	for _, e := range req.Events {
		if !slices.Contains(projectevent.On, e) {
			return fmt.Errorf("unknown event %q: events are %s: %w", e, strings.Join(projectevent.On, ", "), scripthandler.ErrInvalid)
		}
	}
	if len(req.Events) > 0 {
		want.Events = slices.DeleteFunc(slices.Clone(projectevent.On), func(e string) bool { return !slices.Contains(req.Events, e) })
	}
	if len(want.Events) == 0 {
		return fmt.Errorf("say what runs it: events is a list of %s: %w", strings.Join(projectevent.On, ", "), scripthandler.ErrInvalid)
	}
	if req.OnlyWhen == nil {
		return nil
	}
	only := make([]happened.Condition, len(*req.OnlyWhen))
	for i, c := range *req.OnlyWhen {
		only[i] = happened.Condition(c)
	}
	checked, err := happened.CheckConditions(only)
	if err != nil {
		return fmt.Errorf("only_when: %s: %w", err.Error(), scripthandler.ErrInvalid)
	}
	want.OnlyWhen = checked
	return nil
}

// answer is one project handler as the commands report it.
func answer(sc *script.Script, h *projectrun.Handler, said string) *scripthandler.InProject {
	out := map[string]any{
		"handler": h.ID, "kind": scripthandler.KindProject, "name": sc.Name,
		"project": h.Project, "project_name": h.ProjectName, "sub_projects": h.SubProjects, "events": h.Events, "only_when": h.OnlyWhen,
		"enabled": h.Enabled, "environment": h.Environment, "set_by": h.SetBy,
		"created_by": h.CreatedBy, "created_at": h.CreatedAt, "updated_by": h.UpdatedBy, "updated_at": h.UpdatedAt,
	}
	if h.OnlyWhen == nil {
		out["only_when"] = []happened.Condition{}
	}
	if h.NotRun != nil {
		out["events_not_run"] = h.NotRun
	}
	if h.Last != nil {
		out["last_run"] = h.Last
	}
	return &scripthandler.InProject{Fields: out, Environment: h.Environment, Enabled: h.Enabled, Said: said}
}

// Get is one handler, with why it starts nothing any more.
func (s *Handlers) Get(ctx context.Context, sc *script.Script, id string) (*scripthandler.InProject, error) {
	h, err := s.Store.Handler(ctx, id)
	if err != nil {
		return nil, err
	}
	stopped, err := s.Rules.Stopped(ctx, h)
	if err != nil {
		return nil, err
	}
	out := answer(sc, h, "")
	if stopped != "" {
		out.Fields["stopped"] = stopped
	}
	return out, nil
}

// Enable turns a handler on or off. Turning one on is held to the rule adding one
// is, and makes it the caller's; turning one off is anyone's who may act on the
// script.
func (s *Handlers) Enable(ctx context.Context, id string, enabled bool, c scripthandler.Caller) error {
	if !enabled {
		return s.Store.Disable(ctx, id, c.Email)
	}
	h, err := s.Store.Handler(ctx, id)
	if err != nil {
		return err
	}
	if err := s.mayRunIn(ctx, c, h.Project); err != nil {
		return err
	}
	return s.Store.Enable(ctx, id, c.Email, c.Roles)
}

// Move sets the environment the handler's runs execute in.
func (s *Handlers) Move(ctx context.Context, id, environment, who string) error {
	return s.Store.Move(ctx, id, environment, who)
}

// Delete removes the handler.
func (s *Handlers) Delete(ctx context.Context, id string) error {
	return s.Store.Delete(ctx, id)
}
