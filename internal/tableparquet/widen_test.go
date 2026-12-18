package tableparquet

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/klauspost/compress/zstd"
	"github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/compress"
	"github.com/parquet-go/parquet-go/encoding/thrift"
	"github.com/parquet-go/parquet-go/format"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// download is a row of the file #3173 was reported over, with an unsigned
// 64-bit column beside its 32-bit one.
type download struct {
	Package string  `parquet:"package"`
	Day     int32   `parquet:"day,date"`
	Count   *uint32 `parquet:"count,optional"`
	Total   uint64  `parquet:"total"`
}

// downloads is n rows whose values reach both ends of each unsigned type, with
// a null in every fifth count.
func downloads(n int) []download {
	rows := make([]download, n)
	for i := range rows {
		rows[i] = download{Package: fmt.Sprintf("pkg-%d", i%7), Day: int32(20000 + i%30), Count: new(math.MaxUint32 - uint32(i)), Total: math.MaxUint64 - uint64(i)}
		if i%5 == 4 {
			rows[i].Count = nil
		}
	}
	return rows
}

func written[T any](t *testing.T, rows []T, opts ...parquet.WriterOption) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := parquet.NewGenericWriter[T](&buf, opts...)
	_, err := w.Write(rows)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func widened(t *testing.T, file []byte) ([]byte, *Widened) {
	t.Helper()
	var out bytes.Buffer
	done, err := Widen(bytes.NewReader(file), int64(len(file)), &out, 0)
	require.NoError(t, err)
	return out.Bytes(), done
}

// rowsOf reads every row of a file, its values as their leaf values.
func rowsOf(t *testing.T, file []byte) []parquet.Row {
	t.Helper()
	f, err := parquet.OpenFile(bytes.NewReader(file), int64(len(file)))
	require.NoError(t, err)
	var out []parquet.Row
	for _, rg := range f.RowGroups() {
		rows := rg.Rows()
		buf := make([]parquet.Row, 64)
		for {
			n, err := rows.ReadRows(buf)
			for _, r := range buf[:n] {
				out = append(out, r.Clone())
			}
			if errors.Is(err, io.EOF) {
				break
			}
			require.NoError(t, err)
		}
		require.NoError(t, rows.Close())
	}
	return out
}

// uint20 reads a DECIMAL(20,0)'s bytes as the unsigned integer it holds.
func uint20(t *testing.T, b []byte) uint64 {
	t.Helper()
	require.Len(t, b, widenedUint64Bytes)
	require.Zero(t, b[0], "an unsigned value is never negative")
	return binary.BigEndian.Uint64(b[1:])
}

func requireDownloads(t *testing.T, want []download, file []byte) {
	t.Helper()
	got := rowsOf(t, file)
	require.Len(t, got, len(want))
	for i, w := range want {
		require.Equal(t, w.Package, string(got[i][0].ByteArray()))
		require.Equal(t, w.Day, got[i][1].Int32())
		if w.Count == nil {
			require.True(t, got[i][2].IsNull(), "row %d keeps its null", i)
		} else {
			require.Equal(t, int64(*w.Count), got[i][2].Int64())
		}
		require.Equal(t, w.Total, uint20(t, got[i][3].ByteArray()))
	}
}

// TestColumns_DeclaresUnsignedIntegersAsTheTypesTheyAreWidenedTo: the columns
// a table over the copy declares, and which of them the file stores unsigned.
func TestColumns_DeclaresUnsignedIntegersAsTheTypesTheyAreWidenedTo(t *testing.T) {
	file := fileOf(
		t, "id", parquet.Optional(parquet.Int(64)), "Count", parquet.Optional(parquet.Uint(32)), "u8", parquet.Uint(8),
		"stats", parquet.Optional(group("sizes", parquet.Optional(parquet.List(parquet.Optional(parquet.Uint(64)))), "n", parquet.Uint(32))),
	)
	cols, unsigned, err := Columns(bytes.NewReader(file), int64(len(file)))
	require.NoError(t, err)
	assert.Equal(t, []string{
		"id BIGINT", "count BIGINT", "u8 SMALLINT", `stats ROW("sizes" ARRAY(DECIMAL(20,0)), "n" BIGINT)`,
	}, declared(cols))
	assert.Equal(t, []Unsigned{
		{Column: "count", StoredAs: "UINT32"},
		{Column: "stats", StoredAs: "UINT64 in stats.sizes.list.element, UINT32 in stats.n"},
	}, unsigned)

	out, done := widened(t, file)
	assert.Equal(t, declared(cols), declared(done.Columns))
	again, none, err := Columns(bytes.NewReader(out), int64(len(out)))
	require.NoError(t, err)
	assert.Equal(t, declared(cols), declared(again), "the copy declares what was said of the file")
	assert.Empty(t, none, "and stores nothing unsigned")
}

// TestWiden_KeepsEveryValue: every compression, page version and encoding a
// writer stores an unsigned integer in reads back exactly, beside columns
// copied as they were.
func TestWiden_KeepsEveryValue(t *testing.T) {
	rows := downloads(5000)
	for name, codec := range map[string]compress.Codec{
		"uncompressed": &parquet.Uncompressed, "snappy": &parquet.Snappy, "gzip": &parquet.Gzip,
		"brotli": &parquet.Brotli, "zstd": &parquet.Zstd, "lz4": &parquet.Lz4Raw,
	} {
		for _, version := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s v%d", name, version), func(t *testing.T) {
				file := written(t, rows, parquet.Compression(codec), parquet.DataPageVersion(version),
					parquet.PageBufferSize(4096), parquet.MaxRowsPerRowGroup(2000))
				out, done := widened(t, file)
				assert.EqualValues(t, len(rows), done.Rows)
				requireDownloads(t, rows, out)
			})
		}
	}
}

func TestWiden_ReadsEveryEncoding(t *testing.T) {
	type dict struct {
		A uint32 `parquet:"a,dict"`
		B uint64 `parquet:"b,dict"`
	}
	type deltas struct {
		A uint32 `parquet:"a,delta"`
		B uint64 `parquet:"b,delta"`
	}
	type split struct {
		A uint32 `parquet:"a"`
		B uint64 `parquet:"b"`
	}
	splitSchema := parquet.NewSchema("t", parquet.Group{
		"a": parquet.Encoded(parquet.Uint(32), &parquet.ByteStreamSplit), "b": parquet.Encoded(parquet.Uint(64), &parquet.ByteStreamSplit),
	})
	const n = 3000
	a := func(i int) uint32 { return math.MaxUint32 - uint32(i%50) } //nolint:gosec // i is small and not negative
	b := func(i int) uint64 { return math.MaxUint64 - uint64(i%50) } //nolint:gosec // i is small and not negative
	files := map[string][]byte{}
	ds, es, ss := make([]dict, n), make([]deltas, n), make([]split, n)
	for i := range n {
		ds[i], es[i], ss[i] = dict{a(i), b(i)}, deltas{a(i), b(i)}, split{a(i), b(i)}
	}
	for _, version := range []int{1, 2} {
		v := parquet.DataPageVersion(version)
		files[fmt.Sprintf("dictionary v%d", version)] = written(t, ds, v, parquet.Compression(&parquet.Snappy))
		files[fmt.Sprintf("delta v%d", version)] = written(t, es, v)
		files[fmt.Sprintf("byte stream split v%d", version)] = written(t, ss, v, splitSchema)
	}
	for name, file := range files {
		t.Run(name, func(t *testing.T) {
			out, _ := widened(t, file)
			got := rowsOf(t, out)
			require.Len(t, got, n)
			for i, r := range got {
				require.Equal(t, int64(a(i)), r[0].Int64())
				require.Equal(t, b(i), uint20(t, r[1].ByteArray()))
			}
		})
	}
}

// TestWiden_KeepsNullsAndLists: an unsigned integer inside a list, a map or a
// group is widened where it is, its nulls and lengths kept.
func TestWiden_KeepsNullsAndLists(t *testing.T) {
	type nested struct {
		Sizes []uint64          `parquet:"sizes,list"`
		ByID  map[uint32]string `parquet:"by_id"`
		Stats *struct {
			N *uint32 `parquet:"n,optional"`
		} `parquet:"stats,optional"`
	}
	in := []nested{
		{Sizes: []uint64{1, math.MaxUint64}, ByID: map[uint32]string{math.MaxUint32: "a"}},
		{Stats: &struct {
			N *uint32 `parquet:"n,optional"`
		}{N: new(uint32(math.MaxUint32))}},
		{Stats: &struct {
			N *uint32 `parquet:"n,optional"`
		}{}, Sizes: []uint64{7}},
	}
	for _, version := range []int{1, 2} {
		file := written(t, in, parquet.DataPageVersion(version))
		out, _ := widened(t, file)
		before, after := rowsOf(t, file), rowsOf(t, out)
		require.Len(t, after, len(before))
		for i := range before {
			require.Len(t, after[i], len(before[i]))
			for j, was := range before[i] {
				now := after[i][j]
				assert.Equal(t, [3]int{was.Column(), was.RepetitionLevel(), was.DefinitionLevel()},
					[3]int{now.Column(), now.RepetitionLevel(), now.DefinitionLevel()})
				assert.Equal(t, was.IsNull(), now.IsNull())
			}
		}
		assert.Equal(t, uint64(math.MaxUint64), uint20(t, after[0][1].ByteArray()))
	}
}

// footerIn decodes the footer of a file as this package reads it.
func footerIn(t *testing.T, file []byte) fileFooter {
	t.Helper()
	r := bytes.NewReader(file)
	n, err := checkMagic(r, int64(len(file)))
	require.NoError(t, err)
	var md fileFooter
	require.NoError(t, readFooter(r, int64(len(file)), n, &md))
	return md
}

// withFooter is a file with its footer changed.
func withFooter(t *testing.T, file []byte, change func(*fileFooter)) []byte {
	t.Helper()
	md := footerIn(t, file)
	n, err := checkMagic(bytes.NewReader(file), int64(len(file)))
	require.NoError(t, err)
	change(&md)
	b, err := thrift.Marshal(new(thrift.CompactProtocol), &md)
	require.NoError(t, err)
	out := append([]byte(nil), file[:int64(len(file))-n-int64(trailerBytes)]...)
	out = append(out, b...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(b))) //nolint:gosec // a small footer
	return append(out, Magic...)
}

// TestWiden_SaysNothingTheCopyDoesNotHold: a copy's footer drops the bounds of
// a widened column and Arrow's schema, keeps its null count, and never says a
// column holds no nulls when the file did not: a reader would skip it.
func TestWiden_SaysNothingTheCopyDoesNotHold(t *testing.T) {
	file := written(t, downloads(100), parquet.KeyValueMetadata(arrowSchema, "unsigned"), parquet.KeyValueMetadata("owner", "acme"))
	out, _ := widened(t, withFooter(t, file, func(md *fileFooter) {
		md.RowGroups[0].Columns[0].MetaData.Statistics = thrift.Null[chunkStatistics]{}
	}))
	md := footerIn(t, out)
	assert.Equal(t, thrift.Slice[format.KeyValue]{{Key: "owner", Value: "acme"}}, md.KeyValueMetadata)
	cols := md.RowGroups[0].Columns
	assert.False(t, cols[0].MetaData.Statistics.Valid, "a file with no statistics for a column has none in the copy")
	assert.NotEmpty(t, cols[1].MetaData.Statistics.V.MinValue, "a column copied as it is keeps its bounds")
	count := cols[2].MetaData.Statistics.V
	assert.Equal(t, chunkStatistics{NullCount: thrift.New[int64](20)}, count)
}

// TestWiden_RefusesAFileThatLies: a footer or a page that claims what the file
// does not hold is refused, with nothing allocated for the claim.
func TestWiden_RefusesAFileThatLies(t *testing.T) {
	file := written(t, downloads(100), parquet.DataPageVersion(1), parquet.Compression(&parquet.Snappy))
	count := func(md *fileFooter) *columnMeta { return &md.RowGroups[0].Columns[2].MetaData }
	for name, tt := range map[string]struct {
		change func(*fileFooter)
		want   string
	}{
		"a column past the end":    {func(md *fileFooter) { count(md).TotalCompressedSize = math.MaxInt64 }, "outside the file"},
		"a column before it":       {func(md *fileFooter) { count(md).DataPageOffset = -1 }, "outside the file"},
		"a negative size":          {func(md *fileFooter) { count(md).TotalCompressedSize = -5 }, "outside the file"},
		"a column cut short":       {func(md *fileFooter) { count(md).TotalCompressedSize = 30 }, "Parquet file"},
		"values and no pages":      {func(md *fileFooter) { count(md).TotalCompressedSize = 0 }, "ends inside"},
		"a column in another file": {func(md *fileFooter) { md.RowGroups[0].Columns[0].FilePath = "other" }, "in another file"},
		"a missing column":         {func(md *fileFooter) { md.RowGroups[0].Columns = md.RowGroups[0].Columns[:2] }, "holds 2 columns"},
		"a compression not read":   {func(md *fileFooter) { count(md).Codec = format.LZO }, "compressed as LZO"},
		"the wrong compression":    {func(md *fileFooter) { count(md).Codec = format.Zstd }, "does not hold what its header says"},
		"the same bytes many times": {func(md *fileFooter) {
			for range 100 {
				md.RowGroups = append(md.RowGroups, md.RowGroups[0])
			}
		}, "outside the file"},
		"encrypted columns": {func(md *fileFooter) {
			md.EncryptionAlgorithm = format.EncryptionAlgorithm{Value: &format.AesGcmV1{}}
		}, "encrypted"},
	} {
		t.Run(name, func(t *testing.T) {
			bad := withFooter(t, file, tt.change)
			_, err := Widen(bytes.NewReader(bad), int64(len(bad)), io.Discard, 0)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
	_, err := Widen(strings.NewReader("id,name\n1,a\n"), 12, io.Discard, 0)
	assert.ErrorIs(t, err, ErrNotParquet)
}

// TestWiden_AColumnWithNoValues: a row group's column with no pages is placed
// as the type it is widened to.
func TestWiden_AColumnWithNoValues(t *testing.T) {
	file := withFooter(t, written(t, downloads(100)), func(md *fileFooter) {
		for _, i := range []int{2, 3} {
			m := &md.RowGroups[0].Columns[i].MetaData
			m.TotalCompressedSize, m.NumValues = 0, 0
		}
	})
	out, _ := widened(t, file)
	cols := footerIn(t, out).RowGroups[0].Columns
	assert.Equal(t, format.Int64, cols[2].MetaData.Type)
	assert.Equal(t, format.FixedLenByteArray, cols[3].MetaData.Type)
	assert.False(t, cols[3].MetaData.Statistics.Valid)
}

// pageOf is a data page of one unsigned column with no levels.
func pageOf(enc format.Encoding, body []byte, size int) *page {
	p := &page{body: body}
	p.header.Type = format.DataPage
	p.header.UncompressedPageSize, p.header.CompressedPageSize = int32(size), int32(len(body)) //nolint:gosec // small test pages
	p.header.DataPageHeader = thrift.New(dataPageHeader{NumValues: 4, Encoding: enc})
	return p
}

// TestPage_RefusesWhatItsHeaderDoesNotSay: a page that expands past its header,
// or an encoding that counts more values than the page, is refused before it
// is expanded.
func TestPage_RefusesWhatItsHeaderDoesNotSay(t *testing.T) {
	enc, err := zstd.NewWriter(nil)
	require.NoError(t, err)
	bomb := enc.EncodeAll(make([]byte, 8<<20), nil)
	require.Less(t, len(bomb), 4096)
	gz, err := parquet.Gzip.Encode(nil, make([]byte, 1<<20))
	require.NoError(t, err)
	// 128-value blocks of 4 miniblocks, and two billion values.
	counts := binary.AppendUvarint([]byte{0x80, 0x01, 4}, 2_000_000_000)

	plain := leafColumn{width: uint32Bytes}
	for name, tt := range map[string]struct {
		p     *page
		codec format.CompressionCodec
		leaf  leafColumn
		want  string
	}{
		"zstd expanding past its size":    {pageOf(format.Plain, bomb, 16), format.Zstd, plain, errPage.Error()},
		"gzip expanding past its size":    {pageOf(format.Plain, gz, 16), format.Gzip, plain, errPage.Error()},
		"snappy claiming another size":    {pageOf(format.Plain, []byte{0xff, 0xff, 0x03}, 16), format.Snappy, plain, errPage.Error()},
		"snappy that is not":              {pageOf(format.Plain, []byte{16, 1, 2}, 16), format.Snappy, plain, errPage.Error()},
		"gzip that is not":                {pageOf(format.Plain, []byte("plain"), 16), format.Gzip, plain, errPage.Error()},
		"lz4 that is not":                 {pageOf(format.Plain, []byte{0xff, 0xff}, 16), format.Lz4Raw, plain, errPage.Error()},
		"brotli that is not":              {pageOf(format.Plain, []byte{0xff, 0xff}, 16), format.Brotli, plain, errPage.Error()},
		"a size that is not its own":      {pageOf(format.Plain, make([]byte, 8), 16), format.Uncompressed, plain, errPage.Error()},
		"half a value":                    {pageOf(format.Plain, make([]byte, 7), 7), format.Uncompressed, plain, errPage.Error()},
		"deltas of two billion values":    {pageOf(format.DeltaBinaryPacked, counts, len(counts)), format.Uncompressed, plain, errPage.Error()},
		"deltas with no header":           {pageOf(format.DeltaBinaryPacked, []byte{0x80}, 1), format.Uncompressed, plain, errPage.Error()},
		"32-bit deltas cut short":         {pageOf(format.DeltaBinaryPacked, []byte{0x80, 1, 4, 3, 0}, 5), format.Uncompressed, plain, errPage.Error()},
		"64-bit deltas cut short":         {pageOf(format.DeltaBinaryPacked, []byte{0x80, 1, 4, 3, 0}, 5), format.Uncompressed, leafColumn{width: uint64Bytes}, errPage.Error()},
		"an encoding not read":            {pageOf(format.DeltaByteArray, make([]byte, 8), 8), format.Uncompressed, plain, "encoded as DELTA_BYTE_ARRAY"},
		"levels past the page":            {pageOf(format.Plain, []byte{9, 0, 0, 0, 1}, 5), format.Uncompressed, leafColumn{width: 4, optional: true}, "levels are encoded as"},
		"a page of no kind it says it is": {&page{header: pageHeader{Type: format.DataPageV2}}, format.Uncompressed, plain, errPage.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			err := tt.p.widen(tt.leaf, tt.codec)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}

	optional := leafColumn{width: uint32Bytes, optional: true}
	for name, body := range map[string][]byte{"past the page": {9, 0, 0, 0, 1}, "with no length": {1, 0}} {
		_, err := levelsEnd(body, optional, &dataPageHeader{DefinitionLevelEncoding: format.RLE})
		assert.ErrorIs(t, err, errPage, name)
	}
	v2 := &page{header: pageHeader{Type: format.DataPageV2, DataPageHeaderV2: thrift.New(dataPageHeaderV2{RepetitionLevelsByteLength: math.MaxInt32, DefinitionLevelsByteLength: math.MaxInt32})}}
	assert.ErrorIs(t, v2.widen(optional, format.Uncompressed), errPage)
	dict := &page{header: pageHeader{Type: format.DictionaryPage, DictionaryPageHeader: thrift.New(format.DictionaryPageHeader{Encoding: format.RLE})}}
	assert.ErrorContains(t, dict.widen(plain, format.Uncompressed), "dictionary is encoded as RLE")
	dict.header.DictionaryPageHeader = thrift.New(format.DictionaryPageHeader{Encoding: format.Plain})
	dict.body, dict.header.UncompressedPageSize = make([]byte, 7), 7
	require.ErrorIs(t, dict.widen(plain, format.Uncompressed), errPage, "a dictionary holding half a value")
	assert.ErrorIs(t, dict.widen(plain, format.Gzip), errPage, "a dictionary that is not gzip")
}

// TestWiden_Bounds: a page over the bound, and columns holding more than the
// bytes a copy may read, are refused from what their headers claim.
func TestWiden_Bounds(t *testing.T) {
	file := written(t, downloads(5000))
	_, err := Widen(bytes.NewReader(file), int64(len(file)), io.Discard, 1000)
	var tooLarge *TooLargeError
	require.ErrorAs(t, err, &tooLarge)
	assert.EqualValues(t, 1000, tooLarge.Limit)
	assert.Contains(t, err.Error(), "decompressed")

	w, m := &widener{}, &columnMeta{PathInSchema: thrift.Slice[string]{"count"}}
	assert.ErrorContains(t, w.checkPage(&pageHeader{UncompressedPageSize: maxPageBytes + 1}, m), "smaller pages")
	assert.ErrorContains(t, w.checkPage(&pageHeader{CompressedPageSize: -1}, m), "negative size")
}

// TestWiden_ReportsAReadOrAWriteThatFailed: neither is the file's fault, and
// each comes back as the error it was.
func TestWiden_ReportsAReadOrAWriteThatFailed(t *testing.T) {
	file := written(t, downloads(100))
	_, err := Widen(bytes.NewReader(file), int64(len(file)), failingWriter{}, 0)
	assert.ErrorContains(t, err, "disk full")

	gone := errors.New("connection reset")
	_, err = Widen(&failingAt{r: bytes.NewReader(file), after: 3, err: gone}, int64(len(file)), io.Discard, 0)
	assert.ErrorIs(t, err, gone)

	short := &failingAt{r: bytes.NewReader(file), after: 3, err: io.EOF}
	_, err = Widen(short, int64(len(file)), io.Discard, 0)
	assert.ErrorIs(t, err, ErrNotParquet)
}

// TestWiden_ReportsWhereItStopped: every read and every write a copy makes can
// be the one that fails, and each comes back as the error it was.
func TestWiden_ReportsWhereItStopped(t *testing.T) {
	file := written(t, downloads(100))
	gone := errors.New("connection reset")
	copied := false
	for after := 0; !copied; after++ {
		require.Less(t, after, 1000)
		_, err := Widen(&failingAt{r: bytes.NewReader(file), after: after, err: gone}, int64(len(file)), io.Discard, 0)
		copied = err == nil
		if !copied {
			require.ErrorIs(t, err, gone, "after %d reads", after)
		}
	}
	copied = false
	for after := 0; !copied; after++ {
		require.Less(t, after, 1000)
		_, err := Widen(bytes.NewReader(file), int64(len(file)), &fullAfter{n: after}, 0)
		copied = err == nil
		if !copied {
			require.ErrorContains(t, err, "disk full", "after %d writes", after)
		}
	}
}

// TestReadPage_RefusesBytesThatAreNoPage: what a footer points at as pages may
// be anything, and a read may fail part way through one.
func TestReadPage_RefusesBytesThatAreNoPage(t *testing.T) {
	w, m := &widener{}, &columnMeta{PathInSchema: thrift.Slice[string]{"count"}}
	_, err := w.readPage(bufio.NewReaderSize(bytes.NewReader(bytes.Repeat([]byte{0xff}, 64)), pageHeaderBytes), m)
	require.ErrorIs(t, err, ErrNotParquet)
	assert.ErrorContains(t, err, "no readable header")

	head, err := thrift.Marshal(new(thrift.CompactProtocol), &pageHeader{CompressedPageSize: 1 << 20, UncompressedPageSize: 1 << 20})
	require.NoError(t, err)
	body := io.MultiReader(bytes.NewReader(head), bytes.NewReader(make([]byte, 1<<18)))
	_, err = w.readPage(bufio.NewReaderSize(body, pageHeaderBytes), m)
	require.ErrorIs(t, err, ErrNotParquet)
	assert.ErrorContains(t, err, "ends inside")

	gone := errors.New("connection reset")
	body = io.MultiReader(bytes.NewReader(head), bytes.NewReader(make([]byte, 1<<18)), iotest.ErrReader(gone))
	_, err = w.readPage(bufio.NewReaderSize(body, pageHeaderBytes), m)
	assert.ErrorIs(t, err, gone)
}

// fullAfter takes n writes and fails the rest.
type fullAfter struct{ n int }

func (f *fullAfter) Write(b []byte) (int, error) {
	f.n--
	if f.n < 0 {
		return 0, errors.New("disk full")
	}
	return len(b), nil
}

// failingAt answers its first reads and fails the rest.
type failingAt struct {
	r     io.ReaderAt
	after int
	err   error
}

func (f *failingAt) ReadAt(p []byte, off int64) (int, error) {
	f.after--
	if f.after < 0 {
		return 0, f.err
	}
	return f.r.ReadAt(p, off) //nolint:wrapcheck // a test double
}

// FuzzWiden holds the copy to any bytes: it is written or refused, never a
// panic, and never larger than its bound allows.
func FuzzWiden(f *testing.F) {
	for _, version := range []int{1, 2} {
		var buf bytes.Buffer
		w := parquet.NewGenericWriter[download](&buf, parquet.DataPageVersion(version), parquet.Compression(&parquet.Snappy))
		if _, err := w.Write(downloads(20)); err != nil {
			f.Fatal(err)
		}
		if err := w.Close(); err != nil {
			f.Fatal(err)
		}
		f.Add(buf.Bytes())
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<16 {
			return
		}
		var out bytes.Buffer
		if _, err := Widen(bytes.NewReader(b), int64(len(b)), &out, 1<<20); err == nil && out.Len() > 4<<20 {
			t.Fatalf("%d bytes were copied to %d", len(b), out.Len())
		}
	})
}
