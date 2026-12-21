// Package storedread is the one reader of a stored file named by a reference
// or an address, as the caller (#3201): a managed resource or a portal asset,
// resolved once and held at one version.
//
// Who may read a file is decided where it always is. A resource is opened by
// resource.Claims.Find, with the folder grants and the shares; an asset by its
// owner, an administrator, or a share. A script's run reads what the person it
// acts for owns, and neither what is shared with them nor what they administer.
package storedread

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// AssetGetter resolves one asset id to its record.
type AssetGetter interface {
	Get(ctx context.Context, id string) (*portaldomain.Asset, error)
}

// Config is what files are found in and read from. A nil store or object
// client leaves that kind of file unreadable, which answers as not found.
type Config struct {
	Resources       resource.Store
	ResourceObjects tablecsv.RangeGetter
	ResourceBucket  string

	Assets        AssetGetter
	AssetVersions portaldomain.VersionReader
	AssetObjects  tablecsv.RangeGetter
	// Access judges who else reads an asset. Its Shares may be nil, and then
	// only owners and administrators do.
	Access access.Config

	// PersonasForRoles names every persona a person's roles reach, whose
	// libraries they read beside their own persona's.
	PersonasForRoles func(roles []string) []string
}

// Reader finds stored files. It is a storedfile.Finder.
type Reader struct {
	cfg     Config
	checker *access.Checker
}

// New builds a reader over the stores cfg names.
func New(cfg Config) *Reader {
	r := &Reader{cfg: cfg}
	if cfg.Access.Shares != nil {
		r.checker = access.New(cfg.Access)
	}
	return r
}

// Find is the file ref names, at the version want asks for, as the caller of
// ctx. ref is mcp:resource:<id>, mcp:asset:<id>, or a managed resource's
// address, under the deployment's scheme or mcp.
//
// A file the caller may not read and one that does not exist are both
// storedfile.ErrNotFound in the same words. A version that is not kept is
// storedfile.ErrVersionGone, told only to a caller who may read the file.
func (r *Reader) Find(ctx context.Context, ref string, want storedfile.Want) (*storedfile.File, error) {
	name := refscheme.Canon(strings.TrimSpace(ref))
	if want.Version < 0 {
		return nil, fmt.Errorf("version %d is not a version number: versions are numbered from 1", want.Version)
	}
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return nil, notFound(ref)
	}
	var (
		file *storedfile.File
		err  error
	)
	if id, ok := strings.CutPrefix(name, refscheme.Asset); ok {
		file, err = r.findAsset(ctx, pc, ref, id, want.Version)
	} else if id, ok := strings.CutPrefix(name, refscheme.Resource); ok {
		file, err = r.findResource(ctx, pc, ref, id, want.Version)
	} else if refscheme.IsResourceAddress(name) {
		file, err = r.findResource(ctx, pc, ref, name, want.Version)
	} else {
		return nil, fmt.Errorf("the reference %q does not name a stored file: pass %s<id>, %s<id>, or the file's %s:// address",
			ref, refscheme.Display(refscheme.Resource), refscheme.Display(refscheme.Asset), refscheme.StoredResourceScheme())
	}
	if err != nil {
		return nil, err
	}
	if want.MaxBytes > 0 && file.Size > want.MaxBytes {
		return nil, &storedfile.TooLargeError{Reference: file.Reference, Size: file.Size, Limit: want.MaxBytes}
	}
	return file, nil
}

// notFound is what a caller is told of a file they may not read and of one
// that does not exist.
func notFound(ref string) error { return fmt.Errorf("reading %q: %w", ref, storedfile.ErrNotFound) }

// claims is the caller as the resource library judges them: what fetch and
// resources/read open for them.
func (r *Reader) claims(ctx context.Context, pc *middleware.PlatformContext) resource.Claims {
	c := resource.BuildClaims(pc.UserID, pc.UserEmail, pc.PersonaName, pc.Roles, pc.IsAdmin).
		ActingFor(pc.OnBehalfOfEmail, pc.OnBehalfOfSub).WithFolderGrants(ctx)
	if r.cfg.PersonasForRoles != nil {
		for _, held := range r.cfg.PersonasForRoles(pc.Roles) {
			if !slices.Contains(c.Personas, held) {
				c.Personas = append(c.Personas, held)
			}
		}
	}
	return c.WithShares(ctx)
}

// findResource finds a managed resource by its id or address.
func (r *Reader) findResource(ctx context.Context, pc *middleware.PlatformContext, ref, name string, version int) (*storedfile.File, error) {
	if r.cfg.Resources == nil || r.cfg.ResourceObjects == nil {
		return nil, notFound(ref)
	}
	res, err := r.claims(ctx, pc).Find(ctx, r.cfg.Resources, refscheme.StoredResourceScheme(), name)
	if errors.Is(err, resource.ErrNoSuchResource) {
		return nil, notFound(ref)
	}
	if err != nil {
		return nil, fmt.Errorf("finding %q: %w", ref, err)
	}
	v, err := r.resourceVersion(ctx, res, version)
	if err != nil {
		return nil, err
	}
	return &storedfile.File{
		Reference: refscheme.Resource + res.ID, Version: v.Version, Size: v.SizeBytes, SHA256: v.ContentSHA256,
		Name: res.DownloadName(), ContentType: cmp.Or(v.MIMEType, res.MIMEType),
		Bytes: blocks(r.cfg.ResourceObjects, r.cfg.ResourceBucket, v.S3Key, v.SizeBytes),
	}, nil
}

// resourceVersion is the version of a file asked for, or for 0 the one its
// head points at. A deployment that keeps no history has only the head, whose
// version is then 0.
func (r *Reader) resourceVersion(ctx context.Context, res *resource.Resource, version int) (*resource.Version, error) {
	ref := refscheme.Resource + res.ID
	head := &resource.Version{ResourceID: res.ID, MIMEType: res.MIMEType, SizeBytes: res.SizeBytes, S3Key: res.S3Key}
	history, ok := r.cfg.Resources.(resource.VersionStore)
	switch {
	case !ok && version > 0:
		return nil, &storedfile.VersionGoneError{Reference: ref, Version: version}
	case !ok:
		return head, nil
	case version > 0:
		v, err := history.GetVersion(ctx, res.ID, version)
		if resource.IsNotFound(err) {
			return nil, &storedfile.VersionGoneError{Reference: ref, Version: version}
		}
		if err != nil {
			return nil, fmt.Errorf("reading version %d of %s: %w", version, ref, err)
		}
		return v, nil
	}
	kept, err := history.ListVersions(ctx, res.ID)
	if err != nil {
		return nil, fmt.Errorf("reading the versions of %s: %w", ref, err)
	}
	for i := range kept {
		if kept[i].S3Key == res.S3Key {
			return &kept[i], nil
		}
	}
	return head, nil
}

// blocks reads one stored object from its start each time it is asked.
func blocks(objects tablecsv.RangeGetter, bucket, key string, size int64) func(context.Context) io.Reader {
	return func(ctx context.Context) io.Reader { return tablecsv.Blocks(ctx, objects, bucket, key, size) }
}

// findAsset finds a portal asset by its id.
func (r *Reader) findAsset(ctx context.Context, pc *middleware.PlatformContext, ref, id string, version int) (*storedfile.File, error) {
	if r.cfg.Assets == nil || r.cfg.AssetObjects == nil {
		return nil, notFound(ref)
	}
	a, err := r.liveAsset(ctx, ref, id)
	if err != nil {
		return nil, err
	}
	who := viewer{checker: r.checker, pc: pc}
	if pc.PersonaName != "" && !who.unattended() {
		ctx = portaldomain.WithCallerPersona(ctx, pc.PersonaName)
	}
	if !who.opens(ctx, a) {
		return nil, notFound(ref)
	}
	shown, err := r.assetAt(ctx, who, a, version)
	if err != nil {
		return nil, err
	}
	return &storedfile.File{
		Reference: refscheme.Asset + a.ID, Version: shown.CurrentVersion, Size: shown.SizeBytes,
		Name: blobserve.WithExtension(shown.Name, shown.ContentType), ContentType: shown.ContentType,
		Bytes: blocks(r.cfg.AssetObjects, shown.S3Bucket, shown.S3Key, shown.SizeBytes),
	}, nil
}

// liveAsset is the asset id names, unless it was deleted.
func (r *Reader) liveAsset(ctx context.Context, ref, id string) (*portaldomain.Asset, error) {
	a, err := r.cfg.Assets.Get(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("finding %q: %w", ref, err)
	}
	if err != nil || a == nil || a.DeletedAt != nil {
		return nil, notFound(ref)
	}
	return a, nil
}

// assetAt is the asset at the version asked for, or for 0 at the one the
// caller is served. A version past what they may read is refused by the one
// they are served, whether or not it exists.
func (r *Reader) assetAt(ctx context.Context, who viewer, a *portaldomain.Asset, version int) (*portaldomain.Asset, error) {
	ref := refscheme.Asset + a.ID
	newest, history := who.reach(ctx, a)
	served := a.VersionFor(who.edits(ctx, a))
	at := cmp.Or(version, served)
	if at != served && (!history || (at > newest && newest != a.CurrentVersion)) {
		return nil, &storedfile.VersionWithheldError{Reference: ref, Version: at, Served: served}
	}
	if at == a.CurrentVersion {
		return a, nil
	}
	if r.cfg.AssetVersions == nil {
		return nil, &storedfile.VersionGoneError{Reference: ref, Version: at}
	}
	v, err := r.cfg.AssetVersions.GetByVersion(ctx, a.ID, at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &storedfile.VersionGoneError{Reference: ref, Version: at}
	}
	if err != nil {
		return nil, fmt.Errorf("reading version %d of %s: %w", at, ref, err)
	}
	shown := *a
	shown.ShowVersion(v)
	return &shown, nil
}

// viewer is the caller as an asset judges them.
type viewer struct {
	checker *access.Checker
	pc      *middleware.PlatformContext
}

// unattended reports a script's run, which reads for the person it acts for.
func (v viewer) unattended() bool {
	return v.pc.OnBehalfOfEmail != "" || v.pc.Source == middleware.SourceScript
}

func (v viewer) owns(a *portaldomain.Asset) bool {
	return portaldomain.NewAssetOwner(v.pc.UserID, v.pc.UserEmail).ActingFor(v.pc.OnBehalfOfEmail).OwnsAsset(a)
}

func (v viewer) user() *access.User {
	return &access.User{UserID: v.pc.UserID, Email: v.pc.UserEmail, Roles: v.pc.Roles}
}

// manages reports the asset's owner, and an administrator in person.
func (v viewer) manages(a *portaldomain.Asset) bool {
	return v.owns(a) || (v.pc.IsAdmin && !v.unattended())
}

// shares reports whether the share graph is asked about this caller.
func (v viewer) shares() bool { return v.checker != nil && !v.unattended() }

func (v viewer) opens(ctx context.Context, a *portaldomain.Asset) bool {
	return v.manages(a) || (v.shares() && v.checker.CanViewAsset(ctx, a.ID, a, v.user()))
}

func (v viewer) edits(ctx context.Context, a *portaldomain.Asset) bool {
	return v.manages(a) || (v.shares() && v.checker.EditsAsset(ctx, a, v.user()))
}

// reach is the newest version the caller may read, and whether they read the
// ones before it (access.VersionReach).
func (v viewer) reach(ctx context.Context, a *portaldomain.Asset) (newest int, history bool) {
	if v.manages(a) || !v.shares() {
		return a.CurrentVersion, true
	}
	return v.checker.VersionReach(ctx, a, v.user())
}

var _ storedfile.Finder = (*Reader)(nil)
