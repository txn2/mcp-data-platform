// Package resourcelimitwire assembles the limits on managed resources (#3572)
// from the platform: the ones an administrator saved over the configuration
// file's, for each reader on the server, and the routes they are saved by.
package resourcelimitwire

import (
	"database/sql"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcelimits"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Source is the part of the platform the limits are read from.
type Source interface {
	DB() *sql.DB
	Config() *platform.Config
}

// Of is the limits of p, read when they are used.
func Of(p Source) *resourcelimits.Limits {
	cfg := p.Config()
	if cfg == nil {
		return resourcelimits.New(p.DB(), resourcelimits.Config{})
	}
	return resourcelimits.New(p.DB(), cfg.Resources.Managed.Limits())
}

// Mount mounts the Resources section of Admin > Settings behind wrap.
func Mount(mux *http.ServeMux, p *platform.Platform, wrap func(http.Handler) http.Handler, author func(*http.Request) string) {
	resourcelimits.Mount(mux, resourcelimits.Deps{Limits: Of(p), Wrap: wrap, Author: author, Audit: p.Audit().Logger()})
}
