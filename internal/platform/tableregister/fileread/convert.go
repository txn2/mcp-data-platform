package fileread

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/logsan"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/tableparquet"
	"github.com/txn2/mcp-data-platform/internal/tabletype"
)

// Converted is what one conversion wrote.
type Converted struct {
	Columns []tablecsv.Column
	Rows    int64
	Warning string
}

// Convert reads a CSV from in, as shape says, and writes it as a Parquet file
// to the writer put is handed, a row group at a time: nothing holds the whole
// file. put reads the file as it is written, the way an upload streams it.
// A line the CSV reader or a column's type refuses is a *RefusalError naming it;
// an error reading in or from put is returned as it came.
func Convert(in io.Reader, shape Shape, put func(io.Reader) error) (*Converted, error) {
	reader := csv.NewReader(in)
	reader.ReuseRecord = true
	first, err := reader.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, tablecsv.ErrEmptyHeader
		}
		return nil, readError(err)
	}
	out := &Converted{}
	if out.Columns, err = Columns(shape, first); err != nil {
		return nil, err
	}
	out.Warning = Warning(shape, first)
	reader.FieldsPerRecord = len(first)
	cols, err := schemaOf(out.Columns)
	if err != nil {
		return nil, err
	}

	if shape.Headerless {
		first = append([]string(nil), first...)
	} else {
		first = nil
	}
	err = streamTo(put, func(w io.Writer) (err error) {
		out.Rows, err = writeRows(reader, w, cols, first)
		return err
	})
	if err != nil {
		return nil, readError(err)
	}
	return out, nil
}

// streamTo hands put what write writes, as it is written. A write that failed
// is why, and otherwise put's own failure is; a put that stopped reading fails
// the write with the reason it stopped.
func streamTo(put func(io.Reader) error, write func(io.Writer) error) error {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := put(pr)
		_ = pr.CloseWithError(err)
		done <- err
	}()
	if err := write(pw); err != nil {
		_ = pw.CloseWithError(err)
		<-done
		return err
	}
	_ = pw.Close()
	return <-done
}

// readError names a line the CSV reader or a column's type refused; any other
// error is returned as it came.
func readError(err error) error {
	var parseErr *csv.ParseError
	var row *rowError
	switch {
	case errors.As(err, &parseErr):
		return refusef("line %d of the file could not be read as CSV: %s", parseErr.Line, parseErr.Err.Error())
	case errors.As(err, &row):
		out := &RefusalError{msg: row.Error(), Line: row.line}
		if value, ok := errors.AsType[*tableparquet.ValueError](err); ok {
			out.Column = value.Column
		}
		return out
	}
	return err
}

// schemaOf is the columns a converted file is written with.
func schemaOf(columns []tablecsv.Column) ([]tabletype.Column, error) {
	out := make([]tabletype.Column, 0, len(columns))
	for _, c := range columns {
		t, err := tabletype.Parse(c.Type)
		if err != nil {
			return nil, refusef("the column %q: %s", c.Name, err.Error())
		}
		out = append(out, tabletype.Column{Name: c.Name, Type: t})
	}
	if err := tableparquet.CheckNames(out); err != nil {
		return nil, refusef("%s", err.Error())
	}
	return out, nil
}

// rowError is a row the conversion could not write, by its line.
type rowError struct {
	line int
	err  error
}

func (e *rowError) Error() string { return fmt.Sprintf("line %d: %s", e.line, e.err.Error()) }
func (e *rowError) Unwrap() error { return e.err }

// writeRows writes every row of the CSV to a Parquet file on out, the first
// record among them when it is given: a file with no header line.
func writeRows(reader *csv.Reader, out io.Writer, cols []tabletype.Column, first []string) (int64, error) {
	w, err := tableparquet.NewStreamWriter(out, cols)
	if err != nil {
		return 0, err
	}
	values := make([]any, len(cols))
	line := 1
	if first != nil {
		if err := writeRecord(w, cols, first, values); err != nil {
			return 0, &rowError{line: 1, err: err}
		}
	}
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err //nolint:wrapcheck // a csv.ParseError names its own line
		}
		line++
		if err := writeRecord(w, cols, record, values); err != nil {
			return 0, &rowError{line: line, err: err}
		}
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	return w.Rows(), nil
}

// writeRecord writes one record, each value read as its column's type.
func writeRecord(w *tableparquet.StreamWriter, cols []tabletype.Column, record []string, values []any) error {
	for i, c := range cols {
		v, err := csvValue(c.Type, record[i])
		if err != nil {
			return &tableparquet.ValueError{Column: c.Name, Err: err}
		}
		values[i] = v
	}
	return w.WriteRow(values)
}

// csvValue reads one CSV field as a value of its column's type. A VARCHAR
// keeps an empty field as the empty string, as a CSV table reads it; any other
// type reads an empty field as null.
func csvValue(t tabletype.Type, field string) (any, error) {
	if !utf8.ValidString(field) {
		return nil, errors.New("the value is not UTF-8 text")
	}
	if t.Kind == tabletype.Varchar {
		return field, nil
	}
	field = strings.TrimSpace(field)
	if field == "" {
		return nil, nil //nolint:nilnil // an empty typed field is SQL NULL, a value and not an error
	}
	switch t.Kind {
	case tabletype.Boolean:
		b, err := strconv.ParseBool(field)
		if err != nil {
			return nil, fmt.Errorf("the value %q is not true or false", quotedValue(field))
		}
		return b, nil
	case tabletype.Timestamp:
		return csvTimestamp(field)
	}
	return field, nil
}

// csvTimestampLayouts are the timestamps a CSV field is read as.
var csvTimestampLayouts = []string{
	"2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999", time.RFC3339Nano, "2006-01-02",
}

func csvTimestamp(field string) (any, error) {
	for _, layout := range csvTimestampLayouts {
		if t, err := time.Parse(layout, field); err == nil {
			return t, nil
		}
	}
	return nil, fmt.Errorf("the value %q is not a timestamp (2006-01-02 15:04:05)", quotedValue(field))
}

// valueExcerpt bounds how much of a field a refusal repeats. A refusal is
// stored on the registration, logged and audited, and a CSV field has no
// length limit, so the field is cut rather than carried whole.
const valueExcerpt = 40

// quotedValue is as much of a field as a refusal repeats.
func quotedValue(field string) string { return logsan.Excerpt(field, valueExcerpt) }
