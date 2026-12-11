package projectwire

import (
	"context"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttx"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// kindsVia is the connection kinds the calls reaching a connection can
// reach (#2999): platform.query and platform.execute a Trino connection or
// an application database, the transaction members an application
// database, platform.call the kind of the tool it names. nil is any kind:
// a call whose tool is computed, or a tool no toolkit holds.
func (u *uses) kindsVia(via []string) []string {
	var out []string
	for _, v := range via {
		var kinds []string
		switch v {
		case scriptrun.CapabilityQuery, scriptrun.CapabilityExecute:
			kinds = []string{u.kindOf(scriptrun.ToolQuery), postgres.Kind}
		case scripttx.CapabilityTransaction, scripttx.CapabilityBatch, scripttx.CapabilityQueryIter,
			scripttx.CapabilityCopyIn, scripttx.CapabilityCopyOut:
			kinds = []string{postgres.Kind}
		default:
			kinds = []string{u.kindOf(v)}
		}
		if slices.Contains(kinds, "") {
			return nil
		}
		for _, k := range kinds {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

// kindOf is the connection kind a tool reaches, "" when unknown.
func (u *uses) kindOf(tool string) string {
	if u.toolKind == nil || tool == "" {
		return ""
	}
	return u.toolKind(tool)
}

// addConnection adds the use of the connection named name, once for each
// of the deployment's connections of that name whose kind is in kinds (any
// kind when kinds is nil), each by its kind and name
// (project.ConnectionID). A name no such connection holds is added by the
// name alone, which nothing resolves: the reader is told it is used and
// cannot be opened.
func (u *uses) addConnection(ctx context.Context, set *useSet, name string, kinds []string, by project.ItemRef) {
	if name == "" {
		return
	}
	if !set.listed && u.conns != nil {
		set.conns, set.listed = u.conns(ctx), true
	}
	added := false
	for _, c := range set.conns {
		if c.Name == name && (kinds == nil || slices.Contains(kinds, c.Kind)) {
			set.add(project.KindConnection, project.ConnectionID(c.Kind, c.Name), by)
			added = true
		}
	}
	if !added {
		set.add(project.KindConnection, name, by)
	}
}
