package fileread

import (
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tablejsonl"
	"github.com/txn2/mcp-data-platform/internal/tableparquet"
	"github.com/txn2/mcp-data-platform/internal/tabletype"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

const (
	// FormatCSV is Trino's Hive CSV reader: line-based, so a line break
	// inside a value cannot survive it, and a null reads as an empty string.
	FormatCSV = "csv"
	// FormatJSONLines is Trino's Hive JSON reader over one object per line,
	// which carries every string exactly and keeps a null a null.
	FormatJSONLines = "jsonl"
	// FormatParquet is Trino's Parquet reader. The file declares its own
	// columns and types in its footer, which is all a registration reads.
	FormatParquet = "parquet"
)

// ReadError is the store failing a read: the platform's failure, never the
// file's.
type ReadError struct{ Err error }

func (e *ReadError) Error() string { return e.Err.Error() }
func (e *ReadError) Unwrap() error { return e.Err }

// Objects is a store's whole and ranged reads.
type Objects interface {
	tablecsv.RangeGetter
	GetObject(ctx context.Context, bucket, key string) (body []byte, contentType string, err error)
}

// FormatOf reports the format a source is registered in, or "" when it is
// neither. The stored content type decides it; the key's extension is the
// fallback for a record written before detection, or one whose type was never
// set, or set only to something generic.
//
// One exception runs the other way. A JSON-lines file holding one record is
// one JSON object on one line, and detection names that application/json;
// under a .jsonl or .ndjson name it is the JSON-lines file its name says, and
// the day a scheduled export has one row is not the day its table stops
// registering (#1820).
func FormatOf(declared, key string) string {
	named := formatNamed(key)
	ct := strings.ToLower(strings.TrimSpace(declared))
	if base, _, found := strings.Cut(ct, ";"); found {
		ct = strings.TrimSpace(base)
	}
	switch {
	case genericType(ct):
		return named
	case strings.Contains(ct, "csv"):
		return FormatCSV
	case contenttype.Normalize(ct) == contenttype.NDJSON:
		return FormatJSONLines
	case contenttype.Normalize(ct) == contenttype.JSON && named == FormatJSONLines:
		return FormatJSONLines
	case contenttype.Normalize(ct) == contenttype.Parquet:
		return FormatParquet
	}
	return ""
}

// genericType reports a declared type that says nothing of the format, so the
// key's extension decides it.
func genericType(ct string) bool {
	return ct == "" || ct == contenttype.OctetStream || ct == "text/plain" || strings.Contains(ct, "gzip")
}

// formatNamed reports the format a key's extension names, or "" for none.
func formatNamed(key string) string {
	lower := strings.ToLower(key)
	switch {
	case strings.HasSuffix(lower, ".csv"), strings.HasSuffix(lower, ".csv.gz"):
		return FormatCSV
	case strings.HasSuffix(lower, ".jsonl"), strings.HasSuffix(lower, ".ndjson"):
		return FormatJSONLines
	case strings.HasSuffix(lower, ".parquet"):
		return FormatParquet
	}
	return ""
}

// BodyColumns is the columns a CSV or JSON-lines file read whole declares, a
// CSV's read as shape says, and the warning a CSV's first line that reads like
// a row earns.
func BodyColumns(format string, body []byte, shape Shape) ([]tablecsv.Column, string, error) {
	if format == FormatJSONLines {
		cols, err := JSONLinesColumns(body)
		return cols, "", err
	}
	record, err := FirstRecord(body)
	if err != nil {
		return nil, "", err
	}
	cols, err := Columns(shape, record)
	return cols, Warning(shape, record), err
}

// JSONLinesColumns reads the columns a JSON-lines file declares.
func JSONLinesColumns(body []byte) ([]tablecsv.Column, error) {
	columns, err := tablejsonl.Columns(body)
	if err != nil {
		return nil, refusef("%s", err.Error())
	}
	return columns, nil
}

// ParquetColumns reads the columns a Parquet file's footer declares, through
// ranged reads of the object rather than the whole of it (#1833). A read the
// store failed is the platform's failure; anything the footer says that no
// table can be declared over -- bytes that are not Parquet, a type nothing
// reads back exactly, two columns one apart by case -- is a refusal naming it.
//
// A column of unsigned 32- or 64-bit integers is declared as the type a
// conversion stores it as, with StoredAs naming what the file holds: a table
// is declared over the converted copy, never over the file (#3173).
func ParquetColumns(ctx context.Context, objects Objects, bucket, key string) (cols []tablecsv.Column, size int64, err error) {
	ra := &rangeReader{ctx: ctx, objects: objects, bucket: bucket, key: key}
	size, err = ra.size()
	if err != nil || size < 0 {
		// The probe cannot always answer: a store refuses a ranged read of an
		// empty object outright, and one that satisfies a range may report no
		// total, which arrives negative. Reading the object whole answers
		// both, and an empty one is refused by name below.
		body, _, getErr := objects.GetObject(ctx, bucket, key)
		if getErr != nil {
			return nil, 0, &ReadError{Err: cmp.Or(err, getErr)}
		}
		size = int64(len(body))
	}
	declared, unsigned, err := tableparquet.Columns(ra, size)
	if err != nil {
		return nil, 0, parquetError(ra, err)
	}
	return declaredColumns(declared, unsigned), size, nil
}

// parquetExcerpt bounds how much of a refusal's text is repeated: it names
// columns, and a file's footer gives a name of any length.
const parquetExcerpt = 400

// parquetError is why a Parquet file could not be read: the store's failure
// when a read of it failed, and otherwise a refusal of the file.
func parquetError(ra *rangeReader, err error) error {
	reason := logsan.Excerpt(err.Error(), parquetExcerpt)
	switch {
	case ra.err != nil:
		return &ReadError{Err: ra.err}
	case errors.Is(err, tableparquet.ErrNotParquet):
		return refusef("the file is named or typed as Parquet, but %s", reason)
	}
	return refusef("%s", reason)
}

// Unsigned reports columns whose Parquet file stores unsigned integers the
// query engine reads back wrongly, so a table over it reads a converted copy.
func Unsigned(cols []tablecsv.Column) bool {
	return slices.ContainsFunc(cols, func(c tablecsv.Column) bool { return c.StoredAs != "" })
}

// declaredColumns renders inferred columns as a registration records them.
func declaredColumns(cols []tabletype.Column, unsigned []tableparquet.Unsigned) []tablecsv.Column {
	stored := make(map[string]string, len(unsigned))
	for _, u := range unsigned {
		stored[u.Column] = u.StoredAs
	}
	out := make([]tablecsv.Column, 0, len(cols))
	for _, c := range cols {
		out = append(out, tablecsv.Column{Name: c.Name, Type: c.Type.SQL(), StoredAs: stored[c.Name]})
	}
	return out
}

// rangeReader is an io.ReaderAt over an object's ranged reads. The first
// failure the store returns is kept, so the caller can tell a read that failed
// from a file the footer parse refused.
type rangeReader struct {
	ctx     context.Context //nolint:containedctx // an io.ReaderAt carries no context of its own
	objects tablecsv.RangeGetter
	bucket  string
	key     string
	err     error
	// read, when given, is told how many more bytes each read returned.
	read func(n int64)
}

// sizeProbe is how much of the object the size is learned from: the magic the
// footer read asks for anyway.
const sizeProbe = 4

// Size learns an object's whole size from one small ranged read.
func Size(ctx context.Context, objects tablecsv.RangeGetter, bucket, key string) (int64, error) {
	_, size, err := objects.GetObjectRange(ctx, bucket, key, 0, sizeProbe)
	return size, err //nolint:wrapcheck // named by the caller
}

// size learns the object's whole size from one small ranged read.
func (r *rangeReader) size() (int64, error) {
	_, size, err := r.objects.GetObjectRange(r.ctx, r.bucket, r.key, 0, sizeProbe)
	return size, err //nolint:wrapcheck // named by the caller
}

// ReadAt reads len(p) bytes at off.
func (r *rangeReader) ReadAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	body, _, err := r.objects.GetObjectRange(r.ctx, r.bucket, r.key, off, int64(len(p)))
	if err != nil {
		if r.err == nil {
			r.err = err
		}
		return 0, err //nolint:wrapcheck // kept on r.err and named by the caller
	}
	n := copy(p, body)
	if r.read != nil {
		r.read(int64(n))
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
