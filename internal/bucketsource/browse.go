package bucketsource

import (
	"context"
	"errors"
	"slices"
	"strings"

	s3kit "github.com/txn2/mcp-data-platform/pkg/toolkits/s3"
)

// Connection is a connection to object storage the caller may read.
type Connection struct {
	Name        string `json:"name" example:"web-files"`
	Description string `json:"description,omitempty"`
}

// Browser lists what a caller can choose a source from: the connections of the
// deployment, and the buckets a connection's credentials list, inside its
// bucket_prefix.
type Browser interface {
	Connections() []Connection
	Buckets(ctx context.Context, connection string) ([]string, error)
}

// Folders are the folders directly under a prefix.
type Folders struct {
	Items []string `json:"items" example:"exports/site/"`
	// More is true when there are more than are listed.
	More bool `json:"more"`
}

func (a *Access) browser() (Browser, error) {
	if a != nil {
		if b, ok := a.Clients.(Browser); ok {
			return b, nil
		}
	}
	return nil, refused("this deployment has no S3 connections to read from")
}

// Connections are the connections the caller may read a bucket of.
func (a *Access) Connections(ctx context.Context) []Connection {
	out := []Connection{}
	b, err := a.browser()
	if err != nil {
		return out
	}
	for _, c := range b.Connections() {
		if a.permit(ctx, c.Name) == nil {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(x, y Connection) int { return strings.Compare(x.Name, y.Name) })
	return out
}

// Buckets are the names of the buckets the caller may read on a connection.
func (a *Access) Buckets(ctx context.Context, connection string) ([]string, error) {
	b, err := a.browser()
	if err != nil {
		return nil, err
	}
	if err := a.permit(ctx, connection); err != nil {
		return nil, err
	}
	names, err := b.Buckets(ctx, connection)
	if err != nil {
		if errors.Is(err, ErrRefused) {
			return nil, err
		}
		return nil, (&Bucket{src: Source{Connection: connection}}).storeFailure(ctx, "listing the buckets of", err)
	}
	slices.Sort(names)
	return names, nil
}

// Folders are the folders under src, whose names start with starts.
func (a *Access) Folders(ctx context.Context, src Source, starts string) (*Folders, error) {
	b, err := a.Open(ctx, src)
	if err != nil {
		return nil, err
	}
	if unsafeName(starts) {
		return nil, refused("%q is not the start of a folder's name", starts)
	}
	page, err := b.client.ListObjects(ctx, b.src.Bucket, b.src.Prefix+starts, slash, pageSize, "")
	if err != nil {
		return nil, b.storeFailure(ctx, "listing", err)
	}
	return &Folders{Items: append([]string{}, page.CommonPrefixes...), More: page.IsTruncated}, nil
}

// Connections are the S3 connections of the deployment, those that wait for a
// secret left out.
func (r registryClients) Connections() []Connection {
	out := []Connection{}
	if r.reg == nil {
		return out
	}
	for _, tk := range r.reg.GetByKind("s3") {
		s3tk, ok := tk.(*s3kit.Toolkit)
		if !ok {
			continue
		}
		for _, c := range s3tk.ListConnections() {
			if s3tk.WaitingConnection(c.Name) == nil {
				out = append(out, Connection{Name: c.Name, Description: c.Description})
			}
		}
	}
	return out
}

// Buckets are a connection's buckets as s3_list answers them: inside its
// bucket_prefix, without the platform's own.
func (r registryClients) Buckets(ctx context.Context, connection string) ([]string, error) {
	if r.reg != nil {
		for _, tk := range r.reg.GetByKind("s3") {
			s3tk, ok := tk.(*s3kit.Toolkit)
			if !ok || !s3tk.HasConnection(connection) {
				continue
			}
			names, err := s3tk.BucketNames(ctx, connection)
			if err != nil {
				return nil, err
			}
			return slices.DeleteFunc(names, func(name string) bool {
				_, own := s3kit.IsReserved(name)
				_, outside := s3tk.OutsideBucketPrefix(connection, name)
				return own || outside
			}), nil
		}
	}
	return nil, refused("no S3 connection named %q", connection)
}
