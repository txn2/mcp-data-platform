package apigateway

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
	"github.com/txn2/mcp-data-platform/internal/upstreamwarn"
)

// OperationKey names the catalog operation a call on connection addresses:
// the operation id it named or its method and path matched, else "METHOD
// template", else "" when the catalog declares no such operation. It is how
// an upstream warning and a script's run are filed (#2485, #2486), and never
// the concrete path, which can carry a filled secret.
func (t *Toolkit) OperationKey(ctx context.Context, connection, method, path, operationID string) string {
	if c, ok := t.serving(ctx, connection); ok {
		return c.operationKey(method, path, operationID)
	}
	return ""
}

// OperationTemplate is the catalog template a method and path match, or "" (#2436).
func (t *Toolkit) OperationTemplate(ctx context.Context, connection, method, path string) string {
	if c, ok := t.serving(ctx, connection); ok {
		return operationTemplate(c, method, path)
	}
	return ""
}

// CallPath is the path a call on connection is for, as the route rules read it:
// without its query, and relative to the base URL when written as a whole URL.
func (t *Toolkit) CallPath(ctx context.Context, connection, written string) string {
	path := pathtemplate.ReadAddress(written).Path
	if c, ok := t.serving(ctx, connection); ok {
		if _, relative, err := c.cfg.hosts().Resolve("", path); err == nil {
			return relative
		}
	}
	return path
}

// CatalogOf names the API catalog connection reads its specs from, or "".
func (t *Toolkit) CatalogOf(ctx context.Context, connection string) string {
	if c, ok := t.serving(ctx, connection); ok {
		return c.cfg.CatalogID
	}
	return ""
}

func (c *conn) operationKey(method, path, operationID string) string {
	if operationID != "" {
		// Only an id the catalog declares, never a caller's own string.
		if slices.ContainsFunc(c.operations, func(op OperationSummary) bool { return op.OperationID == operationID }) {
			return operationID
		}
		return ""
	}
	upper := strings.ToUpper(strings.TrimSpace(method))
	if id := c.resolveViaRouter(upper, ensureLeadingSlash(stripQueryAndFragment(path))); id != "" {
		return id
	}
	if tpl := operationTemplate(c, method, path); tpl != "" {
		return cmp.Or(c.resolveViaRouter(upper, tpl), upper+" "+tpl)
	}
	return ""
}

// withOperation marks ctx with the operation a resolved call addresses, so
// the outbound chain files what the upstream answers under it.
func withOperation(ctx context.Context, c *conn, in InvokeInput, operationID string) context.Context {
	return upstreamwarn.WithOperation(ctx, c.operationKey(in.Method, in.Path, operationID))
}
