package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/grantsource"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

const (
	refLogoURI  = "mcp://global/brand/logo.png"
	refChartURI = "mcp://persona/finance/chart.png"
	refAuthor   = "user1@example.com"
)

// refStoreStub is an in-memory AssetContentRefStore.
type refStoreStub struct {
	byAsset map[string][]assetrefs.Ref
}

func newRefStoreStub() *refStoreStub {
	return &refStoreStub{byAsset: map[string][]assetrefs.Ref{}}
}

func (s *refStoreStub) Replace(_ context.Context, id string, refs []assetrefs.Ref) error {
	s.byAsset[id] = refs
	return nil
}

func (s *refStoreStub) ListByAsset(_ context.Context, id string) ([]assetrefs.Ref, error) {
	return s.byAsset[id], nil
}

func (s *refStoreStub) Attach(_ context.Context, ref assetrefs.Ref) (bool, error) {
	s.byAsset[ref.AssetID] = append(s.byAsset[ref.AssetID], ref)
	return true, nil
}

func (*refStoreStub) Detach(context.Context, string, assetrefs.TargetKind, string) (bool, error) {
	return false, nil
}

func (s *refStoreStub) ListByTarget(_ context.Context, kind assetrefs.TargetKind, targetID string, _ int) ([]assetrefs.Ref, error) {
	var out []assetrefs.Ref
	for _, refs := range s.byAsset {
		for _, ref := range refs {
			if ref.TargetKind == kind && ref.TargetID == targetID {
				out = append(out, ref)
			}
		}
	}
	return out, nil
}

func (s *refStoreStub) GetByToken(_ context.Context, id, token string) (*assetrefs.Ref, error) {
	for _, ref := range s.byAsset[id] {
		if ref.RefToken == token {
			return &ref, nil
		}
	}
	return nil, nil //nolint:nilnil // interface contract: no such reference is (nil, nil)
}

// resourceStub resolves the global logo and a finance-only chart.
type resourceStub struct{}

func (resourceStub) Get(_ context.Context, id string) (*resource.Resource, error) {
	for _, res := range stubResources() {
		if res.ID == id {
			return res, nil
		}
	}
	return nil, nil //nolint:nilnil // resource.Store reports a missing row as (nil, nil)
}

func (resourceStub) GetByIDs(_ context.Context, ids []string) (map[string]*resource.Resource, error) {
	out := make(map[string]*resource.Resource, len(ids))
	for _, id := range ids {
		for _, res := range stubResources() {
			if res.ID == id {
				out[id] = res
			}
		}
	}
	return out, nil
}

func (resourceStub) GetByURI(_ context.Context, uri string) (*resource.Resource, error) {
	for _, res := range stubResources() {
		if res.URI == uri {
			return res, nil
		}
	}
	return nil, nil //nolint:nilnil // resource.Store reports a missing row as (nil, nil)
}

func stubResources() []*resource.Resource {
	return []*resource.Resource{
		{
			ID: "res-logo", Scope: resource.ScopeGlobal, URI: refLogoURI,
			Filename: "logo.png", MIMEType: "image/png", S3Key: "resources/global/logo.png",
		},
		{
			ID: "res-chart", Scope: resource.ScopePersona, ScopeID: "finance", URI: refChartURI,
			Filename: "chart.png", MIMEType: "image/png", S3Key: "resources/persona/finance/chart.png",
		},
	}
}

// newDeclarer builds the declaration path over one reference store, with the
// resource fixtures and an asset store bound -- the shape the portal layer
// assembles in production.
func newDeclarer(refs assetrefs.Store, assets assetrefs.Assets) *assetrefs.Declarer {
	d := assetrefs.NewDeclarer(refs, assets)
	d.BindResources(resourceStub{}, "")
	return d
}

// refToolkit builds a toolkit with the reference-declaration path bound, plus
// the stores a save needs.
func refToolkit(t *testing.T) (*Toolkit, *inMemoryAssetStore, *refStoreStub) {
	t.Helper()
	assets := newInMemoryAssetStore()
	refs := newRefStoreStub()
	tk := New(Config{
		Name: "test", AssetStore: assets, VersionStore: newInMemoryVersionStore(),
		S3Client: &mockS3Client{}, S3Bucket: "bucket", BaseURL: "http://example.com",
	})
	tk.SetContentRefs(newDeclarer(refs, assets))
	return tk, assets, refs
}

// refCtx is an authenticated caller, optionally inside a persona.
func refCtx(persona string) context.Context {
	return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserID: "user1", UserEmail: refAuthor, SessionID: "sess1", PersonaName: persona,
	})
}

func decodeSave(t *testing.T, result *mcp.CallToolResult) saveAssetOutput {
	t.Helper()
	tc, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	var out saveAssetOutput
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &out))
	return out
}

func decodeMap(t *testing.T, result *mcp.CallToolResult) map[string]any {
	t.Helper()
	tc, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	out := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &out))
	return out
}

// refusalText asserts the result is an error and returns its message.
func refusalText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	require.True(t, result.IsError)
	return errText(t, result)
}

// TestSaveDeclaresReferencesAndStatesTheGrant is the save-side acceptance
// criterion: the URI stays in the stored content, the reference is recorded,
// and the response names what declaring it gave away.
func TestSaveDeclaresReferencesAndStatesTheGrant(t *testing.T) {
	tk, assets, refs := refToolkit(t)
	body := `<img src="` + refLogoURI + `">`

	result, _, err := tk.handleSaveAsset(refCtx(""), nil, saveAssetInput{
		Name: "Report", Content: body, ContentType: "text/html",
		References: []string{refLogoURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	out := decodeSave(t, result)
	assert.Equal(t, 1, out.ReferencesDeclared)
	assert.Equal(t, assetrefs.GrantNotice, out.ReferenceGrant)

	stored := refs.byAsset[out.AssetID]
	require.Len(t, stored, 1)
	assert.Equal(t, "res-logo", stored[0].TargetID)
	assert.Equal(t, refLogoURI, stored[0].URI)
	assert.Equal(t, refAuthor, stored[0].DeclaredBy)

	asset, getErr := assets.Get(context.Background(), out.AssetID)
	require.NoError(t, getErr)
	assert.Equal(t, int64(len(body)), asset.SizeBytes, "the asset stores the URI, not the file")
}

// TestSaveWithoutReferencesReportsNothing keeps the response a save already had
// unchanged: a save that declared no resources reads exactly as it did before.
func TestSaveWithoutReferencesReportsNothing(t *testing.T) {
	tk, _, refs := refToolkit(t)

	result, _, err := tk.handleSaveAsset(refCtx(""), nil, saveAssetInput{
		Name: "Report", Content: "<p>plain</p>", ContentType: "text/html",
	})
	require.NoError(t, err)
	out := decodeSave(t, result)

	assert.Zero(t, out.ReferencesDeclared)
	assert.Empty(t, out.ReferenceGrant)
	assert.Empty(t, refs.byAsset)
}

// TestSaveRefusedByPermissionCreatesNothing is the acceptance criterion for an
// unreadable resource, and for the ordering that makes it meaningful: the
// refusal names the URI and no asset is left behind.
func TestSaveRefusedByPermissionCreatesNothing(t *testing.T) {
	tk, assets, refs := refToolkit(t)

	result, _, err := tk.handleSaveAsset(refCtx(""), nil, saveAssetInput{
		Name: "Report", Content: `<img src="` + refChartURI + `">`, ContentType: "text/html",
		References: []string{refChartURI},
	})
	require.NoError(t, err)

	assert.Contains(t, refusalText(t, result), refChartURI)
	assert.Empty(t, assets.assets, "a refused declaration must leave no asset behind")
	assert.Empty(t, refs.byAsset)
}

// TestSaveAdmitsThePersonaThatOwnsTheResource is the other half: the check
// withholds from outsiders without withholding from the audience.
func TestSaveAdmitsThePersonaThatOwnsTheResource(t *testing.T) {
	tk, _, refs := refToolkit(t)

	result, _, err := tk.handleSaveAsset(refCtx("finance"), nil, saveAssetInput{
		Name: "Report", Content: `<img src="` + refChartURI + `">`, ContentType: "text/html",
		References: []string{refChartURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	out := decodeSave(t, result)
	assert.Equal(t, 1, out.ReferencesDeclared)
	require.Len(t, refs.byAsset[out.AssetID], 1)
}

// TestSaveRefusesAboveTheCap is the acceptance criterion for the bound: the
// refusal states the cap.
func TestSaveRefusesAboveTheCap(t *testing.T) {
	tk, _, _ := refToolkit(t)
	uris := make([]string, assetrefs.DefaultMaxRefs+1)
	for i := range uris {
		uris[i] = refLogoURI
	}

	result, _, err := tk.handleSaveAsset(refCtx(""), nil, saveAssetInput{
		Name: "Report", Content: "<p>x</p>", ContentType: "text/html", References: uris,
	})
	require.NoError(t, err)
	assert.Contains(t, refusalText(t, result), "20")
}

// TestDeclarationRefusedWithoutAManagedResourceLayer proves an author is never
// told a reference was recorded when there was nowhere to record it.
func TestDeclarationRefusedWithoutAManagedResourceLayer(t *testing.T) {
	tk := New(Config{
		Name: "test", AssetStore: newInMemoryAssetStore(), VersionStore: newInMemoryVersionStore(),
		S3Client: &mockS3Client{}, S3Bucket: "bucket",
	})

	result, _, err := tk.handleSaveAsset(refCtx(""), nil, saveAssetInput{
		Name: "Report", Content: "<p>x</p>", ContentType: "text/html",
		References: []string{refLogoURI},
	})
	require.NoError(t, err)
	assert.Contains(t, refusalText(t, result), "cannot record references")
}

// TestUpdateReplacesReferences proves a save declares the whole list: naming
// one where the asset named another drops the one no longer named.
func TestUpdateReplacesReferences(t *testing.T) {
	tk, _, refs := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, []string{refLogoURI}))

	result, _, err := tk.handleUpdate(refCtx("finance"), manageAssetInput{
		Action: "update", AssetID: saved.AssetID, References: []string{refChartURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	stored := refs.byAsset[saved.AssetID]
	require.Len(t, stored, 1)
	assert.Equal(t, "res-chart", stored[0].TargetID)
	assert.Equal(t, float64(1), decodeMap(t, result)[fieldReferencesDeclared])
}

// TestUpdateWithEmptyListRemovesEveryReference proves an empty list is a
// decision rather than an absent argument, which is how an author removes one.
func TestUpdateWithEmptyListRemovesEveryReference(t *testing.T) {
	tk, _, refs := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, []string{refLogoURI}))

	result, _, err := tk.handleUpdate(refCtx(""), manageAssetInput{
		Action: "update", AssetID: saved.AssetID, References: []string{},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)
	assert.Empty(t, refs.byAsset[saved.AssetID])
	assert.Equal(t, float64(0), decodeMap(t, result)[fieldReferencesDeclared])
	assert.NotContains(t, decodeMap(t, result), fieldReferenceGrant,
		"removing every reference grants nothing and must say nothing about a grant")
}

// TestUpdateWithoutResourcesLeavesThemAlone is the distinction the whole
// argument turns on: a write that never mentioned resources has decided
// nothing about them.
func TestUpdateWithoutResourcesLeavesThemAlone(t *testing.T) {
	tk, _, refs := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, []string{refLogoURI}))
	newName := "Renamed"

	result, _, err := tk.handleUpdate(refCtx(""), manageAssetInput{
		Action: "update", AssetID: saved.AssetID, Name: newName,
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	require.Len(t, refs.byAsset[saved.AssetID], 1)
	assert.NotContains(t, decodeMap(t, result), fieldReferencesDeclared)
}

// TestUpdateWithOnlyResourcesIsAValidWrite proves declaring references is
// itself a change: an author who only adds a reference must not be told there
// is nothing to update.
func TestUpdateWithOnlyResourcesIsAValidWrite(t *testing.T) {
	tk, _, refs := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, nil))

	result, _, err := tk.handleUpdate(refCtx(""), manageAssetInput{
		Action: "update", AssetID: saved.AssetID, References: []string{refLogoURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)
	assert.Len(t, refs.byAsset[saved.AssetID], 1)
}

// TestUpdateRefusedByPermissionChangesNothing proves the declaration is
// validated before any write: a refused update leaves the metadata alone.
func TestUpdateRefusedByPermissionChangesNothing(t *testing.T) {
	tk, assets, refs := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, []string{refLogoURI}))

	result, _, err := tk.handleUpdate(refCtx(""), manageAssetInput{
		Action: "update", AssetID: saved.AssetID, Name: "Renamed",
		References: []string{refChartURI},
	})
	require.NoError(t, err)
	assert.Contains(t, refusalText(t, result), refChartURI)

	asset, getErr := assets.Get(context.Background(), saved.AssetID)
	require.NoError(t, getErr)
	assert.Equal(t, "Report", asset.Name, "the metadata write must not have run")
	require.Len(t, refs.byAsset[saved.AssetID], 1)
	assert.Equal(t, "res-logo", refs.byAsset[saved.AssetID][0].TargetID)
}

// TestUpdateNothingToDoStillNamesReferences keeps the empty-update message
// truthful now that references are one of the things an update can carry.
func TestUpdateNothingToDoStillNamesReferences(t *testing.T) {
	tk, _, _ := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, nil))

	result, _, err := tk.handleUpdate(refCtx(""), manageAssetInput{
		Action: "update", AssetID: saved.AssetID,
	})
	require.NoError(t, err)
	assert.Contains(t, refusalText(t, result), "references")
}

// mustSave saves one HTML asset declaring uris and returns the result.
func mustSave(t *testing.T, tk *Toolkit, uris []string) *mcp.CallToolResult {
	t.Helper()
	persona := ""
	for _, u := range uris {
		if u == refChartURI {
			persona = "finance"
		}
	}
	result, _, err := tk.handleSaveAsset(refCtx(persona), nil, saveAssetInput{
		Name: "Report", Content: "<h1>Q4</h1>", ContentType: "text/html", References: uris,
	})
	require.NoError(t, err)
	require.False(t, result.IsError)
	return result
}

// TestRefClaimsFromAnUnauthenticatedCall proves a call carrying no identity
// resolves as nobody, which reaches only global resources -- the set an
// unauthenticated reader already sees.
func TestRefClaimsFromAnUnauthenticatedCall(t *testing.T) {
	claims := refClaims(context.Background())
	assert.Empty(t, claims.Sub)
	assert.Empty(t, claims.Personas)

	withCtx := refClaims(refCtx("finance"))
	assert.Equal(t, "user1", withCtx.Sub)
	assert.Equal(t, []string{"finance"}, withCtx.Personas)
}

// A call about a file reads every persona library the caller's roles reach and
// what is shared with them, and writes no more than before; a declaration
// carries no share, since the asset would pass the file on (#3191).
func TestFileClaims(t *testing.T) {
	grantsource.InstallShares(everyShare{})
	t.Cleanup(func() { grantsource.InstallShares(nil) })
	tk := &Toolkit{personasForRoles: func([]string) []string { return []string{"finance", "ops"} }}
	ctx := refCtx("finance")
	claims := tk.fileClaims(ctx)
	assert.Equal(t, []string{"finance", "ops"}, claims.Personas)
	assert.Equal(t, refClaims(ctx).WritePersonas, claims.WritePersonas)
	assert.False(t, resource.CanWriteScope(claims, resource.ScopePersona, "ops"))
	private := &resource.Resource{ID: "r1", Scope: resource.ScopeUser, ScopeID: "someone"}
	assert.True(t, resource.CanAccessResource(claims, private))
	assert.False(t, resource.CanModifyResource(claims, private))
	assert.False(t, resource.CanAccessResource(refClaims(ctx), private))
	assert.Empty(t, (&Toolkit{}).fileClaims(context.Background()).Personas)
}

// everyShare shares every file with everybody.
type everyShare struct{}

func (everyShare) SharePermission(context.Context, string, grantsource.Grantee) string {
	return "editor"
}

// TestPatchDeclaresTheReferenceItWrites is why the patch action takes the
// argument: an agent that patches in an <img> pointing at a managed resource
// declares it in the same call, so the URI resolves on the first render rather
// than on a follow-up update.
func TestPatchDeclaresTheReferenceItWrites(t *testing.T) {
	tk, _, refs := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, nil))
	tk.s3Client = &mockS3Client{getBody: []byte("<h1>Q4</h1>"), getCT: "text/html"}

	result, _, err := tk.handlePatch(refCtx(""), manageAssetInput{
		Action: "patch", AssetID: saved.AssetID,
		Edits: []textpatch.Edit{{
			Op: textpatch.OpInsertAfter, Find: "</h1>", Text: `<img src="` + refLogoURI + `">`,
		}},
		References: []string{refLogoURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	assert.Equal(t, float64(1), decodeMap(t, result)[fieldReferencesDeclared])
	assert.Equal(t, assetrefs.GrantNotice, decodeMap(t, result)[fieldReferenceGrant])
	require.Len(t, refs.byAsset[saved.AssetID], 1)
}

// TestPatchRefusedByPermissionLeavesContentAlone proves the declaration is
// checked before the patch is applied, so a refused reference costs no version.
func TestPatchRefusedByPermissionLeavesContentAlone(t *testing.T) {
	tk, _, refs := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, nil))
	tk.s3Client = &mockS3Client{getBody: []byte("<h1>Q4</h1>"), getCT: "text/html"}

	result, _, err := tk.handlePatch(refCtx(""), manageAssetInput{
		Action: "patch", AssetID: saved.AssetID,
		Edits:      []textpatch.Edit{{Op: textpatch.OpInsertAfter, Find: "</h1>", Text: "x"}},
		References: []string{refChartURI},
	})
	require.NoError(t, err)
	assert.Contains(t, refusalText(t, result), refChartURI)
	assert.Empty(t, refs.byAsset[saved.AssetID])
}

// TestPatchWithoutResourcesLeavesThemAlone keeps an ordinary patch --
// overwhelmingly the common case -- exactly as it was.
func TestPatchWithoutResourcesLeavesThemAlone(t *testing.T) {
	tk, _, refs := refToolkit(t)
	saved := decodeSave(t, mustSave(t, tk, []string{refLogoURI}))
	tk.s3Client = &mockS3Client{getBody: []byte("<h1>Q4</h1>"), getCT: "text/html"}

	result, _, err := tk.handlePatch(refCtx(""), manageAssetInput{
		Action: "patch", AssetID: saved.AssetID,
		Edits: []textpatch.Edit{{Op: textpatch.OpInsertAfter, Find: "</h1>", Text: "x"}},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)

	assert.NotContains(t, decodeMap(t, result), fieldReferencesDeclared)
	assert.Len(t, refs.byAsset[saved.AssetID], 1)
}

// TestApplyRefsReportsAStoreFailureAsAFault proves a declaration the store
// could not record is reported, and reported as the platform failing rather
// than as a decision about what the author declared -- an author told they may
// not reference a file would go looking for a permission they already hold.
func TestApplyRefsReportsAStoreFailureAsAFault(t *testing.T) {
	tk, _, _ := refToolkit(t)
	tk.SetContentRefs(newDeclarer(failingRefStore{}, newInMemoryAssetStore()))

	result, _, err := tk.handleSaveAsset(refCtx(""), nil, saveAssetInput{
		Name: "Report", Content: "<p>x</p>", ContentType: "text/html",
		References: []string{refLogoURI},
	})
	require.NoError(t, err)

	msg := refusalText(t, result)
	assert.Contains(t, msg, "could not check the declared references")
	assert.NotContains(t, msg, "cannot read", "a storage fault is not a permission decision")
}

// failingRefStore accepts a read and refuses the write, which is the shape of a
// database that goes away mid-save.
type failingRefStore struct{}

func (failingRefStore) Replace(context.Context, string, []assetrefs.Ref) error {
	return assert.AnError
}

func (failingRefStore) ListByAsset(context.Context, string) ([]assetrefs.Ref, error) {
	return nil, nil
}

func (failingRefStore) Attach(context.Context, assetrefs.Ref) (bool, error) {
	return false, assert.AnError
}

func (failingRefStore) Detach(context.Context, string, assetrefs.TargetKind, string) (bool, error) {
	return false, assert.AnError
}

func (failingRefStore) ListByTarget(context.Context, assetrefs.TargetKind, string, int) ([]assetrefs.Ref, error) {
	return nil, nil
}

func (failingRefStore) GetByToken(context.Context, string, string) (*assetrefs.Ref, error) {
	return nil, nil //nolint:nilnil // interface contract: no such reference is (nil, nil)
}

// TestAssetToolsAdvertiseTheConfiguredCap is #2021's schema criterion through
// a real tools/list: save_asset and manage_asset state the deployment's cap in
// references.maxItems and in the field's description, and a toolkit with no
// configured cap states the default.
func TestAssetToolsAdvertiseTheConfiguredCap(t *testing.T) {
	for _, tc := range []struct {
		name string
		max  int
		want int
	}{
		{"configured", 40, 40},
		{"default", 0, assetrefs.DefaultMaxRefs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assets := newInMemoryAssetStore()
			tk := New(Config{Name: "test", AssetStore: assets, S3Bucket: "bucket"})
			tk.SetContentRefs(newDeclarer(newRefStoreStub(), assets).WithMax(tc.max))

			seen := 0
			for _, tool := range advertisedToolsOf(t, tk) {
				if tool.Name != SaveToolName && tool.Name != ManageToolName {
					continue
				}
				seen++
				raw, err := json.Marshal(tool.InputSchema)
				require.NoError(t, err)
				var schema struct {
					Properties map[string]struct {
						MaxItems    int    `json:"maxItems"`
						Description string `json:"description"`
					} `json:"properties"`
				}
				require.NoError(t, json.Unmarshal(raw, &schema))
				refs := schema.Properties["references"]
				assert.Equal(t, tc.want, refs.MaxItems, tool.Name)
				assert.Contains(t, refs.Description, fmt.Sprintf("At most %d references per asset", tc.want), tool.Name)
				assert.Equal(t, 20, schema.Properties["tags"].MaxItems, "%s: only the references cap moves", tool.Name)
			}
			assert.Equal(t, 2, seen)
		})
	}
}

// refsAtVersionStore is a version store that notes, when a version is
// created, how many references its asset already had.
type refsAtVersionStore struct {
	*inMemoryVersionStore
	refs  *refStoreStub
	atNew map[string]int
}

func (s *refsAtVersionStore) CreateVersion(ctx context.Context, v portal.AssetVersion) (int, error) {
	s.atNew[v.AssetID] = len(s.refs.byAsset[v.AssetID])
	return s.inMemoryVersionStore.CreateVersion(ctx, v)
}

// TestSaveRecordsReferencesBeforeTheFirstVersion: the first version is what
// makes a new asset owed a tile, so its references are already recorded when
// it is created, and the tile worker never draws the page before its files
// are granted (#2218).
func TestSaveRecordsReferencesBeforeTheFirstVersion(t *testing.T) {
	assets := newInMemoryAssetStore()
	refs := newRefStoreStub()
	versions := &refsAtVersionStore{inMemoryVersionStore: newInMemoryVersionStore(), refs: refs, atNew: map[string]int{}}
	tk := New(Config{
		Name: "test", AssetStore: assets, VersionStore: versions,
		S3Client: &mockS3Client{}, S3Bucket: "bucket", BaseURL: "http://example.com",
	})
	tk.SetContentRefs(newDeclarer(refs, assets))

	result, _, err := tk.handleSaveAsset(refCtx(""), nil, saveAssetInput{
		Name: "Report", Content: `<img src="` + refLogoURI + `">`, ContentType: "text/html",
		References: []string{refLogoURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)
	out := decodeSave(t, result)
	assert.Equal(t, 1, versions.atNew[out.AssetID], "the reference was not recorded when the first version was created")
}

// refsRig is a toolkit whose version store notes how many references an asset
// had when each version was created, with an asset saved naming the logo.
type refsRig struct {
	tk       *Toolkit
	versions *refsAtVersionStore
	refs     *refStoreStub
	s3       *mockS3Client
	id       string
}

func versionRefsRig(t *testing.T) refsRig {
	t.Helper()
	assets := newInMemoryAssetStore()
	refs := newRefStoreStub()
	versions := &refsAtVersionStore{inMemoryVersionStore: newInMemoryVersionStore(), refs: refs, atNew: map[string]int{}}
	s3 := &mockS3Client{getBody: []byte("<h1>Q4</h1>"), getCT: "text/html"}
	tk := New(Config{
		Name: "test", AssetStore: assets, VersionStore: versions,
		S3Client: s3, S3Bucket: "bucket", BaseURL: "http://example.com",
	})
	tk.SetContentRefs(newDeclarer(refs, assets))
	saved := decodeSave(t, mustSave(t, tk, []string{refLogoURI}))
	return refsRig{tk: tk, versions: versions, refs: refs, s3: s3, id: saved.AssetID}
}

// TestUpdateGrantsNewReferencesBeforeTheNewVersion is #2234: the new version
// is what makes the asset owed a tile, so a reference the update declares is
// already recorded when it is created, beside the one the update drops, which
// the content still current until then uses; once the content is written the
// asset names exactly what the update declared, the kept reference with its
// token.
func TestUpdateGrantsNewReferencesBeforeTheNewVersion(t *testing.T) {
	rig := versionRefsRig(t)
	tk, versions, refs, id := rig.tk, rig.versions, rig.refs, rig.id
	logoToken := refs.byAsset[id][0].RefToken

	result, _, err := tk.handleUpdate(refCtx("finance"), manageAssetInput{
		Action: "update", AssetID: id, Content: `<img src="` + refChartURI + `">`,
		References: []string{refChartURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError, errText(t, result))
	assert.Equal(t, 2, versions.atNew[id], "the new reference was not recorded when the version was created")
	stored := refs.byAsset[id]
	require.Len(t, stored, 1)
	assert.Equal(t, "res-chart", stored[0].TargetID)

	result, _, err = tk.handleUpdate(refCtx("finance"), manageAssetInput{
		Action: "update", AssetID: id, Content: `<img src="` + refLogoURI + `"><img src="` + refChartURI + `">`,
		References: []string{refLogoURI, refChartURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError, errText(t, result))
	assert.Equal(t, 2, versions.atNew[id])
	require.Len(t, refs.byAsset[id], 2)
	chartToken := refs.byAsset[id][1].RefToken
	assert.NotEqual(t, logoToken, refs.byAsset[id][0].RefToken, "a reference dropped and declared again is a new grant")

	// Content that names what the asset already has adds nothing first.
	result, _, err = tk.handleUpdate(refCtx("finance"), manageAssetInput{
		Action: "update", AssetID: id, Content: `<img src="` + refChartURI + `">`, References: []string{refChartURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError, errText(t, result))
	require.Len(t, refs.byAsset[id], 1)
	assert.Equal(t, chartToken, refs.byAsset[id][0].RefToken, "a kept reference keeps its token")
}

// TestPatchGrantsNewReferencesBeforeTheNewVersion is #2234 for a patch.
func TestPatchGrantsNewReferencesBeforeTheNewVersion(t *testing.T) {
	rig := versionRefsRig(t)
	tk, versions, refs, id := rig.tk, rig.versions, rig.refs, rig.id
	result, _, err := tk.handlePatch(refCtx("finance"), manageAssetInput{
		Action: "patch", AssetID: id,
		Edits:      []textpatch.Edit{{Op: textpatch.OpInsertAfter, Find: "</h1>", Text: `<img src="` + refChartURI + `">`}},
		References: []string{refLogoURI, refChartURI},
	})
	require.NoError(t, err)
	require.False(t, result.IsError, errText(t, result))
	assert.Equal(t, 2, versions.atNew[id], "the new reference was not recorded when the version was created")
	assert.Len(t, refs.byAsset[id], 2)
}

// TestAFailedContentWriteRestoresTheReferences: a write whose content could not
// be stored leaves the asset naming what it named before, not the references
// granted ahead of it.
func TestAFailedContentWriteRestoresTheReferences(t *testing.T) {
	for _, action := range []string{"update", "patch"} {
		t.Run(action, func(t *testing.T) {
			rig := versionRefsRig(t)
			tk, refs, s3, id := rig.tk, rig.refs, rig.s3, rig.id
			s3.putErr = errors.New("storage down")
			input := manageAssetInput{Action: action, AssetID: id, References: []string{refChartURI}}
			var (
				result *mcp.CallToolResult
				err    error
			)
			if action == "update" {
				input.Content = `<img src="` + refChartURI + `">`
				result, _, err = tk.handleUpdate(refCtx("finance"), input)
			} else {
				input.Edits = []textpatch.Edit{{Op: textpatch.OpInsertAfter, Find: "</h1>", Text: `<img src="` + refChartURI + `">`}}
				result, _, err = tk.handlePatch(refCtx("finance"), input)
			}
			require.NoError(t, err)
			require.True(t, result.IsError)
			stored := refs.byAsset[id]
			require.Len(t, stored, 1)
			assert.Equal(t, "res-logo", stored[0].TargetID)
		})
	}
}

// failingRefs is a reference store that fails its reads once told to, and its
// writes after replacesOK more have succeeded (negative: never).
type failingRefs struct {
	*refStoreStub
	listErr    error
	replacesOK int
}

func (f *failingRefs) ListByAsset(ctx context.Context, id string) ([]assetrefs.Ref, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.refStoreStub.ListByAsset(ctx, id)
}

func (f *failingRefs) Replace(ctx context.Context, id string, refs []assetrefs.Ref) error {
	if f.replacesOK == 0 {
		return errors.New("refs down")
	}
	f.replacesOK--
	return f.refStoreStub.Replace(ctx, id, refs)
}

// A write whose references cannot be granted ahead of it changes nothing and
// says so; a failed content write whose references cannot be put back is
// still reported as the content write's failure (#2234).
func TestWidenFailures(t *testing.T) {
	assets := newInMemoryAssetStore()
	refs := &failingRefs{refStoreStub: newRefStoreStub(), replacesOK: -1}
	s3 := &mockS3Client{getBody: []byte("<h1>Q4</h1>"), getCT: "text/html"}
	tk := New(Config{
		Name: "test", AssetStore: assets, VersionStore: newInMemoryVersionStore(),
		S3Client: s3, S3Bucket: "bucket", BaseURL: "http://example.com",
	})
	tk.SetContentRefs(newDeclarer(refs, assets))
	id := decodeSave(t, mustSave(t, tk, []string{refLogoURI})).AssetID
	update := manageAssetInput{
		Action: "update", AssetID: id, Content: `<img src="` + refChartURI + `">`, References: []string{refChartURI},
	}

	refs.listErr = errors.New("refs down")
	result, _, err := tk.handleUpdate(refCtx("finance"), update)
	require.NoError(t, err)
	require.True(t, result.IsError, "a grant that could not be recorded refuses the write")

	refs.listErr = nil
	s3.putErr = errors.New("storage down")
	result, _, err = tk.handleUpdate(refCtx("finance"), update)
	require.NoError(t, err)
	require.True(t, result.IsError)
	assert.Contains(t, errText(t, result), "failed to upload new content")

	// The grant ahead of the write is recorded; putting it back is not.
	refs.replacesOK = 1
	result, _, err = tk.handlePatch(refCtx("finance"), manageAssetInput{
		Action: "patch", AssetID: id, References: []string{refChartURI},
		Edits: []textpatch.Edit{{Op: textpatch.OpInsertAfter, Find: "</h1>", Text: "<p>x</p>"}},
	})
	require.NoError(t, err)
	require.True(t, result.IsError)
	assert.Contains(t, errText(t, result), "failed to write patched content")
}
