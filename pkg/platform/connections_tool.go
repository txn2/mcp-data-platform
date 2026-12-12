package platform

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/internal/platform/connscope"
	"github.com/txn2/mcp-data-platform/internal/platform/connstored"
	"github.com/txn2/mcp-data-platform/pkg/connview"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// connectionEntry and listConnectionsOutput are the list_connections view types,
// owned by pkg/connview (kept out of pkg/platform for the size budget). The aliases
// preserve the existing platform-internal names and JSON shape.
type connectionEntry = connview.Entry

type listConnectionsOutput = connview.Output

// listConnectionsInput names the one connection to describe in full; without
// it every connection is summarized (#2813).
type listConnectionsInput struct {
	Connection string `json:"connection,omitempty" jsonschema:"A connection's name: that connection in full (its whole description, the knowledge pages that document it, its health). Omit for every connection, summarized."`
}

// registerConnectionsTool registers the list_connections tool with the MCP server.
func (p *Platform) registerConnectionsTool() {
	toolkit.AddTool(p.mcpServer, &mcp.Tool{
		Name:         toolListConns,
		Title:        "List Connections",
		Description:  connview.ToolDescription,
		Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		OutputSchema: connectionsOutputSchema,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in listConnectionsInput) (*mcp.CallToolResult, any, error) {
		return p.handleListConnections(ctx, req, in)
	})
}

// handleListConnections handles the list_connections tool call, delegating the view
// build (and the knowledge-page reverse-lookup enrichment) to pkg/connview.
//
// The enumeration is narrowed to the connections the caller's persona is granted
// (#1108) by the same predicate search and fetch apply, and reports how many it
// withheld: an operator who grants one connection should not have the tool hand
// back the inventory of the rest.
func (p *Platform) handleListConnections(ctx context.Context, _ *mcp.CallToolRequest, in listConnectionsInput) (*mcp.CallToolResult, any, error) {
	var pages connview.PageLookup
	if kp := p.portalStore.KnowledgePageStore(); kp != nil {
		pages = kp
	}

	personaName := ""
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		personaName = pc.PersonaName
	}
	var permit connview.Permit
	if scope := connscope.ForRegistry(p.personaRegistry, p.toolkitRegistry); scope != nil {
		permit = func(_, name string) bool { return scope.AllowConnection(personaName, name) }
	}

	out := connview.Build(ctx, p.toolkitRegistry.All(), connview.Deps{
		Pages: pages, Permit: permit, Stored: StoredConnections(p),
	})
	out.Notice = knowledge.ConnectionsWithheldNotice(out.Withheld, personaName)

	toolsForKind := p.connectionRoutes().KindTools
	if name := strings.TrimSpace(in.Connection); name != "" {
		detail, found := connview.Detail(out, name, toolsForKind)
		if !found {
			return toolErrorResult(fmt.Sprintf("no connection %q is visible to you; the connections are: %s",
				name, strings.Join(connview.Names(out), ", "))), nil, nil
		}
		return marshalToolResult(detail)
	}
	return marshalToolResult(connview.Summarize(out, toolsForKind))
}

// StoredConnections is the deployment's connection inventory: the rows that
// say which connections exist, which every replica of a deployment shares.
// Nil where connections are kept in the configuration file alone, in which
// case what this process was handed is the whole inventory (#1757).
//
// It is a function rather than a method because *Platform is at its
// god-object ceiling: this reads the platform's stores and adds no behavior
// to the type.
func StoredConnections(p *Platform) connview.StoreLister {
	return connstored.New(p.connectionStore, p.APIGatewayCatalogStore,
		func(inst ConnectionInstance) connstored.Row {
			return connstored.Row{
				Kind: inst.Kind, Name: inst.Name, Description: inst.Description,
				CatalogID: cfgmap.String(inst.Config, "catalog_id"),
				ReadOnly:  connstored.ReadOnly(inst.Kind, inst.Config),
			}
		},
		// Served with no row: what the file declares and what the platform
		// registers itself, the connections a store resync also leaves alone.
		func(kind, name string) bool {
			return p.config.DeclaresConnection(kind, name) || platformRegisteredConnection(kind, name)
		})
}
