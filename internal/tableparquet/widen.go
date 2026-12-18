package tableparquet

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/encoding/thrift"
	"github.com/parquet-go/parquet-go/format"

	"github.com/txn2/mcp-data-platform/internal/tabletype"
)

// Bounds on what Widen holds of a file it did not write (#3173). A page's
// sizes are what its header claims, so each is checked before anything is
// allocated for it.
const (
	// maxPageBytes is the largest page of an unsigned column read, stored or
	// decompressed. Writers cut pages near 1 MB.
	maxPageBytes = 32 << 20
	// pageHeaderBytes is the longest page header read.
	pageHeaderBytes = 64 << 10
	// readAheadBytes is how much of the file is read at a time.
	readAheadBytes = 4 << 20
)

// TooLargeError means the unsigned columns of a file hold more than the Limit
// bytes a Widen was given, after decompression.
type TooLargeError struct{ Limit int64 }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("its unsigned integer columns hold more than %d MB, decompressed", e.Limit>>20)
}

// Widened is what Widen wrote: the columns a table over the copy declares,
// the ones it stores as another type than the file did, and the rows.
type Widened struct {
	Columns  []tabletype.Column
	Unsigned []Unsigned
	Rows     int64
}

// Widen copies the Parquet file r holds, of size bytes, to out with every
// unsigned 32-bit integer stored as an INT64 and every unsigned 64-bit one as
// a DECIMAL(20,0), the types Columns declares them as.
//
// Only the pages that hold those integers are decoded. Every other column is
// copied as it is stored, so its values are the file's to the byte, and the
// nulls and lists of a widened column are too: they are kept apart from its
// values. Nothing holds the file: it is read a block at a time and a page of a
// widened column at a time, and maxBytes, when positive, bounds what those
// pages hold between them.
//
// A file that is not what its footer says is refused. An error reading r or
// writing out is returned wrapped.
func Widen(r io.ReaderAt, size int64, out io.Writer, maxBytes int64) (done *Widened, err error) {
	// A decoder may panic on bytes that lie to it, and a conversion runs apart
	// from any request that would recover.
	defer func() {
		if p := recover(); p != nil {
			done, err = nil, notParquetf("one of its pages could not be read")
		}
	}()
	footerSize, err := checkMagic(r, size)
	if err != nil {
		return nil, err
	}
	var md fileFooter
	if err := readFooter(r, size, footerSize, &md); err != nil {
		return nil, err
	}
	root, err := buildTree(md.Schema)
	if err != nil {
		return nil, err
	}
	columns, err := columnsOf(root)
	if err != nil {
		return nil, err
	}
	if md.EncryptionAlgorithm.Value != nil {
		return nil, errors.New("the Parquet file's columns are encrypted, and the platform holds no key to read them with")
	}
	w := &widener{
		in: &readAhead{r: r, size: size}, end: size - int64(trailerBytes) - footerSize,
		out: out, left: maxBytes, limit: maxBytes, leaves: leavesOf(root, leafColumn{}, nil),
	}
	if err := w.file(&md); err != nil {
		return nil, err
	}
	return &Widened{Columns: columns, Unsigned: unsignedOf(root), Rows: md.NumRows}, nil
}

// leafColumn is one stored column: the width of the unsigned integers it
// holds, zero for any other, and whether its pages carry repetition and
// definition levels.
type leafColumn struct {
	width              int
	repeated, optional bool
}

// leavesOf lists the stored columns under n, in the order the file lists them.
func leavesOf(n *node, above leafColumn, out []leafColumn) []leafColumn {
	for _, child := range n.children {
		leaf := above
		switch rep, _ := child.el.RepetitionType.Get(); rep {
		case format.Repeated:
			leaf.repeated, leaf.optional = true, true
		case format.Optional:
			leaf.optional = true
		}
		if len(child.children) == 0 {
			leaf.width = unsignedWidth(child.el)
			out = append(out, leaf)
			continue
		}
		out = leavesOf(child, leaf, out)
	}
	return out
}

// widener writes one copy. end is where the file's pages stop and its footer
// begins, written how much of the copy is out, copied how much of the file its
// columns have taken, and left how much more the widened pages may hold.
type widener struct {
	in      *readAhead
	end     int64
	out     io.Writer
	written int64
	leaves  []leafColumn
	left    int64
	limit   int64
	copied  int64
}

// arrowSchema is the key Arrow keeps its own copy of the schema under, which
// would still say the widened columns are unsigned.
const arrowSchema = "ARROW:schema"

// file writes the whole copy, its footer last.
func (w *widener) file(md *fileFooter) error {
	if err := w.write([]byte(Magic)); err != nil {
		return err
	}
	for i := range md.RowGroups {
		if err := w.rowGroup(&md.RowGroups[i]); err != nil {
			return err
		}
	}
	for i := range md.Schema {
		if width := unsignedWidth(md.Schema[i]); width > 0 {
			widenElement(&md.Schema[i], width)
		}
	}
	md.KeyValueMetadata = slices.DeleteFunc(md.KeyValueMetadata, func(kv format.KeyValue) bool { return kv.Key == arrowSchema })
	footer, err := thrift.Marshal(new(thrift.CompactProtocol), md)
	if err != nil {
		return fmt.Errorf("writing the footer: %w", err)
	}
	// It is about as long as the file's own, which fits.
	size := len(footer)
	if size > math.MaxUint32 {
		return fmt.Errorf("writing the footer: it is %d bytes, more than a Parquet file can hold", size)
	}
	footer = binary.LittleEndian.AppendUint32(footer, uint32(size))
	return w.write(append(footer, Magic...))
}

// write appends b to the copy.
func (w *widener) write(b []byte) error {
	n, err := w.out.Write(b)
	w.written += int64(n)
	if err != nil {
		return fmt.Errorf("writing the copy: %w", err)
	}
	return nil
}

// rowGroup copies one row group's columns and rewrites where its footer entry
// says they are.
func (w *widener) rowGroup(rg *rowGroup) error {
	if len(rg.Columns) != len(w.leaves) {
		return notParquetf("a row group holds %d columns and its schema declares %d", len(rg.Columns), len(w.leaves))
	}
	rg.FileOffset, rg.TotalByteSize, rg.TotalCompressedSize = w.written, 0, 0
	for i := range rg.Columns {
		col := &rg.Columns[i]
		if err := w.chunk(col, w.leaves[i]); err != nil {
			return err
		}
		rg.TotalByteSize += col.MetaData.TotalUncompressedSize
		rg.TotalCompressedSize += col.MetaData.TotalCompressedSize
	}
	return nil
}

// chunk copies one column of a row group.
func (w *widener) chunk(col *columnChunk, leaf leafColumn) error {
	m := &col.MetaData
	start, err := w.chunkStart(col)
	if err != nil {
		return err
	}
	col.FileOffset = w.written
	if m.TotalCompressedSize == 0 {
		return emptyChunk(m, leaf, w.written)
	}
	moved := w.written - start
	pages := io.NewSectionReader(w.in, start, m.TotalCompressedSize)
	if leaf.width > 0 {
		return w.widenChunk(m, leaf, pages)
	}
	if _, err := io.Copy(writerFunc(w.write), pages); err != nil {
		return err //nolint:wrapcheck // the read's or the write's own error, named where it arose
	}
	m.DataPageOffset += moved
	if m.DictionaryPageOffset > 0 {
		m.DictionaryPageOffset += moved
	}
	return nil
}

// emptyChunk places a column that has no pages, which is one with no values.
func emptyChunk(m *columnMeta, leaf leafColumn, at int64) error {
	if m.NumValues != 0 {
		return endsInside(m)
	}
	m.DataPageOffset, m.DictionaryPageOffset = at, 0
	if leaf.width > 0 {
		m.Type = widenedPhysical(leaf.width)
		m.Statistics = thrift.Null[chunkStatistics]{}
	}
	return nil
}

// widenedPhysical is the physical type an unsigned integer is widened to.
func widenedPhysical(width int) format.Type {
	if width == uint32Bytes {
		return format.Int64
	}
	return format.FixedLenByteArray
}

// chunkStart is where a column's pages begin, once its footer entry is checked
// to place them inside the file. The columns together are held to the file's
// size, so entries naming the same bytes cannot make a copy of any size.
func (w *widener) chunkStart(col *columnChunk) (int64, error) {
	m := &col.MetaData
	if col.FilePath != "" {
		return 0, notParquetf("its column %s is in another file", nameOf(m))
	}
	size := m.TotalCompressedSize
	if size == 0 {
		return 0, nil
	}
	start := m.DataPageOffset
	if m.DictionaryPageOffset > 0 {
		start = min(start, m.DictionaryPageOffset)
	}
	if start < int64(len(Magic)) || start > w.end || size < 0 || size > w.end-start || size > w.end-w.copied {
		return 0, notParquetf("its footer places the column %s outside the file", nameOf(m))
	}
	w.copied += size
	return start, nil
}

// widenChunk copies one column of unsigned integers a page at a time, and
// says in its footer entry what the copy holds.
func (w *widener) widenChunk(m *columnMeta, leaf leafColumn, pages io.Reader) error {
	in := bufio.NewReaderSize(pages, pageHeaderBytes)
	start, uncompressed := w.written, int64(0)
	m.Encoding, m.EncodingStats = thrift.Slice[format.Encoding]{format.RLE}, nil
	m.DataPageOffset, m.DictionaryPageOffset = 0, 0
	for {
		p, err := w.readPage(in, m)
		if err != nil {
			return err
		}
		if p == nil {
			break
		}
		if err := p.widen(leaf, m.Codec); err != nil {
			return fmt.Errorf("the column %s: %w", nameOf(m), err)
		}
		m.place(p, w.written)
		n, err := w.writePage(p)
		if err != nil {
			return err
		}
		uncompressed += n
	}
	if m.DataPageOffset == 0 {
		return endsInside(m)
	}
	m.Type = widenedPhysical(leaf.width)
	m.TotalCompressedSize, m.TotalUncompressedSize = w.written-start, uncompressed
	// The bounds were the unsigned values'; the count of nulls still holds.
	m.Statistics.V = chunkStatistics{NullCount: m.Statistics.V.NullCount}
	return nil
}

// place records a page written at an offset: where the first of each kind is,
// and how its values are encoded.
func (m *columnMeta) place(p *page, at int64) {
	switch {
	case p.header.Type == format.DictionaryPage:
		m.DictionaryPageOffset = at
	case m.DataPageOffset == 0:
		m.DataPageOffset = at
	}
	if enc := p.encoding(); !slices.Contains(m.Encoding, enc) {
		m.Encoding = append(m.Encoding, enc)
	}
}

// readPage reads the next page of a column, or nil after the last.
func (w *widener) readPage(in *bufio.Reader, m *columnMeta) (*page, error) {
	head, err := in.Peek(pageHeaderBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("reading a page: %w", err)
	}
	if len(head) == 0 {
		return nil, nil //nolint:nilnil // the column has no more pages
	}
	p := &page{}
	reader := new(thrift.CompactProtocol).NewReaderFromBytes(head)
	if err := thrift.NewDecoder(reader).Decode(&p.header); err != nil {
		return nil, notParquetf("a page of its column %s has no readable header", nameOf(m))
	}
	if err := w.checkPage(&p.header, m); err != nil {
		return nil, err
	}
	_, _ = in.Discard(reader.BytesRead())
	p.body = make([]byte, p.header.CompressedPageSize)
	if _, err := io.ReadFull(in, p.body); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, endsInside(m)
		}
		return nil, fmt.Errorf("reading a page: %w", err)
	}
	return p, nil
}

// checkPage holds the sizes a page's header claims to what a page may hold,
// and to what is left of what the widened columns may hold together.
func (w *widener) checkPage(h *pageHeader, m *columnMeta) error {
	stored, plain := h.CompressedPageSize, h.UncompressedPageSize
	if stored < 0 || plain < 0 {
		return notParquetf("a page of its column %s has a negative size", nameOf(m))
	}
	if stored > maxPageBytes || plain > maxPageBytes {
		return fmt.Errorf("the column %s has a page of more than %d MB; write the file with smaller pages",
			nameOf(m), maxPageBytes>>20)
	}
	if w.limit <= 0 {
		return nil
	}
	if w.left -= int64(plain); w.left < 0 {
		return &TooLargeError{Limit: w.limit}
	}
	return nil
}

// writePage writes one page, and says how large it is uncompressed.
func (w *widener) writePage(p *page) (int64, error) {
	head, err := thrift.Marshal(new(thrift.CompactProtocol), &p.header)
	if err != nil {
		return 0, fmt.Errorf("writing a page header: %w", err)
	}
	if err := w.write(head); err != nil {
		return 0, err
	}
	return int64(len(head)) + int64(p.header.UncompressedPageSize), w.write(p.body)
}

// endsInside refuses a column whose pages stop before its footer entry says.
func endsInside(m *columnMeta) error {
	return notParquetf("it ends inside the column %s", nameOf(m))
}

// nameOf quotes a stored column's path as a refusal names it.
func nameOf(m *columnMeta) string {
	return fmt.Sprintf("%q", []string(m.PathInSchema))
}

// writerFunc is a function as an io.Writer that writes all it is given.
type writerFunc func([]byte) error

// Write calls f.
func (f writerFunc) Write(b []byte) (int, error) {
	if err := f(b); err != nil {
		return 0, err
	}
	return len(b), nil
}

// readAhead serves reads in order from a block of the file it holds, so a file
// of many small columns costs a read per block rather than one per column.
type readAhead struct {
	r    io.ReaderAt
	size int64
	off  int64
	buf  []byte
}

// ReadAt reads len(p) bytes at off.
func (a *readAhead) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		at := off + int64(n)
		if at >= a.size {
			return n, io.EOF
		}
		if at < a.off || at >= a.off+int64(len(a.buf)) {
			if err := a.fill(at); err != nil {
				return n, err
			}
		}
		n += copy(p[n:], a.buf[at-a.off:])
	}
	return n, nil
}

// fill holds the block of the file at off.
func (a *readAhead) fill(off int64) error {
	if a.buf == nil {
		a.buf = make([]byte, readAheadBytes)
	}
	a.off, a.buf = off, a.buf[:min(int64(readAheadBytes), a.size-off)]
	if n, err := a.r.ReadAt(a.buf, off); n < len(a.buf) {
		a.buf = a.buf[:0]
		if err == nil || errors.Is(err, io.EOF) {
			return notParquetf("it is shorter than the %d bytes it was stored as", a.size)
		}
		return fmt.Errorf("reading the file: %w", err)
	}
	return nil
}

// compressPage stores a page's bytes the way its column's are.
func compressPage(codec format.CompressionCodec, plain []byte) ([]byte, error) {
	if codec == format.Uncompressed {
		return plain, nil
	}
	out, err := parquet.LookupCompressionCodec(codec).Encode(nil, plain)
	if err != nil {
		return nil, fmt.Errorf("compressing a page: %w", err)
	}
	return out, nil
}
