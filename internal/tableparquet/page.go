package tableparquet

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/encoding/delta"
	"github.com/parquet-go/parquet-go/format"
	"github.com/pierrec/lz4/v4"
)

// page is one page of a column of unsigned integers: its header, and its body
// as the file stores it.
type page struct {
	header pageHeader
	body   []byte
}

// errPage is a page whose bytes are not what its header says.
var errPage = errors.New("one of its pages does not hold what its header says")

// encoding is how the page's values are encoded.
func (p *page) encoding() format.Encoding {
	switch p.header.Type {
	case format.DataPage:
		return p.header.DataPageHeader.V.Encoding
	case format.DataPageV2:
		return p.header.DataPageHeaderV2.V.Encoding
	}
	return p.header.DictionaryPageHeader.V.Encoding
}

// plainDictionary is how older writers name both a dictionary and the pages of
// positions in it.
const plainDictionary = format.PlainDictionary //nolint:staticcheck // deprecated for writing, and read all the same

// byDictionary reports a page holding positions in the column's dictionary,
// which widening the dictionary leaves as they are.
func byDictionary(enc format.Encoding) bool {
	return enc == plainDictionary || enc == format.RLEDictionary
}

// widen rewrites the page's integers as the type they are widened to, plainly
// encoded. Its levels, which place its nulls and lists, are kept as they are.
func (p *page) widen(leaf leafColumn, codec format.CompressionCodec) error {
	switch {
	case p.header.Type == format.DictionaryPage && p.header.DictionaryPageHeader.Valid:
		return p.widenDictionary(leaf, codec)
	case p.header.Type == format.DataPage && p.header.DataPageHeader.Valid:
		return p.widenV1(leaf, codec)
	case p.header.Type == format.DataPageV2 && p.header.DataPageHeaderV2.Valid:
		return p.widenV2(leaf, codec)
	}
	return errPage
}

// widenDictionary rewrites the column's dictionary, whose values are always
// plain.
func (p *page) widenDictionary(leaf leafColumn, codec format.CompressionCodec) error {
	if enc := p.encoding(); enc != format.Plain && enc != plainDictionary {
		return fmt.Errorf("its dictionary is encoded as %s, which the platform cannot read", enc)
	}
	plain, err := decompressPage(codec, p.body, int(p.header.UncompressedPageSize))
	if err != nil {
		return err
	}
	values, err := decodeUnsigned(format.Plain, leaf.width, plain, 0)
	if err != nil {
		return err
	}
	return p.store(nil, widenValues(leaf.width, values), codec)
}

// widenV1 rewrites a data page whose levels are compressed with its values.
func (p *page) widenV1(leaf leafColumn, codec format.CompressionCodec) error {
	h := &p.header.DataPageHeader.V
	if byDictionary(h.Encoding) {
		return nil
	}
	plain, err := decompressPage(codec, p.body, int(p.header.UncompressedPageSize))
	if err != nil {
		return err
	}
	at, err := levelsEnd(plain, leaf, h)
	if err != nil {
		return err
	}
	values, err := decodeUnsigned(h.Encoding, leaf.width, plain[at:], int(h.NumValues))
	if err != nil {
		return err
	}
	h.Encoding = format.Plain
	return p.store(nil, append(plain[:at:at], widenValues(leaf.width, values)...), codec)
}

// levelsEnd is where the levels at the start of a data page stop: one
// length-prefixed run for its repetition levels and one for its definition
// levels, each only when the column has them.
func levelsEnd(plain []byte, leaf leafColumn, h *dataPageHeader) (int, error) {
	at := 0
	for _, level := range []struct {
		present  bool
		encoding format.Encoding
	}{{leaf.repeated, h.RepetitionLevelEncoding}, {leaf.optional, h.DefinitionLevelEncoding}} {
		if !level.present {
			continue
		}
		if level.encoding != format.RLE {
			return 0, fmt.Errorf("its levels are encoded as %s, which the platform cannot read", level.encoding)
		}
		if len(plain)-at < uint32Bytes {
			return 0, errPage
		}
		n := int64(binary.LittleEndian.Uint32(plain[at:]))
		at += uint32Bytes
		if n > int64(len(plain)-at) {
			return 0, errPage
		}
		at += int(n)
	}
	return at, nil
}

// widenV2 rewrites a data page whose levels are stored uncompressed ahead of
// its values.
func (p *page) widenV2(leaf leafColumn, codec format.CompressionCodec) error {
	h := &p.header.DataPageHeaderV2.V
	if byDictionary(h.Encoding) {
		return nil
	}
	rep, def := h.RepetitionLevelsByteLength, h.DefinitionLevelsByteLength
	if rep < 0 || def < 0 || int64(rep)+int64(def) > int64(min(len(p.body), int(p.header.UncompressedPageSize))) {
		return errPage
	}
	at := int(rep) + int(def)
	if compressed, said := h.IsCompressed.Get(); said && !compressed {
		codec = format.Uncompressed
	}
	plain, err := decompressPage(codec, p.body[at:], int(p.header.UncompressedPageSize)-at)
	if err != nil {
		return err
	}
	values, err := decodeUnsigned(h.Encoding, leaf.width, plain, int(h.NumValues))
	if err != nil {
		return err
	}
	h.Encoding = format.Plain
	return p.store(p.body[:at], widenValues(leaf.width, values), codec)
}

// store makes levels, uncompressed, and plain, compressed, the page's body.
func (p *page) store(levels, plain []byte, codec format.CompressionCodec) error {
	body, err := compressPage(codec, plain)
	if err != nil {
		return err
	}
	// A page widens to little over twice maxPageBytes, so neither bound is met.
	stored, opened := len(levels)+len(body), len(levels)+len(plain)
	if stored > math.MaxInt32 || opened > math.MaxInt32 {
		return errPage
	}
	p.body = slices.Concat(levels, body)
	p.header.CRC = 0
	p.header.UncompressedPageSize = int32(opened)
	p.header.CompressedPageSize = int32(stored)
	return nil
}

// widenValues rewrites little-endian unsigned integers of a width as the
// type they are widened to: an INT64, or a DECIMAL(20,0)'s big-endian bytes.
func widenValues(width int, values []byte) []byte {
	if width == uint32Bytes {
		out := make([]byte, 0, len(values))
		for ; len(values) > 0; values = values[uint32Bytes:] {
			out = binary.LittleEndian.AppendUint64(out, uint64(binary.LittleEndian.Uint32(values)))
		}
		return out
	}
	out := make([]byte, 0, len(values))
	for ; len(values) > 0; values = values[uint64Bytes:] {
		out = binary.BigEndian.AppendUint64(append(out, 0), binary.LittleEndian.Uint64(values))
	}
	return out
}

// decodeUnsigned is a page's integers laid out plainly: little-endian, one
// after another. count is how many the page's header says it holds at most.
func decodeUnsigned(enc format.Encoding, width int, data []byte, count int) ([]byte, error) {
	switch enc {
	case format.Plain, format.ByteStreamSplit:
		if len(data)%width != 0 {
			return nil, errPage
		}
		if enc == format.ByteStreamSplit {
			return joinStreams(width, data), nil
		}
		return data, nil
	case format.DeltaBinaryPacked:
		return decodeDelta(width, data, count)
	}
	return nil, fmt.Errorf("its values are encoded as %s, which the platform cannot read", enc)
}

// joinStreams undoes BYTE_STREAM_SPLIT, which stores the first byte of every
// value, then the second of each, and so on.
func joinStreams(width int, data []byte) []byte {
	out := make([]byte, len(data))
	n := len(data) / width
	for i, b := range data {
		out[(i%n)*width+i/n] = b
	}
	return out
}

// deltaHeaderInts is how many integers open DELTA_BINARY_PACKED data before
// its first value: the block size, the miniblocks in one, and the values.
const deltaHeaderInts = 3

// decodeDelta decodes DELTA_BINARY_PACKED integers. The encoding says how many
// values it holds, which the library allocates for before reading them, so
// that is held to the count in the page's header and to what a page may hold.
func decodeDelta(width int, data []byte, count int) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	rest := data
	var total uint64
	for range deltaHeaderInts {
		v, n := binary.Uvarint(rest)
		if n <= 0 {
			return nil, errPage
		}
		total, rest = v, rest[n:]
	}
	if total > uint64(max(count, 0)) || total > maxPageBytes/uint64(width) { // #nosec G115 -- neither is negative
		return nil, errPage
	}
	if width == uint32Bytes {
		return deltaUint32(data)
	}
	return deltaUint64(data)
}

func deltaUint32(data []byte) ([]byte, error) {
	values, err := new(delta.BinaryPackedEncoding).DecodeInt32(nil, data)
	if err != nil {
		return nil, errPage
	}
	return littleEndian(values)
}

func deltaUint64(data []byte) ([]byte, error) {
	values, err := new(delta.BinaryPackedEncoding).DecodeInt64(nil, data)
	if err != nil {
		return nil, errPage
	}
	return littleEndian(values)
}

// littleEndian lays integers out as their own bits, which are the unsigned
// values the signed ones stand for.
func littleEndian(values any) ([]byte, error) {
	out, err := binary.Append(nil, binary.LittleEndian, values)
	if err != nil {
		return nil, fmt.Errorf("laying out its values: %w", err)
	}
	return out, nil
}

// decompressPage reads a page body that is size bytes decompressed. No more than
// that is ever allocated: the library's own codecs grow to whatever the bytes
// expand to, which a small page can make any size.
func decompressPage(codec format.CompressionCodec, body []byte, size int) ([]byte, error) {
	if codec == format.Uncompressed {
		if len(body) != size {
			return nil, errPage
		}
		return body, nil
	}
	read, ok := decompressors[codec]
	if !ok {
		return nil, fmt.Errorf("its pages are compressed as %s, which the platform cannot read", codec)
	}
	if size == 0 {
		return nil, nil
	}
	return read(body, size)
}

// decompressors reads each compression a Parquet writer uses.
var decompressors = map[format.CompressionCodec]func(body []byte, size int) ([]byte, error){
	format.Snappy: decompressSnappy,
	format.Gzip:   decompressGzip,
	format.Brotli: decompressBrotli,
	format.Zstd:   decompressZstd,
	format.Lz4Raw: decompressLZ4,
}

// decompressSnappy reads a Snappy block, which begins with the length it
// expands to.
func decompressSnappy(body []byte, size int) ([]byte, error) {
	if n, read := binary.Uvarint(body); read <= 0 || n != uint64(size) { // #nosec G115 -- size is not negative
		return nil, errPage
	}
	out, err := parquet.Snappy.Decode(nil, body)
	if err != nil {
		return nil, errPage
	}
	return out, nil
}

func decompressGzip(body []byte, size int) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, errPage
	}
	return readExactly(r, size)
}

func decompressBrotli(body []byte, size int) ([]byte, error) {
	return readExactly(brotli.NewReader(bytes.NewReader(body)), size)
}

func decompressZstd(body []byte, size int) ([]byte, error) {
	r, err := zstd.NewReader(bytes.NewReader(body), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(maxPageBytes))
	if err != nil {
		return nil, errPage
	}
	defer r.Close()
	return readExactly(r, size)
}

func decompressLZ4(body []byte, size int) ([]byte, error) {
	out := make([]byte, size)
	if n, err := lz4.UncompressBlock(body, out); err != nil || n != size {
		return nil, errPage
	}
	return out, nil
}

// readExactly reads the size bytes r holds, and refuses one that holds more
// or fewer.
func readExactly(r io.Reader, size int) ([]byte, error) {
	out := make([]byte, size)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, errPage
	}
	if _, err := io.ReadFull(r, make([]byte, 1)); !errors.Is(err, io.EOF) {
		return nil, errPage
	}
	return out, nil
}
