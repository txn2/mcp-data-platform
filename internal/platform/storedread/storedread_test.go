package storedread

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// library is a resource store and its version trail over a map.
type library struct {
	resource.Store
	files    map[string]*resource.Resource
	versions map[string][]resource.Version
	err      error
}

func (l *library) Get(_ context.Context, id string) (*resource.Resource, error) {
	if l.err != nil {
		return nil, l.err
	}
	if r, ok := l.files[id]; ok {
		return r, nil
	}
	return nil, fmt.Errorf("scanning resource: %w", sql.ErrNoRows)
}

func (l *library) GetByURI(_ context.Context, uri string) (*resource.Resource, error) {
	for _, r := range l.files {
		if r.URI == uri {
			return r, nil
		}
	}
	return nil, fmt.Errorf("scanning resource: %w", sql.ErrNoRows)
}

// kept adds the version trail to a library.
type kept struct{ *library }

func (kept) AddRevision(context.Context, resource.Revision) (*resource.Version, error) {
	return nil, errors.New("not used")
}

func (k kept) ListVersions(_ context.Context, id string) ([]resource.Version, error) {
	if k.err != nil {
		return nil, k.err
	}
	return k.versions[id], nil
}

func (k kept) GetVersion(_ context.Context, id string, version int) (*resource.Version, error) {
	for _, v := range k.versions[id] {
		if v.Version == version {
			return &v, nil
		}
	}
	return nil, fmt.Errorf("reading version: %w", sql.ErrNoRows)
}

func (kept) PruneVersions(context.Context, string, int) ([]resource.Version, error) { return nil, nil }

// objects is a bucket of objects read by range.
type objects map[string]string

func (o objects) GetObjectRange(_ context.Context, bucket, key string, offset, length int64) (body []byte, size int64, err error) {
	held, ok := o[bucket+"/"+key]
	if !ok {
		return nil, 0, errors.New("no such key")
	}
	end := min(offset+length, int64(len(held)))
	return []byte(held[offset:end]), int64(len(held)), nil
}

type assets map[string]*portaldomain.Asset

func (a assets) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	if id == "broken" {
		return nil, errors.New("connection refused")
	}
	if got, ok := a[id]; ok {
		return got, nil
	}
	return nil, fmt.Errorf("querying asset: %w", sql.ErrNoRows)
}

type assetVersions map[int]*portaldomain.AssetVersion

func (a assetVersions) GetByVersion(_ context.Context, _ string, version int) (*portaldomain.AssetVersion, error) {
	if v, ok := a[version]; ok {
		return v, nil
	}
	return nil, fmt.Errorf("querying version: %w", sql.ErrNoRows)
}

// shares grants an asset to people by address.
type shares struct {
	portaldomain.ShareStore
	to map[string]portaldomain.SharePermission
}

func (s shares) grant(email string) *portaldomain.Share {
	perm, ok := s.to[email]
	if !ok || email == "" {
		return nil
	}
	return &portaldomain.Share{Permission: perm}
}

func (s shares) GetActiveShareForTarget(_ context.Context, _, _, _, email string) (*portaldomain.Share, error) {
	return s.grant(email), nil
}

func (s shares) ListByAsset(context.Context, string) ([]portaldomain.Share, error) {
	out := make([]portaldomain.Share, 0, len(s.to))
	for email, perm := range s.to {
		out = append(out, portaldomain.Share{SharedWithEmail: email, Permission: perm})
	}
	return out, nil
}

func (shares) GetUserAssetPermissionViaCollection(context.Context, string, string, string) (portaldomain.SharePermission, error) {
	return "", nil
}

const (
	ownerID, ownerEmail = "u-owner", "owner@example.com"
	contractRef         = "mcp:resource:res1"
	contractURI         = "mcp://user/u-owner/contracts/contract.pdf"
	chartRef            = "mcp:asset:chart"
)

// libraryOf and assetsOf are the fakes a fixture holds.
func libraryOf(t *testing.T, cfg Config) kept {
	t.Helper()
	lib, ok := cfg.Resources.(kept)
	require.True(t, ok)
	return lib
}

func assetsOf(t *testing.T, cfg Config) assets {
	t.Helper()
	held, ok := cfg.Assets.(assets)
	require.True(t, ok)
	return held
}

func fixture() Config {
	lib := kept{&library{
		files: map[string]*resource.Resource{"res1": {
			ID: "res1", Scope: resource.ScopeUser, ScopeID: ownerID,
			URI: contractURI, Filename: "contract.pdf", OriginalFilename: "Contract 2026.pdf", MIMEType: "application/pdf",
			SizeBytes: 5, S3Key: "contract/v2",
		}},
		versions: map[string][]resource.Version{"res1": {
			{ResourceID: "res1", Version: 2, MIMEType: "application/pdf", SizeBytes: 5, S3Key: "contract/v2", ContentSHA256: "recorded"},
			{ResourceID: "res1", Version: 1, MIMEType: "text/plain", SizeBytes: 3, S3Key: "contract/v1"},
		}},
	}}
	return Config{
		Resources: lib, ResourceBucket: "files",
		ResourceObjects: objects{"files/contract/v2": "%PDF2", "files/contract/v1": "abc"},
		Assets: assets{
			"chart": {
				ID: "chart", OwnerID: ownerID, OwnerEmail: ownerEmail, Name: "chart", ContentType: "text/csv",
				S3Bucket: "assets", S3Key: "chart/v3", SizeBytes: 6, CurrentVersion: 3, PublishedVersion: 2,
			},
		},
		AssetVersions: assetVersions{2: {Version: 2, S3Key: "chart/v2", S3Bucket: "assets", ContentType: "text/csv", SizeBytes: 4}},
		AssetObjects:  objects{"assets/chart/v3": "a,b\n3\n", "assets/chart/v2": "a\n2\n"},
		Access: access.Config{
			Shares: shares{to: map[string]portaldomain.SharePermission{
				"viewer@example.com": portaldomain.PermissionViewer, "editor@example.com": portaldomain.PermissionEditor,
				"history@example.com": portaldomain.PermissionViewer,
			}},
			PortalPermissions: func(roles []string) persona.PortalAccess {
				on := len(roles) > 0 && roles[0] == "history"
				return persona.PortalAccess{History: &on}
			},
		},
	}
}

// as is a call's context for one caller.
func as(pc middleware.PlatformContext) context.Context {
	return middleware.WithPlatformContext(context.Background(), &pc)
}

func owner() context.Context {
	return as(middleware.PlatformContext{UserID: ownerID, UserEmail: ownerEmail})
}

func person(name string) middleware.PlatformContext {
	return middleware.PlatformContext{UserID: "u-" + name, UserEmail: name + "@example.com", Roles: []string{name}}
}

// ownersRun is a script's run acting for the owner.
func ownersRun() context.Context {
	return as(middleware.PlatformContext{
		UserID: "script:daily", UserEmail: ownerEmail, Source: middleware.SourceScript,
		OnBehalfOfEmail: ownerEmail, OnBehalfOfSub: ownerID,
	})
}

func TestFindOpensAResourceByReferenceAndByAddress(t *testing.T) {
	for _, ref := range []string{contractRef, " " + contractRef, contractURI} {
		for who, ctx := range map[string]context.Context{"owner": owner(), "owner's run": ownersRun()} {
			t.Run(who+" "+ref, func(t *testing.T) {
				file, err := New(fixture()).Find(ctx, ref, storedfile.Want{})

				require.NoError(t, err)
				assert.Equal(t, storedfile.Pin{Reference: contractRef, Version: 2, Size: 5, SHA256: "recorded"}, file.Pin)
				assert.Equal(t, "Contract 2026.pdf", file.Name)
				assert.Equal(t, "application/pdf", file.ContentType)
				for range 2 {
					body, err := io.ReadAll(file.Bytes(ctx))
					require.NoError(t, err)
					assert.Equal(t, "%PDF2", string(body), "the version is read from its start each time")
				}
			})
		}
	}
}

func TestFindOpensAnExactVersion(t *testing.T) {
	r := New(fixture())

	file, err := storedfile.Open(owner(), r, contractRef, storedfile.Want{Version: 1})
	require.NoError(t, err)
	assert.Equal(t, storedfile.Pin{
		Reference: contractRef, Version: 1, Size: 3,
		SHA256: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
	}, file.Pin)
	assert.Equal(t, "text/plain", file.ContentType)

	for _, ref := range []string{contractRef, chartRef} {
		_, err = r.Find(owner(), ref, storedfile.Want{Version: 9})
		require.ErrorIs(t, err, storedfile.ErrVersionGone, ref)
		assert.NotErrorIs(t, err, storedfile.ErrNotFound, ref)
	}
	_, err = r.Find(owner(), contractRef, storedfile.Want{Version: -1})
	assert.ErrorContains(t, err, "numbered from 1")
}

// TestAFileTheCallerMayNotReadAnswersAsOneThatIsNotThere: the refusal of a
// file that exists differs from the refusal of one that does not by nothing
// but the reference the caller wrote.
func TestAFileTheCallerMayNotReadAnswersAsOneThatIsNotThere(t *testing.T) {
	r := New(fixture())
	stranger := as(person("stranger"))
	for _, tc := range []struct{ held, missing string }{
		{contractRef, "mcp:resource:none"},
		{contractURI, "mcp://user/u-owner/contracts/none.pdf"},
		{chartRef, "mcp:asset:none"},
	} {
		_, denied := r.Find(stranger, tc.held, storedfile.Want{})
		_, absent := r.Find(stranger, tc.missing, storedfile.Want{})
		require.ErrorIs(t, denied, storedfile.ErrNotFound)
		require.ErrorIs(t, absent, storedfile.ErrNotFound)
		assert.Equal(t, fmt.Sprintf("reading %q: %v", tc.held, storedfile.ErrNotFound), denied.Error())
		assert.Equal(t, fmt.Sprintf("reading %q: %v", tc.missing, storedfile.ErrNotFound), absent.Error())
		// A named version is no way round it.
		_, denied = r.Find(stranger, tc.held, storedfile.Want{Version: 9})
		assert.ErrorIs(t, denied, storedfile.ErrNotFound)
		assert.NotErrorIs(t, denied, storedfile.ErrVersionGone)
	}
}

func TestFindServesEachReaderOfAnAssetTheirVersion(t *testing.T) {
	admin := person("admin")
	admin.IsAdmin = true
	for name, tc := range map[string]struct {
		ctx     context.Context
		version int
	}{
		"owner":       {owner(), 3},
		"owner's run": {ownersRun(), 3},
		"admin":       {as(admin), 3},
		"editor":      {as(person("editor")), 3},
		"viewer":      {as(person("viewer")), 2},
	} {
		t.Run(name, func(t *testing.T) {
			file, err := New(fixture()).Find(tc.ctx, chartRef, storedfile.Want{})

			require.NoError(t, err)
			assert.Equal(t, tc.version, file.Version)
			assert.Equal(t, "chart.csv", file.Name)
			assert.Empty(t, file.SHA256, "an asset version records no hash")
			require.NoError(t, file.Digest(tc.ctx))
			assert.Len(t, file.SHA256, 64)
		})
	}
}

// TestAReaderIsToldNothingOfAVersionPastTheOneTheyAreServed: version 3 exists
// and version 7 does not, and a viewer cannot tell.
func TestAReaderIsToldNothingOfAVersionPastTheOneTheyAreServed(t *testing.T) {
	r := New(fixture())
	for _, name := range []string{"viewer", "history"} {
		for _, version := range []int{3, 7} {
			_, err := r.Find(as(person(name)), chartRef, storedfile.Want{Version: version})
			require.ErrorIs(t, err, storedfile.ErrNotFound)
			assert.EqualError(t, err, fmt.Sprintf("you are served version 2 of mcp:asset:chart, and cannot read version %d", version))
		}
	}
	// History reads what is before the published version, and says it is gone.
	_, err := r.Find(as(person("history")), chartRef, storedfile.Want{Version: 1})
	assert.ErrorIs(t, err, storedfile.ErrVersionGone)
}

// TestARunReadsWhatItsPersonOwnsAndNoMore: neither a share to them nor their
// administrator persona, nor another person's script of the same name.
func TestARunReadsWhatItsPersonOwnsAndNoMore(t *testing.T) {
	cfg := fixture()
	assetsOf(t, cfg)["twin"] = &portaldomain.Asset{
		ID: "twin", OwnerID: "script:daily", OwnerEmail: "peer@example.com", S3Bucket: "assets", S3Key: "chart/v3", SizeBytes: 6, CurrentVersion: 1,
	}
	r := New(cfg)
	run := func(email string, admin bool) context.Context {
		return as(middleware.PlatformContext{
			UserID: "script:daily", UserEmail: email, Source: middleware.SourceScript, IsAdmin: admin, OnBehalfOfEmail: email,
		})
	}
	for name, ctx := range map[string]context.Context{"shared with its person": run("editor@example.com", false), "administrator's": run("admin@example.com", true)} {
		_, err := r.Find(ctx, chartRef, storedfile.Want{})
		assert.ErrorIs(t, err, storedfile.ErrNotFound, name)
	}
	_, err := r.Find(ownersRun(), "mcp:asset:twin", storedfile.Want{})
	assert.ErrorIs(t, err, storedfile.ErrNotFound)
}

func TestFindRefusesWhatItCannotAnswer(t *testing.T) {
	r := New(fixture())

	_, err := r.Find(context.Background(), contractRef, storedfile.Want{})
	require.ErrorIs(t, err, storedfile.ErrNotFound, "no caller")

	_, err = r.Find(owner(), "https://example.com/contract.pdf", storedfile.Want{})
	require.ErrorContains(t, err, "does not name a stored file: pass mcp:resource:<id>, mcp:asset:<id>, or the file's mcp:// address")

	_, err = r.Find(owner(), contractRef, storedfile.Want{MaxBytes: 4})
	var large *storedfile.TooLargeError
	require.ErrorAs(t, err, &large)
	assert.Equal(t, storedfile.TooLargeError{Reference: contractRef, Size: 5, Limit: 4}, *large)
	_, err = r.Find(owner(), contractRef, storedfile.Want{MaxBytes: 5})
	require.NoError(t, err)

	// A store that is down is not a file that is not there.
	_, err = r.Find(owner(), "mcp:asset:broken", storedfile.Want{})
	require.Error(t, err)
	require.NotErrorIs(t, err, storedfile.ErrNotFound)
	down := fixture()
	libraryOf(t, down).err = errors.New("connection refused")
	_, err = New(down).Find(owner(), contractRef, storedfile.Want{})
	require.Error(t, err)
	require.NotErrorIs(t, err, storedfile.ErrNotFound)
	_, err = New(down).Find(owner(), contractURI, storedfile.Want{})
	assert.ErrorContains(t, err, "reading the versions of")

	// A deployment that stores no files has none to read.
	for _, ref := range []string{contractRef, chartRef} {
		_, err = New(Config{}).Find(owner(), ref, storedfile.Want{})
		assert.ErrorIs(t, err, storedfile.ErrNotFound)
	}
}

func TestADeploymentWithNoHistoryHasOnlyTheHead(t *testing.T) {
	cfg := fixture()
	cfg.Resources = libraryOf(t, cfg).library
	cfg.AssetVersions = nil
	r := New(cfg)

	file, err := r.Find(owner(), contractRef, storedfile.Want{})
	require.NoError(t, err)
	assert.Zero(t, file.Version)
	assert.Equal(t, int64(5), file.Size)

	_, err = r.Find(owner(), contractRef, storedfile.Want{Version: 2})
	require.ErrorIs(t, err, storedfile.ErrVersionGone)
	_, err = r.Find(owner(), chartRef, storedfile.Want{Version: 2})
	assert.ErrorIs(t, err, storedfile.ErrVersionGone)
}

func TestAPersonReadsTheLibrariesOfEveryPersonaTheyHold(t *testing.T) {
	cfg := fixture()
	contract := libraryOf(t, cfg).files["res1"]
	contract.Scope, contract.ScopeID = resource.ScopePersona, "analyst"
	held := person("stranger")
	held.PersonaName = "viewer"

	_, err := New(cfg).Find(as(held), contractRef, storedfile.Want{})
	require.ErrorIs(t, err, storedfile.ErrNotFound)

	cfg.PersonasForRoles = func([]string) []string { return []string{"viewer", "analyst"} }
	_, err = New(cfg).Find(as(held), contractRef, storedfile.Want{})
	assert.NoError(t, err)
}
