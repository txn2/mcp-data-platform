// Package connserved lists the connections of the deployment: the ones this
// process serves, the configuration file's among them, merged with the stored
// ones.
package connserved

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/callargs/argchange"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/platform/toolkitcfg"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// kindAPI is the kind of a connection to an API.
const kindAPI = "api"

// Kinds are the toolkit kinds that hold configurable connections.
var Kinds = map[string]bool{"trino": true, "s3": true, "mcp": true, kindAPI: true, "graphql": true, "appdb": true}

// BySystem is who a connection was created by when the platform itself did:
// the configuration file's, and the built-in one to the admin API.
const BySystem = "system"

// Connection is one connection of the deployment: what this process serves, with
// its stored record if there is one.
type Connection struct {
	Kind        string `json:"kind" example:"trino"`
	Name        string `json:"name" example:"acme-warehouse"`
	Connection  string `json:"connection" example:"acme-warehouse"`
	Description string `json:"description,omitempty" example:"Production data warehouse"`
	// Default marks the connection a call of its kind that names none uses.
	Default   bool                          `json:"default,omitempty" example:"true"`
	Source    string                        `json:"source" example:"file"` // "file", "database", or "both"
	Tools     []string                      `json:"tools" example:"trino_query,trino_describe_table"`
	Config    map[string]any                `json:"config,omitempty"`
	CreatedBy string                        `json:"created_by,omitempty" example:"admin@example.com"`
	UpdatedAt *time.Time                    `json:"updated_at,omitempty"`
	Health    *toolkit.ConnectionHealthWire `json:"health,omitempty"`
	// StatementLimits are how long one statement may run and how many rows it may return on an application database this replica serves, and whether each is set on the connection ("connection") or the kind's default ("default"). Absent for every other kind.
	*toolkit.StatementLimits
	// FileDeclared marks a connection the platform configuration file declares, which cannot be deleted through this API. Source cannot answer it: the connection backfill gives a file-configured connection a stored row too, so it reports "both" as well.
	FileDeclared bool `json:"file_declared,omitempty" example:"true"`
	// CallArguments says whether records of calls on an API connection keep what callers send, and when that was changed and by whom. Absent for every other kind.
	CallArguments *argchange.State `json:"call_arguments,omitempty"`
	// WaitingFor names the stored secrets this connection sends that have no value yet. Every call through it is refused, before anything is sent, until an administrator enters them. Empty when it waits for none.
	WaitingFor []string `json:"waiting_for" example:"acme-shipping-key"`
}

// Live is one connection a running toolkit serves.
type Live struct {
	Kind, Name, Connection string
	Description            string
	Default                bool
	Tools                  []string
	Config                 map[string]any
	Health                 *toolkit.ConnectionHealthWire
	Statement              *toolkit.StatementLimits
}

// Serving is every connection toolkits serve, each with its configuration in
// the file (toolkitsConfig) if it has one there. Built-in toolkits, which hold
// no connection, are left out.
func Serving(toolkits []registry.Toolkit, toolkitsConfig map[string]any) []Live {
	var live []Live
	for _, tk := range toolkits {
		if !Kinds[tk.Kind()] {
			continue
		}
		config := func(name string) map[string]any {
			if name == "" {
				return nil // the lookup would answer with the kind's default
			}
			return maps.Clone(toolkitcfg.InstanceConfig(toolkitsConfig, tk.Kind(), name))
		}
		lister, ok := tk.(toolkit.ConnectionLister)
		if !ok {
			live = append(live, Live{
				Kind: tk.Kind(), Name: tk.Name(), Connection: tk.Connection(), Tools: tk.Tools(), Config: config(tk.Name()),
			})
			continue
		}
		tools := tk.Tools()
		for _, conn := range lister.ListConnections() {
			live = append(live, Live{
				Kind: tk.Kind(), Name: conn.Name, Connection: conn.Name, Description: conn.Description, Default: conn.IsDefault, Tools: tools,
				Config: config(conn.Name), Health: conn.Health.Wire(), Statement: conn.Statement,
			})
		}
	}
	return live
}

// Merge combines live connections with the stored ones, by name and then kind:
// the order a person scans a list of connections in, whatever order the
// toolkits were registered and the rows stored (#2389).
func Merge(live []Live, stored []platform.ConnectionInstance) []Connection {
	rows := make(map[string]platform.ConnectionInstance, len(stored))
	for _, inst := range stored {
		rows[inst.Kind+"/"+inst.Name] = inst
	}
	result := make([]Connection, 0, len(live))
	for _, l := range live {
		key := l.Kind + "/" + l.Name
		inst, held := rows[key]
		delete(rows, key)
		result = append(result, merged(l, inst, held))
	}
	for _, inst := range rows {
		result = append(result, Connection{
			Kind: inst.Kind, Name: inst.Name, Connection: inst.Name, Source: platform.SourceDatabase,
			Description: inst.Description, Config: inst.Config, CreatedBy: inst.CreatedBy, UpdatedAt: &inst.UpdatedAt,
		})
	}
	slices.SortStableFunc(result, func(a, b Connection) int {
		return cmp.Or(namesort.Compare(a.Name, b.Name), namesort.Compare(a.Kind, b.Kind))
	})
	// A client reads tools as a list, which a toolkit that finds its tools
	// per session does not give.
	for i := range result {
		if result[i].Tools == nil {
			result[i].Tools = []string{}
		}
	}
	return result
}

// merged is a live connection with its stored record. Without one it was made
// by the platform itself, never by a person. The record of a connection the
// file declares holds no configuration: the file's is what it runs on (#3461).
func merged(l Live, inst platform.ConnectionInstance, held bool) Connection {
	c := Connection{
		Kind: l.Kind, Name: l.Name, Connection: l.Connection, Source: platform.SourceFile, Tools: l.Tools,
		Description: l.Description, Default: l.Default, Config: l.Config, CreatedBy: BySystem, Health: l.Health, StatementLimits: l.Statement,
	}
	if !held {
		return c
	}
	c.Source, c.CreatedBy, c.UpdatedAt = platform.SourceBoth, inst.CreatedBy, &inst.UpdatedAt
	if len(inst.Config) > 0 || l.Config == nil {
		c.Config = inst.Config
	}
	if inst.Description != "" || l.Description == "" {
		c.Description = inst.Description
	}
	return c
}
