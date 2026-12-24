package siteportalwire

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/platform/foldermove"
	"github.com/txn2/mcp-data-platform/internal/site/servedat"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// FolderMoves mounts the route that moves a folder of Resources (#3570), and
// gives manage_resource the same names for the sites a move affects: the ones
// the caller can open, and a count of the rest.
func FolderMoves(mux *http.ServeMux, p *platform.Platform, deps resource.Deps, claims resource.ClaimsExtractor) {
	names := folderSites(p)
	foldermove.Handler{Mover: foldermove.Mover{Deps: deps, Sites: names}, Claims: claims}.Register(mux)
	bindFolderSites(p.ToolkitRegistry().All(), names)
}

func bindFolderSites[T any](kits []T, names foldermove.SiteNames) {
	for _, k := range kits {
		if t, ok := any(k).(interface {
			SetFolderSites(names foldermove.SiteNames)
		}); ok {
			t.SetFolderSites(names)
		}
	}
}

// folderSites names sites for one caller; nil where the deployment has none.
func folderSites(p *platform.Platform) foldermove.SiteNames {
	if p.Endpoints() == nil || p.Endpoints().Sites == nil {
		return nil
	}
	return openNames(p.Endpoints().Sites.Service)
}

func openNames(sites siteReader) foldermove.SiteNames {
	return func(ctx context.Context, claims *resource.Claims, ids []string) (names []string, others int, err error) {
		who := servedat.ActorOf(claims)
		for _, id := range ids {
			name, open, err := opens(ctx, sites, who, id)
			switch {
			case err != nil:
				return nil, 0, err
			case open:
				names = append(names, name)
			case name != "":
				others++
			}
		}
		return names, others, nil
	}
}
