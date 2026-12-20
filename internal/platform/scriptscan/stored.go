package scriptscan

import (
	"context"
	"errors"
	"fmt"
	"path"

	s3client "github.com/txn2/mcp-s3/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
)

// partReader is object storage that says which object a part is of.
type partReader interface {
	GetObjectPart(ctx context.Context, bucket, key string, offset, length int64) (*s3client.ObjectContent, error)
}

// Why a resource is not scanned.
var (
	errNoCalls   = errors.New("resources cannot be read here")
	errNoStreams = errors.New("this deployment cannot stream a managed resource to the file scanner")
)

// stored is a managed resource's object as a scan reads it: a part at a time,
// from object storage, and never whole.
type stored struct {
	objects     partReader
	rows        scriptsession.ResourceLookup
	bucket      string
	uri, id     string
	key         string
	size        int64
	etag        string
	partFetched bool
}

// open is the file a resource names, found as the run. The run's own read rule
// answers before any byte is read, and the row it found is matched by id to
// the object that is read. A file the run may not read and one that is not
// there end in the same error.
func (h Host) open(resource string) (filescan.File, error) {
	if h.Calls == nil {
		return filescan.File{}, errNoCalls
	}
	streams := scriptsession.InstalledStreams()
	if streams == nil {
		return filescan.File{}, errNoStreams
	}
	objects, ok := streams.Ranges.(partReader)
	if !ok {
		return filescan.File{}, errNoStreams
	}
	found, err := h.Calls.CallTool(h.Ctx, scriptsession.ResourceRecord, map[string]any{keyResource: resource})
	if err != nil {
		return filescan.File{}, err
	}
	uri, _ := found[scriptsession.KeyURI].(string)
	id, _ := found[scriptsession.KeyResourceID].(string)
	row, err := streams.Store.GetByURI(h.Ctx, uri)
	if err != nil || row == nil || row.ID != id {
		return filescan.File{}, scriptsession.NoResourceAt(uri)
	}
	s := &stored{
		objects: objects, rows: streams.Store, bucket: streams.Bucket,
		uri: uri, id: id, key: row.S3Key, size: row.SizeBytes,
	}
	return filescan.File{Name: path.Base(uri), Size: s.size, Part: s.part, Unchanged: s.unchanged}, nil
}

// part reads one part of the object, refusing it when the object is not the
// size the file's record says or not the one the first part came from.
func (s *stored) part(ctx context.Context, offset, length int64) ([]byte, error) {
	obj, err := s.objects.GetObjectPart(ctx, s.bucket, s.key, offset, length)
	if err != nil {
		return nil, fmt.Errorf("reading the stored file: %w", err)
	}
	if obj.Size != s.size || (s.partFetched && obj.ETag != s.etag) {
		return nil, filescan.ErrChanged
	}
	s.etag, s.partFetched = obj.ETag, true
	return obj.Body, nil
}

// unchanged reads the record and the object's first byte again: a new version,
// a delete and an object written over in place are each a file that changed.
func (s *stored) unchanged(ctx context.Context) error {
	row, err := s.rows.GetByURI(ctx, s.uri)
	if err != nil {
		return fmt.Errorf("reading the file's record again: %w", err)
	}
	if row == nil || row.ID != s.id || row.S3Key != s.key || row.SizeBytes != s.size {
		return filescan.ErrChanged
	}
	if s.size == 0 {
		return nil
	}
	_, err = s.part(ctx, 0, 1)
	return err
}
