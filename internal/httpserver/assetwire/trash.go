package assetwire

import (
	"context"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/resourceaudit"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/libraryapi"
	"github.com/txn2/mcp-data-platform/internal/portal/portalpurge"
	"github.com/txn2/mcp-data-platform/internal/portal/trashapi"
	"github.com/txn2/mcp-data-platform/internal/portal/viewtrash"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// kept is how long a deleted item stays in Trash.
func kept(p *platform.Platform) time.Duration {
	return time.Duration(retention.Days(p.Config().Portal.DeletedRetentionDays, retention.DefaultDeletedRetentionDays)) * day
}

// recorder audits what leaves Trash; without an audit log it is nil, which
// records nothing.
func recorder(p *platform.Platform) *resourceaudit.Recorder {
	store := p.Audit().Store()
	if store == nil {
		return nil
	}
	return resourceaudit.New(middleware.NewAuditStoreAdapter(store), nil)
}

// itemPurged audits an asset or a collection a person removed for good, by the
// tool, a script or the portal.
func itemPurged(rec *resourceaudit.Recorder) func(context.Context, portalpurge.Item) {
	return func(ctx context.Context, item portalpurge.Item) {
		var by resource.Claims
		if u := access.GetUser(ctx); u != nil {
			by.Sub, by.Email = u.UserID, u.Email
		}
		rec.RecordItemPurge(ctx, resourceaudit.Item(item), by)
	}
}

// files is Trash for files (#3349); nil on a deployment without them.
func files(p *platform.Platform, claims trashapi.ClaimsOf) *trashapi.Files {
	if p.ResourceStore() == nil || claims == nil {
		return nil
	}
	rec := recorder(p)
	return &trashapi.Files{
		Trash:  resourcetrash.New(p.DB(), p.ResourceS3Client(), p.Config().Resources.Managed.S3Bucket),
		Claims: claims,
		Restored: func(ctx context.Context, res *resource.Resource, by resource.Claims) {
			p.RegisterManagedResource(res)
			rec.RecordRestore(ctx, res, by)
		},
		Purged: rec.RecordPurge,
	}
}

// heldKinds are the kinds in Trash besides assets and collections.
func heldKinds(p *platform.Platform, inFiles *trashapi.Files, isAdmin func(*access.User) bool) map[library.Kind]libraryapi.Held {
	held := map[library.Kind]libraryapi.Held{library.KindView: &viewtrash.Views{DB: p.DB(), IsAdmin: isAdmin}}
	if inFiles != nil {
		held["resource"] = inFiles
	}
	return held
}

// trashMount assembles the list of Trash (#3357).
func trashMount(deps *portal.Deps, p *platform.Platform, inFiles *trashapi.Files) func(*http.ServeMux, *access.Checker) {
	return trashapi.Mount(trashapi.Config{
		Store:        &trashapi.Store{DB: p.DB(), Retention: kept(p)},
		Assets:       deps.AssetStore,
		Collections:  deps.CollectionStore,
		Files:        inFiles,
		AssetObjects: p.PortalS3Client(),
		FileObjects:  p.ResourceS3Client(),
		FileBucket:   p.Config().Resources.Managed.S3Bucket,
	})
}
