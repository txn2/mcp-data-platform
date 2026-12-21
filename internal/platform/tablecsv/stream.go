package tablecsv

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// RangeGetter is a store's ranged read: length bytes of an object at offset,
// and the object's whole size. Every object client the platform holds for
// resources and assets offers it, which is what lets a file of any size be
// read a block at a time instead of whole.
type RangeGetter interface {
	GetObjectRange(ctx context.Context, bucket, key string, offset, length int64) (body []byte, size int64, err error)
}

// StreamOptions says how a stored file is read.
type StreamOptions struct {
	// Gzip forces the reading: true decompresses, false reads the bytes as
	// stored. Nil decides from the file's first two bytes, the gzip magic, so
	// a .csv.gz uploaded with a generic type still reads as the CSV it holds.
	Gzip *bool
	// MaxBytes bounds the bytes read out of the stream, after decompression,
	// so a small compressed file cannot expand without limit. Zero is no
	// bound. Past it, Read answers a *TooLargeError.
	MaxBytes int64
}

// Stream is a stored file read from the start, a block at a time, never held
// whole: the bytes it answers are the file's content, decompressed when it is
// gzipped, without the UTF-8 byte-order mark a spreadsheet export leads with,
// which would otherwise be read as part of the first value.
type Stream struct {
	// Size is the stored object's size in bytes, compressed when it is.
	Size int64
	// Gzipped reports whether the stored bytes are decompressed on the way.
	Gzipped bool

	r     io.Reader
	raw   *blockReader
	gz    *gzip.Reader
	max   int64
	count int64
}

// TooLargeError is a stream read past its MaxBytes.
type TooLargeError struct{ Limit int64 }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("the file holds more than the %d bytes that may be read from it", e.Limit)
}

// ErrNotGzip is a file read as gzip that is not.
var ErrNotGzip = errors.New("the file is not gzip-compressed")

// streamBlock is how much of the object one ranged read fetches.
const streamBlock = 4 << 20

// gzipMagic is the first two bytes of every gzip member.
var gzipMagic = []byte{0x1f, 0x8b}

// OpenStream opens a stored object for reading from its start. The size is
// learned from one small ranged read; the content is then fetched a block at
// a time as it is read, so memory stays at a block whatever the file's size.
func OpenStream(ctx context.Context, store RangeGetter, bucket, key string, opts StreamOptions) (*Stream, error) {
	head, size, err := store.GetObjectRange(ctx, bucket, key, 0, int64(len(gzipMagic)))
	if err != nil {
		return nil, fmt.Errorf("reading the file: %w", err)
	}
	raw := &blockReader{ctx: ctx, store: store, bucket: bucket, key: key, size: size}
	s := &Stream{Size: size, r: raw, raw: raw, max: opts.MaxBytes}
	s.Gzipped = bytes.HasPrefix(head, gzipMagic)
	if opts.Gzip != nil {
		if *opts.Gzip && !s.Gzipped {
			return nil, ErrNotGzip
		}
		s.Gzipped = *opts.Gzip
	}
	if s.Gzipped {
		gz, err := gzip.NewReader(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrNotGzip, err.Error()) //nolint:revive // begins with the error it wraps
		}
		s.gz, s.r = gz, gz
	}
	if s.r, err = skipBOM(s.r); err != nil {
		return nil, fmt.Errorf("reading the file: %w", err)
	}
	return s, nil
}

// Consumed is how many of the stored bytes the stream has read past, of Size:
// how far through the file a reader of it is, compressed or not. It is read on
// the goroutine reading the stream.
func (s *Stream) Consumed() int64 {
	return s.raw.next - int64(len(s.raw.block))
}

// skipBOM answers r without a leading UTF-8 byte-order mark.
func skipBOM(r io.Reader) (io.Reader, error) {
	head := make([]byte, len(bomUTF8))
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("reading the first bytes: %w", err)
	}
	if string(head[:n]) == bomUTF8 {
		return r, nil
	}
	return io.MultiReader(bytes.NewReader(head[:n]), r), nil
}

// Read reads the file's content, decompressed when it is gzipped.
func (s *Stream) Read(p []byte) (int, error) {
	if s.max > 0 && s.count >= s.max {
		// One byte more than the bound is what proves it was passed: a file
		// of exactly the bound reads to its end.
		var one [1]byte
		if n, _ := s.r.Read(one[:]); n > 0 {
			return 0, &TooLargeError{Limit: s.max}
		}
		return 0, io.EOF
	}
	if s.max > 0 && int64(len(p)) > s.max-s.count {
		p = p[:s.max-s.count]
	}
	n, err := s.r.Read(p)
	s.count += int64(n)
	return n, err //nolint:wrapcheck // the stream's own reads, named by the caller
}

// Close releases the decompressor. The object reads hold nothing open.
func (s *Stream) Close() error {
	if s.gz != nil {
		return s.gz.Close() //nolint:wrapcheck // nothing to add
	}
	return nil
}

// IsGzipName reports whether a file name or key names a gzip-compressed file.
func IsGzipName(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".gz")
}

// blockReader reads an object front to back, fetching streamBlock bytes at a
// time by ranged read and answering reads of any size from the block it holds.
type blockReader struct {
	ctx    context.Context //nolint:containedctx // an io.Reader carries no context of its own
	store  RangeGetter
	bucket string
	key    string
	size   int64
	next   int64  // the offset of the next block to fetch
	block  []byte // the unread rest of the block held
}

// Blocks reads the first size bytes of a stored object exactly as they are
// held, a block at a time: neither the byte-order mark nor the compression
// OpenStream takes off. An object that ends before size reads as cut short.
func Blocks(ctx context.Context, store RangeGetter, bucket, key string, size int64) io.Reader {
	return &blockReader{ctx: ctx, store: store, bucket: bucket, key: key, size: size}
}

func (b *blockReader) Read(p []byte) (int, error) {
	if len(b.block) == 0 {
		if err := b.fetch(); err != nil {
			return 0, err
		}
	}
	if len(p) == 0 {
		return 0, nil
	}
	n := copy(p, b.block)
	b.block = b.block[n:]
	return n, nil
}

// fetch reads the next block, or answers io.EOF past the object's end.
func (b *blockReader) fetch() error {
	if b.next >= b.size {
		return io.EOF
	}
	length := min(int64(streamBlock), b.size-b.next)
	body, _, err := b.store.GetObjectRange(b.ctx, b.bucket, b.key, b.next, length)
	if err != nil {
		return fmt.Errorf("reading bytes %d-%d: %w", b.next, b.next+length-1, err)
	}
	if len(body) == 0 {
		// A store that answered the range with nothing would otherwise spin.
		return io.ErrUnexpectedEOF
	}
	b.block, b.next = body, b.next+int64(len(body))
	return nil
}
