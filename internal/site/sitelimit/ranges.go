package sitelimit

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// rangeChunk is how much one read of a large file fetches.
const rangeChunk = int64(4 << 20)

// RangeReader reads part of an object.
type RangeReader interface {
	GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) ([]byte, int64, error)
}

// Turns reads parts of objects as a site's turn comes.
type Turns struct {
	RangeReader
	Reads *Reads
	Site  string
}

// GetObjectRange waits for the site's turn and reads part of an object.
func (t Turns) GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) (part []byte, size int64, err error) {
	done, err := t.Reads.Wait(ctx, t.Site)
	if err != nil {
		return nil, 0, err
	}
	defer done()
	return t.RangeReader.GetObjectRange(ctx, bucket, key, offset, length)
}

// Ranges reads an object through ranged GETs, for a file too large to
// cache: a media file played from the middle costs only the part played.
type Ranges struct {
	ctx     context.Context // scoped to one request's ServeContent call
	objects RangeReader
	bucket  string
	key     string
	size    int64
	off     int64
	buf     []byte
	bufOff  int64
}

// NewRanges reads size bytes of an object. It is one request's: ctx ends it.
func NewRanges(ctx context.Context, objects RangeReader, bucket, key string, size int64) *Ranges {
	return &Ranges{ctx: ctx, objects: objects, bucket: bucket, key: key, size: size}
}

// Seek moves the read position.
func (s *Ranges) Seek(offset int64, whence int) (int64, error) {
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
func (s *Ranges) Read(p []byte) (int, error) {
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
