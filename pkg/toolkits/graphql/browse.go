package graphql

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
)

// BrowsedConnection is a connection as a person reads it in the portal
// (#3424): its operations are those their persona allows.
type BrowsedConnection struct {
	Endpoint   string
	Operations []gqlschema.Operation
	// More reports operations the persona does not allow. It never says how
	// many.
	More bool
	// Schema describes the operations, nil while the service's schema is not
	// known.
	Schema *gqlschema.Schema
}

// Browse reads one connection for the caller of ctx, whose roles the route
// policy decides by.
func (t *Toolkit) Browse(ctx context.Context, name string) (*BrowsedConnection, error) {
	if !t.ServesConnection(ctx, name) {
		return nil, notFound(name)
	}
	c, policy, ok := t.lookup(name)
	if !ok {
		return nil, notFound(name)
	}
	c.schemaMu.RLock()
	schema, ops := c.schema, c.operations
	c.schemaMu.RUnlock()
	visible := filterByRoutePolicy(ctx, policy, name, ops)
	return &BrowsedConnection{Endpoint: c.cfg.EndpointURL, Operations: visible, More: len(visible) < len(ops), Schema: schema}, nil
}

// DocumentFor is a document that calls the operation, with its variables as
// JSON: what graphql_discover answers at its operation level.
func DocumentFor(schema *gqlschema.Schema, op gqlschema.Operation) (document, variables string, err error) {
	detail, err := gqlschema.Describe(schema, op, defaultSelectionDepth)
	if err != nil {
		return "", "", fmt.Errorf("graphql: describing %s: %w", op.ID, err)
	}
	return detail.Skeleton, detail.Variables, nil
}
