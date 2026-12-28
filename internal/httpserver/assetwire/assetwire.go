// Package assetwire assembles the asset organization seams (#2511) onto the
// portal: each feature's routes live in its own package under internal/portal
// and are registered on the portal's authenticated mux through portal.Deps'
// Mounts hook, with the portal's authorization core. It is built only by the
// HTTP composition root (internal/httpserver), which calls Wire beside the
// other portal wiring.
package assetwire

import (
	"context"
	"database/sql"
	"net/http"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetbulk"
	"github.com/txn2/mcp-data-platform/internal/portal/assetgone"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlinks"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/assetpublish"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/assetsimilar"
	"github.com/txn2/mcp-data-platform/internal/portal/assetstatus"
	"github.com/txn2/mcp-data-platform/internal/portal/assettags"
	"github.com/txn2/mcp-data-platform/internal/portal/assetverify"
	"github.com/txn2/mcp-data-platform/internal/portal/collectionapi"
	"github.com/txn2/mcp-data-platform/internal/portal/duplicates"
	"github.com/txn2/mcp-data-platform/internal/portal/itemuses"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/shareditems"
	"github.com/txn2/mcp-data-platform/internal/portal/trashapi"
	"github.com/txn2/mcp-data-platform/internal/portal/versionlimit"
	"github.com/txn2/mcp-data-platform/internal/portal/whocan"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// Shared is what the asset routes take from the rest of the server.
type Shared struct {
	// Claims says what the caller of a request may do with files.
	Claims trashapi.ClaimsOf
	// Undo keeps the step that takes a change of many assets back.
	Undo *undo.Steps
	// Projects serves the routes of projects, which take in several items at
	// once.
	Projects http.Handler
}

// Wire adds the asset organization routes to deps. A deployment with no
// database has no portal stores, and gets none of them.
func Wire(deps *portal.Deps, p *platform.Platform, with Shared) {
	if p == nil {
		return
	}
	db := p.DB()
	if db == nil || deps.AssetStore == nil {
		return
	}
	deps.EditorSharing = assetshare.PostgresSettings{DB: db} // whether editors share an asset (#2940)
	status := assetstatus.New(db)
	publish := Publisher(db)
	bindPublishTool(p, publish)
	saved, viewRoutes := viewsMount(deps, p)
	inFiles := files(p, with.Claims)
	lists := assets(deps, p, saved)
	who := whocan.Reader{DB: db, Members: deps.PersonaMembers}
	pages := resources{db: db, personas: p.PersonaRegistry(), who: who, with: with}
	if store := p.ResourceStore(); store != nil {
		pages.files = store
	}
	deps.Mounts = append(deps.Mounts,
		// What is shared with a person, in one list (#3661).
		shareditems.Mount(&shareditems.Store{DB: db}),
		pages.mount(), // the files a person can open, by library and folder (#3349 to #3353)
		assetstatus.Mount(status, deps.AssetStore),
		assetpublish.Mount(publish, deps.AssetStore), // the published version readers see (#2510)
		assetverify.Mount(assetverify.New(db), deps.AssetStore),
		assetlinks.Mount(assetlinks.New(db), deps.AssetStore),
		// favorites, recents, trash, unused, duplicates (#2504, #2509)
		libraryMount(deps, p, saved, inFiles, pages),
		// Trash with files and views (#3357)
		trashMount(deps, p, inFiles),
		assetbulk.Mount(assetbulk.Config{Assets: deps.AssetStore, DB: db, Steps: with.Undo, Projects: with.Projects}), // bulk actions (#2507)
		assettags.MountPortal(assettags.New(db)), // the tags a person can see (#2508)
		viewRoutes,                               // saved views (#2505)
		assetlist.Mount(lists),                   // the lists of assets and collections (#3354, #3360)
		versionlimit.Mount(p.DB(), deps.AssetStore, p.Config().Portal.MaxVersions),                                                     // what a limit on versions deletes (#3365)
		duplicates.Mount(duplicates.Config{Library: library.New(db, assetsimilar.New(db)), Assets: deps.AssetStore, DB: db, Who: who}), // possible duplicates (#3356)
		itemuses.Mount(db, deps.AssetStore),                      // what uses an asset and what it uses (#3364)
		whocan.Mount(who, deps.AssetStore, deps.CollectionStore), // who can open an asset or a collection (#3361, #3363)
		collectionapi.Mount(collectionapi.Config{ // the page of a collection, and several at once (#3360, #3361)
			Collections: deps.CollectionStore, Lists: lists, DB: db, Who: who, Undo: with.Undo, Projects: with.Projects,
		}),
	)
}

// assets is the store of the asset lists, searching as the portal's search does.
func assets(deps *portal.Deps, p *platform.Platform, saved assetlist.ViewReader) *assetlist.Store {
	return &assetlist.Store{DB: p.DB(), Versions: deps.VersionStore, Views: saved, Embed: func(ctx context.Context, q string) []float32 {
		return embedding.EmbedForSearch(ctx, deps.EmbeddingProvider, q)
	}}
}

// Publisher is the published-version service the portal routes and
// manage_asset share (#2510). Publishing a version marks an asset with no
// status, or a Draft, Published; a Deprecated asset keeps its status.
func Publisher(db *sql.DB) *assetpublish.Service {
	return &assetpublish.Service{Store: assetpublish.New(db), Status: assetstatus.New(db), SetsStatus: true}
}

// StartReminders starts the pass that reminds the person who verified an
// asset and its owner that the verification expires within a week (#2503), and
// the one that tells the owners of what uses a deleted asset (#3364), and
// returns their stop. It enqueues through the notification substrate, so it
// starts after it and stops before it.
func StartReminders(ctx context.Context, p *platform.Platform, notify *notifydelivery.Handle) func() {
	if p == nil || notify == nil {
		return func() {}
	}
	assets, enqueuer := p.PortalAssetStore(), notify.Enqueuer()
	if p.DB() == nil || assets == nil || enqueuer == nil {
		return func() {}
	}
	reminder, gone := reminders(p, assets, enqueuer)
	ctx, cancel := context.WithCancel(ctx)
	var done sync.WaitGroup
	done.Go(func() { reminder.Run(ctx) })
	done.Go(func() { gone.Run(ctx) })
	return func() {
		cancel()
		done.Wait()
	}
}

// reminders are the two passes. Neither names an asset to somebody who cannot
// open it.
func reminders(p *platform.Platform, assets portal.AssetStore, enqueuer *notification.Enqueuer) (*assetverify.Reminder, *assetgone.Teller) {
	db := p.DB()
	checker := access.New(access.Config{Assets: assets, Shares: p.PortalShareStore(), Collections: p.PortalCollectionStore()})
	reminder := &assetverify.Reminder{
		Store:    assetverify.New(db),
		Assets:   assets,
		Notifier: enqueuer,
		CanOpen: func(ctx context.Context, asset *portaldomain.Asset, email string) bool {
			return checker.CanViewAsset(ctx, asset.ID, asset, &access.User{Email: email})
		},
		BaseURL: p.Config().Portal.PublicBaseURL,
	}
	gone := &assetgone.Teller{
		DB: db, Notifier: enqueuer, BaseURL: reminder.BaseURL,
		CanOpen: func(ctx context.Context, id, email string) bool {
			asset, err := assets.Get(ctx, id)
			return err == nil && asset != nil && checker.CanViewAsset(ctx, id, asset, &access.User{Email: email})
		},
	}
	return reminder, gone
}
