package bucketsource

import (
	"context"
	"errors"
	"io"

	s3client "github.com/txn2/mcp-s3/pkg/client"
)

// streamChunk is how much of an object a Stream holds at a time.
const streamChunk int64 = 16 << 20

// errPastEnd is a range that starts where the object ends.
var errPastEnd = errors.New("the range starts past the object's end")

// Stream reads one object a range at a time, for a reader that passes the
// bytes on: the largest object a limit allows is not held in memory (#3572).
// It is held to the limits a Read is, and refuses an object replaced between
// two ranges rather than joining two files.
type Stream struct {
	// ContentType is the type the object was stored with.
	ContentType string

	fetch func(offset, length int64) (*s3client.ObjectContent, error)
	b     *Bucket
	key   string
	etag  string
	buf   []byte
	next  int64
	last  bool
	err   error
}

// Stream opens o, reading its first range.
func (b *Bucket) Stream(ctx context.Context, o Object) (*Stream, error) {
	s := &Stream{b: b, key: o.Key, fetch: func(offset, length int64) (*s3client.ObjectContent, error) {
		got, err := b.client.GetObjectRange(ctx, b.src.Bucket, o.Key, offset, length)
		if errors.Is(err, s3client.ErrRangeNotSatisfiable) {
			return nil, errPastEnd
		}
		if err != nil {
			return nil, b.storeFailure(ctx, "reading "+o.Key, err)
		}
		return got, nil
	}}
	s.fill()
	if s.err != nil {
		return nil, s.err
	}
	return s, nil
}

// Err is why the stream ended before the object did, nil when it did not. A
// writer may report its own words for a failed read; these are the source's.
func (s *Stream) Err() error { return s.err }

// Read implements io.Reader.
func (s *Stream) Read(p []byte) (int, error) {
	if len(s.buf) == 0 && !s.last && s.err == nil {
		s.fill()
	}
	switch {
	case s.err != nil:
		return 0, s.err
	case len(s.buf) == 0:
		return 0, io.EOF
	}
	n := copy(p, s.buf)
	s.buf = s.buf[n:]
	return n, nil
}

// fill reads the next range into buf.
func (s *Stream) fill() {
	got, err := s.fetch(s.next, streamChunk)
	if errors.Is(err, errPastEnd) {
		// A zero-byte object, or one that ended with the last range.
		s.last = true
		return
	}
	if err != nil {
		s.err = err
		return
	}
	if s.next == 0 {
		s.ContentType, s.etag = got.ContentType, got.ETag
	} else if got.ETag != s.etag {
		s.err = refused("object %q was replaced while it was read; extract it again", s.key)
		return
	}
	n := int64(len(got.Body))
	s.next += n
	s.buf, s.last = got.Body, n < streamChunk
	s.err = s.b.within(s.key, s.next, n)
}

// within refuses an object that has given size bytes so far, n of them now,
// past what the listing was checked against.
func (b *Bucket) within(key string, size, n int64) error {
	if limit := b.lim.MaxObjectBytes; limit > 0 && size > limit {
		return refused("object %q is more than the %d bytes %s allows; it grew after the prefix was listed", key, limit, b.lim.ObjectBytesKey)
	}
	if total := b.read.Add(n); b.lim.MaxTotalBytes > 0 && total > b.lim.MaxTotalBytes {
		return refused("the objects under the prefix add up to more than the %d bytes %s allows; they grew after the prefix was listed", b.lim.MaxTotalBytes, b.lim.TotalBytesKey)
	}
	return nil
}
