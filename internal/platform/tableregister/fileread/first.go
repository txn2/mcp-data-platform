package fileread

import (
	"context"
	"encoding/csv"
	"errors"
	"io"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/tableparquet"
	"github.com/txn2/mcp-data-platform/internal/tabletype"
)

// checkedRows is how many rows CheckValues reads. A value further down is
// found by the conversion itself.
const checkedRows = 10_000

// FirstRecords reads the first n records of the CSV at headKey, fewer when the
// file holds fewer (#3430). What it can read before a line that is no CSV is
// answered with the refusal that names the line.
func FirstRecords(ctx context.Context, store tablecsv.RangeGetter, bucket, headKey string, n int) ([][]string, error) {
	out := make([][]string, 0, n)
	err := eachRecord(ctx, store, bucket, headKey, func(record []string) (more bool, err error) {
		out = append(out, record)
		return len(out) < n, nil
	})
	return out, err
}

// CheckValues reads the first rows of the CSV at headKey as shape says and
// refuses the first value that does not fit the type of its column, so that a
// type nobody can read the file by is refused before anything is made (#3432).
func CheckValues(ctx context.Context, store tablecsv.RangeGetter, bucket, headKey string, shape Shape) error {
	var check valueCheck
	return eachRecord(ctx, store, bucket, headKey, func(record []string) (bool, error) {
		check.line++
		if check.line == 1 {
			if err := check.declare(shape, record); err != nil || !shape.Headerless {
				return true, err
			}
		}
		return check.row(record)
	})
}

// valueCheck writes rows to nowhere, for the refusal of a value that does not
// fit its column.
type valueCheck struct {
	w      *tableparquet.StreamWriter
	cols   []tabletype.Column
	values []any
	line   int
}

// declare takes the columns from shape and the first line.
func (c *valueCheck) declare(shape Shape, first []string) error {
	declared, err := Columns(shape, first)
	if err != nil {
		return err
	}
	if c.cols, err = schemaOf(declared); err != nil {
		return err
	}
	c.values = make([]any, len(c.cols))
	c.w, err = tableparquet.NewStreamWriter(io.Discard, c.cols)
	return asRefusal(err)
}

func (c *valueCheck) row(record []string) (more bool, err error) {
	if len(record) != len(c.cols) {
		// The conversion refuses it by name; nothing can be read from it here.
		return false, nil
	}
	if err := writeRecord(c.w, c.cols, record, c.values); err != nil {
		return false, readError(&rowError{line: c.line, err: err})
	}
	return c.line < checkedRows, nil
}

// asRefusal is a table the writer cannot declare, which is the caller's to
// change.
func asRefusal(err error) error {
	if err == nil {
		return nil
	}
	return refusef("%s", err.Error())
}

// eachRecord reads the CSV at headKey a record at a time until each has seen
// enough.
func eachRecord(
	ctx context.Context, store tablecsv.RangeGetter, bucket, headKey string, each func(record []string) (more bool, err error),
) error {
	stream, err := open(ctx, store, bucket, headKey, 0)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	reader := csv.NewReader(stream)
	reader.FieldsPerRecord = -1
	for more := true; more; {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return readError(err)
		}
		if more, err = each(record); err != nil {
			return err
		}
	}
	return nil
}
