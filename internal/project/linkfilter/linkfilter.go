// Package linkfilter is how a kind's tool narrows its list to a project
// (#2990) or to an attribute's value (#3156) without knowing how either is
// stored: the parameters every such tool takes, and the process-wide sources
// the projects feature installs, answering which items of a kind are linked to
// a project the caller can open. The same parameters set an item's own
// attributes on an update (#3157).
package linkfilter

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrtool"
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
	KindResource    = project.KindResource
	// KindResourceFolder is a folder, known by resource.ScopeFilter.FolderItemID.
	KindResourceFolder = project.KindResourceFolder
)

// install puts s at the place a process-wide source is read from, or with none
// leaves the place empty.
func install[T any](at *atomic.Pointer[T], s T, none bool) {
	if none {
		at.Store(nil)
		return
	}
	at.Store(&s)
}

// Source is the ids of the items of kind linked to project, and with sub to
// its sub-projects the caller can open; an error, worded for the caller, when
// the caller cannot open the project.
type Source func(ctx context.Context, projectID, kind string, sub bool) ([]string, error)

// One process-wide source, installed at startup.
var source atomic.Pointer[Source]

// Install sets where linked items are read from; nil removes it.
func Install(s Source) {
	install(&source, s, s == nil)
}

// ByAttributes is the ids of the items of kind holding every value an attribute
// filter names, themselves or through a project the caller can open (#3156); an
// error, worded for the caller, when the filter is refused.
type ByAttributes func(ctx context.Context, kind string, filter json.RawMessage) ([]string, error)

// One process-wide source, installed at startup.
var byAttributes atomic.Pointer[ByAttributes]

// InstallAttributes sets where items are found by their attributes; nil
// removes it.
func InstallAttributes(s ByAttributes) {
	install(&byAttributes, s, s == nil)
}

// ErrUnavailable is a project filter on a deployment with no projects.
var ErrUnavailable = errors.New("this deployment has no projects to filter by")

// ErrNoAttributes is an attribute filter on a deployment with no attributes.
var ErrNoAttributes = errors.New("this deployment has no attributes to filter by")

// Filter is the parameters a kind's tool takes.
type Filter struct {
	Project            string `json:"project,omitempty"`
	IncludeSubProjects bool   `json:"include_sub_projects,omitempty"`
	// Attributes is the attribute filter of a list and the values of an
	// update, an object or a string of JSON.
	Attributes json.RawMessage `json:"attributes,omitempty"`
	attrtool.Groups
}

// Held is an item's attribute groups as the caller sees them.
type Held = []attribute.GroupView

// HeldBy is the attributes of one item, for a caller who opened it.
func HeldBy(ctx context.Context, kind, id string) Held {
	return attrtool.Of(ctx, kind, id)
}

// SetsAttributes reports whether an update with f changes its item's
// attributes.
func (f Filter) SetsAttributes() bool {
	return !f.Edit(f.Attributes).Nothing()
}

// PlanAttributes checks the attributes an update with f sets on an item,
// which the caller may change, and writes nothing until write is called: a
// refusal leaves the rest of the update unmade.
func (f Filter) PlanAttributes(ctx context.Context, kind, id string) (write attrtool.Write, err error) {
	return attrtool.Plan(ctx, kind, id, f.Edit(f.Attributes))
}

// IDs is the ids f narrows a list of kind to, and whether it narrows at all:
// a filter naming no project and no attribute narrows nothing. An empty,
// narrowing set means the list is empty.
func (f Filter) IDs(ctx context.Context, kind string) (ids []string, narrows bool, err error) {
	ids, narrows, err = f.linked(ctx, kind)
	if err != nil || !f.byAttributes() {
		return ids, narrows, err
	}
	s := byAttributes.Load()
	if s == nil {
		return nil, true, ErrNoAttributes
	}
	holding, err := (*s)(ctx, kind, f.Attributes)
	if err != nil {
		return nil, true, err
	}
	if holding == nil {
		holding = []string{}
	}
	if !narrows {
		return holding, true, nil
	}
	return slices.DeleteFunc(slices.Clone(holding), func(id string) bool { return !slices.Contains(ids, id) }), true, nil
}

// byAttributes reports whether f names an attribute.
func (f Filter) byAttributes() bool {
	return !attribute.Edit{Attributes: f.Attributes}.Nothing()
}

// linked is the ids of the items linked to the filter's project.
func (f Filter) linked(ctx context.Context, kind string) (ids []string, narrows bool, err error) {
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

// Properties are the schema properties of the parameters: the attributes the
// named commands set, and the filters of a list of noun, such as "sites (list)".
func Properties(set, noun string) map[string]any {
	props := attrtool.Properties(set, noun)
	props["project"] = map[string]any{
		"type":        "string",
		"description": "list only the " + noun + " linked to this project (its id, from manage_project), as the portal's Project filter does. A project you are not on the team of is refused.",
	}
	props["include_sub_projects"] = map[string]any{
		"type":        "boolean",
		"description": "with project, also the " + noun + " linked to its sub-projects (default false).",
	}
	return props
}
