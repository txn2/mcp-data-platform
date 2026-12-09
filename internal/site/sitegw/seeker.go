package sitegw

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// rangeChunk is how much one read of a large file fetches.
const rangeChunk = int64(4 << 20)

// opened is a file being read.
type opened struct {
	io.ReadSeeker
	close func()
	// held is true for a file this replica's memory or disk held.
	held bool
}

// open is a seekable view of an object: its bytes when it is small enough to
// hold, a disk copy when it is not, and ranges of the object itself past what
// is cached at all.
func (g *Gateway) open(ctx context.Context, siteID, cacheKey, objectKey string, size int64) (*opened, error) {
	noop := func() {}
	// Past what memory holds, with no disk to hold it, ranges of the object
	// are what serve it: fetching it whole per request would cost a full read
	// for every Range.
	if size <= maxDiskItem && (size <= maxMemoryItem || g.cache.dir != "") {
		if size > maxMemoryItem {
			if f := g.cache.readDisk(cacheKey); f != nil {
				g.cacheRead(ctx, cacheReadDisk)
				return &opened{ReadSeeker: f, close: func() { _ = f.Close() }, held: true}, nil
			}
		}
		body, held, err := g.bytes(ctx, siteID, cacheKey, objectKey)
		if err != nil {
			return nil, err
		}
		return &opened{ReadSeeker: bytes.NewReader(body), close: noop, held: held}, nil
	}
	g.cacheRead(ctx, cacheReadRange)
	return &opened{ReadSeeker: &objectSeeker{ctx: ctx, objects: turns{g.deps.Objects, g.reads, siteID}, bucket: g.deps.Bucket, key: objectKey, size: size}, close: noop}, nil
}

// objectSeeker reads an object through ranged GETs, for a file too large to
// cache: a media file played from the middle costs only the part played.
type objectSeeker struct {
	ctx     context.Context //nolint:containedctx // scoped to one request's ServeContent call
	objects rangeReader
	bucket  string
	key     string
	size    int64
	off     int64
	buf     []byte
	bufOff  int64
}

// Seek moves the read position.
func (s *objectSeeker) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = s.off + offset
	case io.SeekEnd:
		next = s.size + offset
	default:
		return 0, errors.New("invalid whence")
	}
	if next < 0 {
		return 0, errors.New("negative position")
	}
	s.off = next
	return next, nil
}

// Read serves from the held chunk, fetching the next one when the position
// has left it.
func (s *objectSeeker) Read(p []byte) (int, error) {
	if s.off >= s.size {
		return 0, io.EOF
	}
	if s.off < s.bufOff || s.off >= s.bufOff+int64(len(s.buf)) {
		length := min(rangeChunk, s.size-s.off)
		body, _, err := s.objects.GetObjectRange(s.ctx, s.bucket, s.key, s.off, length)
		if err != nil {
			return 0, fmt.Errorf("reading a range: %w", err)
		}
		if len(body) == 0 {
			return 0, io.ErrUnexpectedEOF
		}
		s.buf, s.bufOff = body, s.off
	}
	n := copy(p, s.buf[s.off-s.bufOff:])
	s.off += int64(n)
	return n, nil
}

// serveBytes answers from body, with ranges and conditional requests.
func serveBytes(w http.ResponseWriter, r *http.Request, body []byte) {
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}
