package graphql

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
)

// Held is the schema a connection uses with its operations, whoever may use
// them (#3465). Its Schema is nil for a connection that holds none.
func (t *Toolkit) Held(ctx context.Context, name string) (gqlschema.Snapshot, error) {
	c, _, ok := t.current(ctx, name)
	if !ok {
		return gqlschema.Snapshot{}, notFound(name)
	}
	c.schemaMu.RLock()
	defer c.schemaMu.RUnlock()
	return gqlschema.Snapshot{Schema: c.schema, Operations: c.operations}, nil
}

// ReadUpload reads a schema a person gives a connection, and says why it
// could not be used. It changes nothing.
func (t *Toolkit) ReadUpload(ctx context.Context, name string, payload []byte) (gqlschema.Snapshot, error) {
	c, _, ok := t.current(ctx, name)
	if !ok {
		return gqlschema.Snapshot{}, notFound(name)
	}
	if c.cfg.CatalogID != "" {
		return gqlschema.Snapshot{}, takesFromCatalog(name, c.cfg.CatalogID)
	}
	parsed, err := gqlschema.LoadAny(payload)
	if err != nil {
		return gqlschema.Snapshot{}, fmt.Errorf("graphql: %w", err)
	}
	return gqlschema.Snapshot{Schema: parsed, Operations: gqlschema.Operations(parsed, c.cfg.NamespaceDepth)}, nil
}

// takesFromCatalog refuses an upload to a connection on a catalog. The
// catalog would replace it on the next read, and every other connection on the
// catalog would serve another schema.
func takesFromCatalog(name, catalog string) error {
	return fmt.Errorf(
		"graphql: %s takes its schema from catalog %s; edit the schema there, or clear the connection's catalog_id to hand it one directly",
		name, catalog)
}
