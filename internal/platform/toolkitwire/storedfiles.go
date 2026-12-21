package toolkitwire

import (
	"github.com/txn2/mcp-data-platform/internal/platform/storedread"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// FileStores is where a deployment keeps its files (platform.Platform). A
// store the deployment has none of is nil.
type FileStores interface {
	ResourceStore() resource.Store
	ResourceS3Client() resource.S3Client
	PortalAssetStore() portaldomain.AssetStore
	PortalVersionStore() portaldomain.VersionStore
	PortalShareStore() portaldomain.ShareStore
	PortalCollectionStore() portaldomain.CollectionStore
	PortalS3Client() portaldomain.S3Client
	PersonaRegistry() *persona.Registry
	ToolkitRegistry() *registry.Registry
}

// fileSender is a toolkit whose calls send stored files (the api gateway).
type fileSender interface {
	SetFiles(files *requestbody.Files)
}

// StoredFiles builds the one reader of stored files over the platform's stores
// and hands it to every toolkit whose calls send them (#3201). They share the
// replica's sending places. A file kept where no ranged read is possible is
// answered as not found.
func StoredFiles(p FileStores, resourceBucket, adminPersona string) storedfile.Finder {
	reg := p.PersonaRegistry()
	files := storedread.New(storedread.Config{
		Resources: p.ResourceStore(), ResourceObjects: ranged(p.ResourceS3Client()), ResourceBucket: resourceBucket,
		Assets: p.PortalAssetStore(), AssetVersions: p.PortalVersionStore(), AssetObjects: ranged(p.PortalS3Client()),
		Access: access.Config{
			Assets: p.PortalAssetStore(), Shares: p.PortalShareStore(), Collections: p.PortalCollectionStore(),
			AdminRule: reg.AdminRule(adminPersona),
			PortalPermissions: func(roles []string) persona.PortalAccess {
				per, _ := reg.GetForRoles(roles)
				return per.PortalPermissions(nil)
			},
		},
		PersonasForRoles: reg.NamesForRoles,
	})
	sending := requestbody.NewFiles(files, requestbody.AtOnce)
	for _, tk := range p.ToolkitRegistry().All() {
		if sender, ok := tk.(fileSender); ok {
			sender.SetFiles(sending)
		}
	}
	return files
}

// ranged is an object client as a file is streamed from it, nil for one that
// reads no ranges.
func ranged(client any) tablecsv.RangeGetter {
	ranges, _ := client.(tablecsv.RangeGetter)
	return ranges
}
