// Package linkfilter is how a kind's list tool narrows its list to a project
// (#2990) without knowing how projects are stored: the project and
// include_sub_projects parameters every such tool takes, and the process-wide
// source the projects feature installs, answering which items of a kind are
// linked to a project the caller can open.
package linkfilter

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// The kinds a list tool narrows by, as project links name them.
const (
	KindAsset       = project.KindAsset
	KindCollection  = project.KindCollection
	KindAutomation  = project.KindAutomation
	KindApplication = project.KindApplication
	KindSite        = project.KindSite
	KindPrompt      = project.KindPrompt
)

// Source is the ids of the items of kind linked to project, and with sub to
// its sub-projects the caller can open; an error, worded for the caller, when
// the caller cannot open the project.
type Source func(ctx context.Context, projectID, kind string, sub bool) ([]string, error)

//nolint:gochecknoglobals // one process-wide source, installed at startup
var source atomic.Pointer[Source]

// Install sets where linked items are read from; nil removes it.
func Install(s Source) {
	if s == nil {
		source.Store(nil)
		return
	}
	source.Store(&s)
}

// ErrUnavailable is a project filter on a deployment with no projects.
var ErrUnavailable = errors.New("this deployment has no projects to filter by")

// Filter is the two parameters a list tool takes.
type Filter struct {
	Project            string `json:"project,omitempty"`
	IncludeSubProjects bool   `json:"include_sub_projects,omitempty"`
}

// IDs is the ids f narrows a list of kind to, and whether it narrows at all:
// a filter naming no project narrows nothing. An empty, narrowing set means
// the list is empty.
func (f Filter) IDs(ctx context.Context, kind string) (ids []string, narrows bool, err error) {
	if f.Project == "" {
		return nil, false, nil
	}
	s := source.Load()
	if s == nil {
		return nil, true, ErrUnavailable
	}
	ids, err = (*s)(ctx, f.Project, kind, f.IncludeSubProjects)
	if err != nil {
		return nil, true, err
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, true, nil
}

// Keep reports whether id stays in a list narrowed to ids.
func Keep(ids []string, narrows bool, id string) bool {
	return !narrows || slices.Contains(ids, id)
}

// Properties are the schema properties of the two parameters, for a list of
// noun (assets, automations, ...).
func Properties(noun string) map[string]any {
	return map[string]any{
		"project": map[string]any{
			"type":        "string",
			"description": "list only the " + noun + " linked to this project (its id, from manage_project), as the portal's Project filter does. A project you are not on the team of is refused.",
		},
		"include_sub_projects": map[string]any{
			"type":        "boolean",
			"description": "with project, also the " + noun + " linked to its sub-projects (default false).",
		},
	}
}
