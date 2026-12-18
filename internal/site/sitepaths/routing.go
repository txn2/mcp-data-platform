package sitepaths

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// Served is what the routing gives one path of a release.
type Served struct {
	Status      int
	ContentType string
	// From is release, rewrite or media; "" for a not found with no page.
	From string
	// Redirect and Target are a redirect rule's or a directory's slash.
	Redirect bool
	Target   string
	// Endpoint is a path the gateway answers itself, before the release.
	Endpoint bool
}

// Resolve decides one cleaned path p; dir is whether the request ended in a
// slash, hidden a source map kept from the asker. An error is a mounted file
// that could not be read.
type Resolve func(ctx context.Context, p string, dir, hidden bool) (Served, error)

// Router is the routing an environment's route serves, read once per check.
type Router func(ctx context.Context, route *site.Route) (Resolve, error)
