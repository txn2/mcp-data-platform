package projectrun

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
)

// Projects is the projects a person may do something with (*project.Service).
type Projects interface {
	Open(ctx context.Context, actor project.Actor, id, role, what string) (*project.Opened, error)
}

// Rules is who may have a handler and what its runs read. The server that puts
// projects together installs it.
type Rules struct {
	Projects Projects
	// Person is somebody by their address and roles, as a project reads them.
	Person func(email string, roles []string) project.Actor
	// Known is somebody by each set of roles the directory has for their address
	// now, and whether it has the address: a key's it may not.
	Known func(ctx context.Context, email string) (who []project.Actor, known bool, err error)
	// Names is what people are called, by address.
	Names    func(ctx context.Context, emails []string) (map[string]string, error)
	Happened *happened.Reader
}

var installed atomic.Pointer[Rules]

// Install makes r the rules of this process.
func Install(r *Rules) { installed.Store(r) }

// Installed is the rules, nil on a deployment without projects.
func Installed() *Rules { return installed.Load() }

// what names a handler in a refusal.
const what = "running an automation for what happens"

// Allows reports whether a person may have a handler for a project, "" for every
// one: a Lead of it, or an administrator. A project they do not open and one
// that is not there are both no.
func (r *Rules) Allows(ctx context.Context, a project.Actor, id string) (bool, error) {
	if a.Admin {
		return true, nil
	}
	if id == "" || a.Email == "" {
		return false, nil
	}
	_, err := r.Projects.Open(ctx, a, id, project.RoleLead, what)
	if errors.Is(err, project.ErrNotFound) || errors.Is(err, project.ErrNotAllowed) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading who leads the project: %w", err)
	}
	return true, nil
}

// gone is why a handler may not run any more, "" while whoever set it may have
// it: they are judged by the roles the directory has for them now, and one it
// does not know, a key, by those they had.
func (r *Rules) gone(ctx context.Context, h *Handler) (string, error) {
	who, known, err := r.Known(ctx, h.SetBy)
	if err != nil {
		return "", fmt.Errorf("reading who the handler is of: %w", err)
	}
	if !known {
		who = []project.Actor{r.Person(h.SetBy, h.SetRoles)}
	}
	for _, a := range who {
		if ok, err := r.Allows(ctx, a, h.Project); ok || err != nil {
			return "", err
		}
	}
	return r.sayGone(ctx, h), nil
}

func (r *Rules) sayGone(ctx context.Context, h *Handler) string {
	name := h.SetBy
	if names, err := r.Names(ctx, []string{h.SetBy}); err == nil && names[h.SetBy] != "" {
		name = names[h.SetBy]
	}
	if h.Project == "" {
		return name + " is no longer an administrator. An administrator can add it again."
	}
	return name + " no longer leads this project. A Lead can add it again."
}

// Stopped is why h starts nothing any more: that it was stopped, or that it will
// be when something happens. "" for a handler that is turned off by a person,
// and for one that runs.
func (r *Rules) Stopped(ctx context.Context, h *Handler) (string, error) {
	if h.Stopped != "" || !h.Enabled {
		return h.Stopped, nil
	}
	return r.gone(ctx, h)
}

// opens reports whether the author of a run opens the handler's own project.
func (r *Rules) opens(ctx context.Context, author project.Actor, h *Handler) (bool, error) {
	if h.Project == "" {
		return true, nil
	}
	opened, _, err := r.Happened.Opens(ctx, author)
	_, ok := opened[h.Project]
	return ok, err
}
