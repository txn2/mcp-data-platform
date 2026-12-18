package fileread

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/tableparquet"
)

// A CSV over the bound a registration reads whole, a gzipped one, or one whose
// columns the caller typed is streamed into a Parquet file written beside it,
// and the table reads that file (#3147). Nothing holds the file: the object
// is read a block at a time, rows are written a row group at a time, and the
// Parquet file is uploaded as it is written. A Parquet file storing unsigned
// 32- or 64-bit integers is copied the same way, with those widened (#3173).

// Store reads a file by range and writes and removes the Parquet file a
// conversion makes. The shared S3 adapter satisfies it.
type Store interface {
	tablecsv.RangeGetter
	PutObjectStream(ctx context.Context, bucket, key string, body io.Reader, contentType string) (int64, error)
	DeleteObject(ctx context.Context, bucket, key string) error
}

// convertedDir holds, under a version's own directory, one directory per
// registration converted from it, so a table reads its file alone. Trino does
// not read a subdirectory of a CSV table's location, and the underscore keeps
// it apart from anything a person names.
const convertedDir = "_tables/"

// KeyFor is where a registration over the version at headKey converts it to.
func KeyFor(headKey, regID string) string {
	dir := ""
	if i := strings.LastIndex(headKey, pathSep); i >= 0 {
		dir = headKey[:i+1]
	}
	return dir + convertedDir + regID + "/data.parquet"
}

// IsConvertedLocation reports whether a location is a converted file's
// directory under a version's directory, rather than that directory.
func IsConvertedLocation(location, versionLocation string) bool {
	rest, ok := strings.CutPrefix(location, versionLocation+convertedDir)
	return ok && rest != "" && !strings.Contains(strings.TrimSuffix(rest, pathSep), pathSep)
}

// pathSep separates the folders of an object key.
const pathSep = "/"

// ConvertRequest is one conversion of a stored file: the one at HeadKey in
// Bucket, of Format, written as Parquet at Key. A CSV is read as Shape says,
// at most MaxBytes of it after decompression; of a Parquet file, MaxBytes
// bounds both the file and what its unsigned columns hold. Progress, when
// given, is told how many of the stored bytes have been read of their total as
// the conversion reads them.
type ConvertRequest struct {
	Bucket, HeadKey, Key string
	Format               string
	MaxBytes             int64
	Shape                Shape
	Progress             func(read, total int64)
}

// ConvertObject converts the file req names to a Parquet file at req.Key. A
// failure leaves no file behind. What the file or the request did wrong is a
// *RefusalError.
func ConvertObject(ctx context.Context, store Store, req ConvertRequest) (*Converted, error) {
	convert := convertCSV
	if req.Format == FormatParquet {
		convert = widenParquet
	}
	conv, err := convert(ctx, store, req, func(body io.Reader) error {
		_, err := store.PutObjectStream(ctx, req.Bucket, req.Key, body, tableparquet.ContentType)
		return err //nolint:wrapcheck // named by the caller
	})
	if err != nil {
		_ = store.DeleteObject(context.WithoutCancel(ctx), req.Bucket, req.Key)
		return nil, streamError(err)
	}
	return conv, nil
}

// convertCSV converts a CSV. A file named .gz is read as gzip, and bytes that
// are not are refused.
func convertCSV(ctx context.Context, store Store, req ConvertRequest, put func(io.Reader) error) (*Converted, error) {
	stream, err := open(ctx, store, req.Bucket, req.HeadKey, req.MaxBytes)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	var in io.Reader = stream
	if req.Progress != nil {
		in = &reporting{stream: stream, progress: req.Progress}
	}
	return Convert(in, req.Shape, put)
}

// widenParquet copies a Parquet file with its unsigned integers stored as the
// types its columns declare.
func widenParquet(ctx context.Context, store Store, req ConvertRequest, put func(io.Reader) error) (*Converted, error) {
	ra := &rangeReader{ctx: ctx, objects: store, bucket: req.Bucket, key: req.HeadKey}
	size, err := ra.size()
	if err != nil {
		return nil, &ReadError{Err: err}
	}
	if size < 0 {
		return nil, &ReadError{Err: errors.New("the store did not say how large the file is")}
	}
	if req.MaxBytes > 0 && size > req.MaxBytes {
		return nil, TooLargeParquet(req.MaxBytes)
	}
	if req.Progress != nil {
		var read int64
		ra.read = func(n int64) {
			read += n
			req.Progress(min(read, size), size)
		}
	}
	var done *tableparquet.Widened
	out := &sink{}
	err = streamTo(put, func(w io.Writer) (err error) {
		out.w = w
		done, err = tableparquet.Widen(ra, size, out, req.MaxBytes)
		return err //nolint:wrapcheck // named below
	})
	var tooLarge *tableparquet.TooLargeError
	switch {
	case err == nil:
		return &Converted{Columns: declaredColumns(done.Columns, done.Unsigned), Rows: done.Rows}, nil
	case out.err != nil:
		return nil, out.err
	case done != nil:
		return nil, err
	case errors.As(err, &tooLarge):
		return nil, TooLargeParquet(tooLarge.Limit)
	}
	return nil, parquetError(ra, err)
}

// sink is a writer that keeps why a write to it failed, which tells an upload
// that stopped from a file that was refused.
type sink struct {
	w   io.Writer
	err error
}

// Write writes b.
func (s *sink) Write(b []byte) (int, error) {
	n, err := s.w.Write(b)
	s.err = err
	return n, err //nolint:wrapcheck // kept on s.err and named by the caller
}

// TooLargeParquet is the refusal of a Parquet file whose unsigned integers
// take more to convert than a conversion reads.
func TooLargeParquet(limit int64) error {
	return refusef("the file stores unsigned integers, so a table over it reads a converted copy, and it is more "+
		"than the %d MB a conversion reads (resources.managed.max_upload_bytes); store them as signed integers, "+
		"split the file, or ask an administrator to raise the limit", limit>>20)
}

// Head reads the first record of the CSV at headKey, without reading the rest:
// what a conversion will declare its columns from, read before it runs so a
// file it would refuse at its first line is refused at once.
func Head(ctx context.Context, store tablecsv.RangeGetter, bucket, headKey string) ([]string, error) {
	stream, err := open(ctx, store, bucket, headKey, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	reader := csv.NewReader(stream)
	reader.FieldsPerRecord = -1
	record, err := reader.Read()
	if errors.Is(err, io.EOF) {
		return nil, tablecsv.ErrEmptyHeader
	}
	if err != nil {
		return nil, readError(err)
	}
	return record, nil
}

// open opens the CSV at headKey for reading, as gzip when its name says so.
func open(ctx context.Context, store tablecsv.RangeGetter, bucket, headKey string, maxBytes int64) (*tablecsv.Stream, error) {
	opts := tablecsv.StreamOptions{MaxBytes: maxBytes}
	if tablecsv.IsGzipName(headKey) {
		gz := true
		opts.Gzip = &gz
	}
	stream, err := tablecsv.OpenStream(ctx, store, bucket, headKey, opts)
	if err != nil {
		return nil, streamError(err)
	}
	return stream, nil
}

// Remove deletes a converted file from the bucket location names, best-effort:
// a file left behind is in a directory no table reads, and is logged.
func Remove(ctx context.Context, store Store, location, key string) {
	bucket, _, _ := strings.Cut(strings.TrimPrefix(location, "s3://"), pathSep)
	if err := store.DeleteObject(ctx, bucket, key); err != nil {
		slog.WarnContext(ctx, "table registration: a converted file could not be removed",
			"key", logsan.SanitizeForLog(key), "error", logsan.SanitizeForLog(err.Error()))
	}
}

// reporting is a stream that tells progress how far through the file it is.
type reporting struct {
	stream   *tablecsv.Stream
	progress func(read, total int64)
}

func (r *reporting) Read(p []byte) (int, error) {
	n, err := r.stream.Read(p)
	r.progress(r.stream.Consumed(), r.stream.Size)
	return n, err //nolint:wrapcheck // the stream's own error, read by Convert
}

// TooLarge is the refusal of a file holding more CSV than a conversion reads.
func TooLarge(limit int64) error {
	return refusef("the file holds more than the %d MB of CSV a conversion reads "+
		"(resources.managed.max_upload_bytes); split it, or ask an administrator to raise the limit", limit>>20)
}

// streamError names the bound and compression the file does not have.
func streamError(err error) error {
	var tooLarge *tablecsv.TooLargeError
	switch {
	case errors.As(err, &tooLarge):
		return TooLarge(tooLarge.Limit)
	case errors.Is(err, tablecsv.ErrNotGzip):
		return refusef("the file is named as gzip-compressed but its bytes are not gzip")
	}
	return err
}
