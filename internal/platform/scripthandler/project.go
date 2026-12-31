package scripthandler

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Projects keeps the project handlers of a deployment that has projects (#3740,
// inproject.Handlers). Who may have one is its to say.
type Projects interface {
	// Set keeps the handler a request describes. runs is asked, before anything is
	// kept, whether the script runs in the environment the handler would have.
	Set(ctx context.Context, req SetRequest, runs func(environment string) error) (*InProject, error)
	Get(ctx context.Context, sc *script.Script, id string) (*InProject, error)
	Enable(ctx context.Context, id string, enabled bool, c Caller) error
	Move(ctx context.Context, id, environment, who string) error
	Delete(ctx context.Context, id string) error
}

// InProject is one project handler as the commands report it, with what a save
// says.
type InProject struct {
	Fields      map[string]any
	Environment string
	Enabled     bool
	Said        string
}

// ProjectCondition is what a change has to meet to start the script: State is
// Blocked.
type ProjectCondition struct {
	What string `json:"what" example:"State" enums:"State,Assignee,Epic,Logbook,Priority"`
	Is   string `json:"is" example:"Blocked"`
}

var projects atomic.Pointer[Projects]

// HaveProjects makes p keep the project handlers of this process. The server
// calls it when it puts projects together.
func HaveProjects(p Projects) { projects.Store(&p) }

// inProjects is what keeps them, or the refusal of a deployment without projects.
func inProjects() (Projects, error) {
	if p := projects.Load(); p != nil {
		return *p, nil
	}
	return nil, fmt.Errorf("this deployment has no projects for a script to run for: %w", ErrInvalid)
}

// setProject runs the script for what happens in a project.
func (s *Service) setProject(ctx context.Context, req SetRequest) (map[string]any, error) {
	p, err := inProjects()
	if err != nil {
		return nil, err
	}
	if err := s.checkEnvironment(ctx, req.Script, req.Environment); err != nil {
		return nil, err
	}
	h, err := p.Set(ctx, req, func(environment string) error { return s.checkEventRun(ctx, req.Script, environment) })
	if err != nil {
		return nil, storeOr(err)
	}
	h.Fields["message"] = strings.TrimSpace(h.Said + offNote(h.Enabled) + " " + s.environmentNote(ctx, req.Script, h.Environment))
	return h.Fields, nil
}

// describeProject is one project handler with what the next thing that happens
// does: the version it runs, or why it runs none.
func (s *Service) describeProject(ctx context.Context, h Handler, sc *script.Script) (map[string]any, error) {
	p, err := inProjects()
	if err != nil {
		return nil, err
	}
	one, err := p.Get(ctx, sc, h.ID)
	if err != nil {
		return nil, storeOr(err)
	}
	return s.withEvent(ctx, one.Fields, sc, one.Environment), nil
}

// inProject does one thing with a project handler.
func inProject(do func(p Projects) error) error {
	p, err := inProjects()
	if err != nil {
		return err
	}
	if err := do(p); err != nil {
		return storeOr(err)
	}
	return nil
}
