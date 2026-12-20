// Package attrtool is how a kind's tool reads and sets its items' attributes
// (#3157) without knowing how they are stored: the parameters every such tool
// takes, and the process-wide source the attributes feature installs.
package attrtool

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// Write makes a change that was checked.
type Write func(ctx context.Context) error

// Source reads and sets the attributes of one item for the caller on ctx, by
// the item's own rules. Its errors are worded for the caller.
type Source interface {
	Of(ctx context.Context, kind, id string) ([]attribute.GroupView, error)
	// Plan checks a change and writes nothing until its Write is called.
	Plan(ctx context.Context, kind, id string, in attribute.Edit) (Write, error)
}

//nolint:gochecknoglobals // one process-wide source, installed at startup
var source atomic.Pointer[Source]

// Install sets where attributes are read from and written to; nil removes it.
func Install(s Source) {
	if s == nil {
		source.Store(nil)
		return
	}
	source.Store(&s)
}

// ErrUnavailable is an attribute change on a deployment with no attributes.
var ErrUnavailable = errors.New("this deployment has no attributes to set")

// Groups is the parameters, beside attributes, an item's update takes.
type Groups struct {
	AddGroup    string `json:"add_group,omitempty"`
	RemoveGroup string `json:"remove_group,omitempty"`
	ClearValues bool   `json:"clear_values,omitempty"`
}

// Edit is the change the parameters ask for.
func (g Groups) Edit(attributes json.RawMessage) attribute.Edit {
	return attribute.Edit{Attributes: attributes, AddGroup: g.AddGroup, RemoveGroup: g.RemoveGroup, Clear: g.ClearValues}
}

// Plan checks a change to an item and writes nothing, so an update changing
// more than attributes is refused whole before any of it is made. The Write of
// a change that asks for nothing does nothing.
func Plan(ctx context.Context, kind, id string, in attribute.Edit) (Write, error) {
	if in.Nothing() {
		return func(context.Context) error { return nil }, nil
	}
	s := source.Load()
	if s == nil {
		return nil, ErrUnavailable
	}
	return (*s).Plan(ctx, kind, id, in)
}

// Of is an item's attribute groups as the caller sees them, none on a
// deployment with no attributes or for an item they do not read.
func Of(ctx context.Context, kind, id string) []attribute.GroupView {
	s := source.Load()
	if s == nil {
		return []attribute.GroupView{}
	}
	groups, err := (*s).Of(ctx, kind, id)
	if err != nil {
		return []attribute.GroupView{}
	}
	return groups
}

// The JSON Schema words the properties are written in.
const (
	keyType        = "type"
	keyDescription = "description"
	typeString     = "string"
)

// Properties are the schema properties of an item's attributes: set by the
// named commands, and filtered by on a list of noun, such as "sites (list)".
func Properties(set, noun string) map[string]any {
	filter := ""
	if noun != "" {
		filter = " As a filter: only the " + noun + " these values are on, themselves or through a project, as " +
			"{\"<group>.<attribute>\": <value>}, where a value is one to equal, a list of them, or {\"op\": \"after\", \"value\": ...} " +
			"(is, contains, before, after, between with from and to, set, not_set)."
	}
	return map[string]any{
		"attributes": map[string]any{
			keyType: []string{"object", typeString},
			keyDescription: set + ": attribute values as {\"<group key>\": {\"<attribute key>\": <value>}}, listed by manage_project " +
				"command=attributes; a list for several, {\"value\": ..., \"label\": \"Mobile\"} for a labeled one, null to clear." + filter,
		},
		"add_group":    map[string]any{keyType: typeString, keyDescription: set + ": the attribute group to add, by its key."},
		"remove_group": map[string]any{keyType: typeString, keyDescription: set + ": the attribute group to take off. Its values are kept, and shown again when it is added back."},
		"clear_values": map[string]any{keyType: "boolean", keyDescription: "with remove_group, also delete the values held for the group."},
	}
}
