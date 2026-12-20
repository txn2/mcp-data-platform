package scriptsession

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// A copy_in from a managed resource (#3148): copy_in names a resource, with
// format, header and gzip, in place of rows, and the file streams from
// storage into COPY a block at a time, never becoming the script's values. A
// file of a few hundred megabytes, a nightly export already in Resources,
// loads into an application table inside the run, its transaction included.

// The arguments a copy_in from a resource takes.
const (
	argResource = "resource"
	argFormat   = "format"
	argHeader   = "header"
	argGzip     = "gzip"
)

// ResourceStreams is what the platform installs for a copy_in or a scan to
// read a managed resource's bytes with: the resource store the reference resolves
// in, and the ranged reader and bucket its object is read from.
type ResourceStreams struct {
	Store  ResourceLookup
	Ranges tablecsv.RangeGetter
	Bucket string
}

// ResourceLookup finds a managed resource's stored row by its address.
type ResourceLookup interface {
	GetByURI(ctx context.Context, uri string) (*resource.Resource, error)
}

//nolint:gochecknoglobals // installed once by the platform, read by every script session it opens
var installedStreams atomic.Pointer[ResourceStreams]

// InstallResourceStreams sets what a copy_in from a resource reads with. A
// deployment with no managed resources installs nothing, and such a copy_in
// is refused saying so.
func InstallResourceStreams(s ResourceStreams) {
	if s.Store == nil || s.Ranges == nil {
		return
	}
	installedStreams.Store(&s)
}

// InstalledStreams is what a managed resource is streamed with on this
// deployment, nil for one that streams none.
func InstalledStreams() *ResourceStreams { return installedStreams.Load() }

// errNoStreams is the refusal of a copy_in from a resource on a deployment
// that cannot read one by range.
const errNoStreams = "this deployment cannot read a managed resource into copy_in; pass rows instead"

// fromResource reports whether a copy_in names a resource.
func fromResource(name string, args map[string]any) bool {
	ref, _ := args[argResource].(string)
	return name == AppDBCopyIn && strings.TrimSpace(ref) != ""
}

// copyInResource streams the resource args name into copy_in's table. The
// resource is found through manage_resource get as the run, so a file the run
// cannot read is refused in the words of one that is not there, and its
// record is then matched to the stored object by id.
func (c *SessionCaller) copyInResource(ctx context.Context, args map[string]any) (map[string]any, error) {
	ref, streams, err := resourceCopy(args)
	if err != nil {
		return nil, err
	}
	row, err := c.readableResource(ctx, streams, ref)
	if err != nil {
		return nil, err
	}
	gz, _ := args[argGzip].(bool)
	opts := tablecsv.StreamOptions{}
	if _, set := args[argGzip]; set {
		opts.Gzip = &gz
	}
	stream, err := tablecsv.OpenStream(ctx, streams.Ranges, streams.Bucket, row.S3Key, opts)
	if err != nil {
		return nil, invalid(fmt.Errorf("reading %s: %w", ref, err))
	}
	defer func() { _ = stream.Close() }()
	header, _ := args[argHeader].(bool)
	src := postgres.CopyIn{Source: stream, Header: header}
	if !stream.Gzipped {
		src.SourceBytes = stream.Size
	}
	call := maps.Clone(args)
	for _, k := range []string{argResource, argFormat, argHeader, argGzip} {
		delete(call, k)
	}
	out, err := c.appdb.callFrom(ctx, call, src)
	if err != nil {
		return nil, err
	}
	out[argResource] = ref
	return out, nil
}

// resourceCopy checks a copy_in from a resource before anything is read: its
// reference, and the streams this deployment reads one with.
func resourceCopy(args map[string]any) (string, *ResourceStreams, error) {
	ref, _ := args[argResource].(string)
	ref = strings.TrimSpace(ref)
	if format, _ := args[argFormat].(string); format != "" && format != "csv" {
		return "", nil, invalid(fmt.Errorf("copy_in reads a resource as csv; format %q is not csv", format))
	}
	if _, held := args[argRows]; held {
		return "", nil, invalid(errors.New("copy_in takes rows or a resource, not both"))
	}
	if !strings.HasPrefix(refscheme.Canon(ref), referencePrefix) {
		return "", nil, invalid(fmt.Errorf("copy_in names a resource by its reference (%s<id>), not %q", referencePrefix, ref))
	}
	streams := installedStreams.Load()
	if streams == nil {
		return "", nil, invalid(errors.New(errNoStreams))
	}
	return ref, streams, nil
}

// readableResource is the record the reference names, read as the run: the
// one manage_resource get answers for it, matched by id to the stored row
// its object is read from.
func (c *SessionCaller) readableResource(ctx context.Context, streams *ResourceStreams, ref string) (*resource.Resource, error) {
	notThere := invalid(fmt.Errorf("nothing the run can read is filed under %s", ref))
	out, err := c.CallTool(ctx, "manage_resource", map[string]any{"action": "get", "reference": ref})
	if err != nil {
		return nil, fmt.Errorf("resolving %s: %w", ref, err)
	}
	rec, _ := out["resource"].(map[string]any)
	uri, _ := rec["uri"].(string)
	id, _ := rec["resource_id"].(string)
	if uri == "" || id == "" {
		return nil, notThere
	}
	row, err := streams.Store.GetByURI(ctx, uri)
	if err != nil || row == nil || row.ID != id {
		return nil, notThere
	}
	return row, nil
}
