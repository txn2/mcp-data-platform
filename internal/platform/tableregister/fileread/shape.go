// Package fileread is how a table registration reads the file it is built
// over: the format a file is read in, the columns a Parquet footer or a
// JSON-lines file declares, how a CSV is read (#3146) -- whether its first
// line names the columns, the columns a caller names for it, the warning a
// first line that reads like a row earns -- and the streamed conversion of a
// large, gzipped or typed CSV to Parquet (#3147). It knows nothing of
// registrations; tableregister decides when each applies.
package fileread

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/tabletype"
)

// MaxColumns caps how wide a registered table can be. A header longer than
// this is a file whose first line is data, not a header, far more often than
// it is a real table.
const MaxColumns = 512

// RefusalError is a file or a request a CSV cannot be read by: the caller's to
// change, never the platform's failure. Its text is what the caller reads.
type RefusalError struct {
	msg string
	// Line and Column say where in the file the value is that does not fit.
	Line   int
	Column string
}

func (e *RefusalError) Error() string { return e.msg }

func refusef(format string, args ...any) error {
	return &RefusalError{msg: fmt.Sprintf(format, args...)}
}

// Shape is how a registration reads a CSV: whether its first line is a row
// rather than a header, and the columns the caller named, in order. A typed
// column -- any type but VARCHAR -- is one only a converted table can hold,
// since Hive's CSV reader declares nothing else.
type Shape struct {
	Headerless bool
	Given      []tablecsv.Column
	// HeaderAsked says the caller set header at all. Only a caller who left
	// it out is warned that the first line looks like data: one who said
	// true has looked.
	HeaderAsked bool
}

// Typed reports whether a named column carries a type other than VARCHAR.
func (s Shape) Typed() bool {
	for _, c := range s.Given {
		if c.Type != tablecsv.ColumnType {
			return true
		}
	}
	return false
}

// ShapeOf is the shape a request asks for: header nil is left out, and
// columns are "name" or "name TYPE" specs.
func ShapeOf(header *bool, columns []string) (Shape, error) {
	given, err := ParseColumnSpecs(columns)
	if err != nil {
		return Shape{}, err
	}
	return Shape{Headerless: header != nil && !*header, Given: given, HeaderAsked: header != nil}, nil
}

// Recorded is the shape a registration was made with, read back from its
// record so a follow reads the next version the same way.
func Recorded(headerless, columnsGiven bool, columns []tablecsv.Column) Shape {
	s := Shape{Headerless: headerless, HeaderAsked: true}
	if columnsGiven {
		s.Given = columns
	}
	return s
}

// For refuses a shape asked of a file read in a format other than CSV: a
// JSON-lines or Parquet file names its own columns.
func (s Shape) For(format string) error {
	if format != FormatCSV && (s.Headerless || len(s.Given) > 0) {
		return refusef("header: false and columns are for a CSV, and this file is read as %s, which names its own columns", format)
	}
	return nil
}

// The kinds a caller may name for a CSV column: the scalars a value written as
// text can be read back as.
var specKinds = map[tabletype.Kind]bool{
	tabletype.Boolean: true, tabletype.Tinyint: true, tabletype.Smallint: true, tabletype.Integer: true,
	tabletype.Bigint: true, tabletype.Real: true, tabletype.Double: true, tabletype.Decimal: true,
	tabletype.Varchar: true, tabletype.Date: true, tabletype.Timestamp: true,
}

// ParseColumnSpecs reads the columns a caller names, each "name" or
// "name TYPE", into the columns a table declares. A name is kept as written,
// so it is held to the rules a Hive column name is, and two names one apart by
// case are refused: the reader matches them as one.
func ParseColumnSpecs(specs []string) ([]tablecsv.Column, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	if len(specs) > MaxColumns {
		return nil, refusef("%d columns were named, more than the %d a registered table may declare", len(specs), MaxColumns)
	}
	out := make([]tablecsv.Column, 0, len(specs))
	for i, spec := range specs {
		c, err := parseColumnSpec(spec)
		if err != nil {
			return nil, refusef("columns[%d] %q: %s", i, spec, err.Error())
		}
		out = append(out, c)
	}
	return out, eachOnce(out)
}

// eachOnce refuses two names one apart by case.
func eachOnce(columns []tablecsv.Column) error {
	seen := make(map[string]string, len(columns))
	for _, c := range columns {
		lower := strings.ToLower(c.Name)
		if prior, dup := seen[lower]; dup {
			return refusef("the columns %q and %q are one column to the table, which matches names without regard to case", prior, c.Name)
		}
		seen[lower] = c.Name
	}
	return nil
}

// CheckColumns holds columns named one field at a time to the rules of
// ParseColumnSpecs. An empty type is text.
func CheckColumns(columns []tablecsv.Column) ([]tablecsv.Column, error) {
	out := make([]tablecsv.Column, 0, len(columns))
	for _, c := range columns {
		if err := tabletype.CheckName(c.Name); err != nil {
			return nil, &RefusalError{msg: err.Error(), Column: c.Name}
		}
		typ, err := columnType(c.Type)
		if err != nil {
			return nil, &RefusalError{msg: "the column " + strconv.Quote(c.Name) + ": " + err.Error(), Column: c.Name}
		}
		out = append(out, tablecsv.Column{Name: c.Name, Type: typ})
	}
	return out, eachOnce(out)
}

// parseColumnSpec reads one "name" or "name TYPE".
func parseColumnSpec(spec string) (tablecsv.Column, error) {
	name, typ, _ := strings.Cut(strings.TrimSpace(spec), " ")
	if err := tabletype.CheckName(name); err != nil {
		return tablecsv.Column{}, err
	}
	kind, err := columnType(typ)
	if err != nil {
		return tablecsv.Column{}, err
	}
	return tablecsv.Column{Name: name, Type: kind}, nil
}

// columnType is the SQL type a CSV column is declared with; none is text.
func columnType(typ string) (string, error) {
	typ = strings.TrimSpace(typ)
	if typ == "" {
		return tablecsv.ColumnType, nil
	}
	t, err := tabletype.Parse(typ)
	if err != nil {
		return "", err
	}
	if !specKinds[t.Kind] {
		return "", errors.New("a CSV column may be BOOLEAN, TINYINT, SMALLINT, INTEGER, BIGINT, REAL, DOUBLE, DECIMAL(p,s), VARCHAR, DATE or TIMESTAMP")
	}
	return t.SQL(), nil
}

// FirstRecord reads a CSV's first record from its bytes, the byte-order mark
// dropped. A file with nothing in it has no header row; a first line the
// reader cannot parse is what is wrong with it (#1774).
func FirstRecord(body []byte) ([]string, error) {
	reader := csv.NewReader(bytes.NewReader(tablecsv.TrimBOM(body)))
	reader.FieldsPerRecord = -1
	record, err := reader.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, tablecsv.ErrEmptyHeader
		}
		return nil, refusef("the file's first line could not be read as a CSV header: %s", err.Error())
	}
	return record, nil
}

// Columns is the columns a CSV declares, read as shape says from its first
// record: the header's names, or col1, col2 and so on for a file with no
// header, or the names given -- which must be as many as the file's columns.
func Columns(shape Shape, record []string) ([]tablecsv.Column, error) {
	if len(record) > MaxColumns {
		return nil, refusef("the file's first line has %d fields, more than the %d a registered table may declare",
			len(record), MaxColumns)
	}
	if len(shape.Given) > 0 {
		if len(shape.Given) != len(record) {
			return nil, refusef("%d column names were given and the file's first line has %d fields; name every column, in order",
				len(shape.Given), len(record))
		}
		return shape.Given, nil
	}
	if shape.Headerless {
		out := make([]tablecsv.Column, len(record))
		for i := range record {
			out[i] = tablecsv.Column{Name: "col" + strconv.Itoa(i+1), Type: tablecsv.ColumnType}
		}
		return out, nil
	}
	if allBlank(record) {
		return nil, tablecsv.ErrEmptyHeader
	}
	return tablecsv.ColumnsFrom(record), nil
}

// allBlank reports whether every field of the header was empty, which is a
// file that begins with a blank line rather than one with unnamed columns.
func allBlank(record []string) bool {
	for _, f := range record {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

// Warning is the warning a registration answers when the caller left header
// out and the file's first line reads like a row (decision 7): it only warns,
// and never changes how the file is read.
func Warning(shape Shape, record []string) string {
	if shape.HeaderAsked || len(shape.Given) > 0 || !looksLikeData(record) {
		return ""
	}
	return "The first line looks like data (" + strings.Join(quoteAll(record, warnValues), ", ") + "), so the table's columns " +
		"may be named after a row and that row is not in the table. If the file has no header line, register it " +
		"again with header: false."
}

// A warning quotes at most warnValues values of the line, each cut at
// warnValueLen bytes.
const (
	warnValues   = 3
	warnValueLen = 40
)

// quoteAll is up to n values of a record, each cut short.
func quoteAll(record []string, n int) []string {
	out := make([]string, 0, n+1)
	for i, v := range record {
		if i == n {
			out = append(out, "…")
			break
		}
		if len(v) > warnValueLen {
			v = v[:warnValueLen] + "…"
		}
		out = append(out, v)
	}
	return out
}

// looksLikeData reports whether a first line reads as a row: its first value
// is a number, a date or an address, or at least half its values are. A header
// names columns; a postal code, a date or an email address in the first field
// is what a file with no header line begins with.
func looksLikeData(record []string) bool {
	values, data := 0, 0
	for _, v := range record {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		values++
		if dataLike(v) {
			data++
		}
	}
	if values == 0 {
		return false
	}
	return dataLike(strings.TrimSpace(record[0])) || data*2 >= values
}

// floatBits is the precision a number in a first line is parsed at.
const floatBits = 64

// dateLayouts are the dates a first line may begin with.
var dateLayouts = []string{"2006-01-02", "2006/01/02", "01/02/2006", "1/2/2006", time.RFC3339, "2006-01-02 15:04:05"}

// dataLike reports whether one value is a number, a date or an address.
func dataLike(v string) bool {
	if v == "" {
		return false
	}
	if _, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), floatBits); err == nil {
		return true
	}
	for _, layout := range dateLayouts {
		if _, err := time.Parse(layout, v); err == nil {
			return true
		}
	}
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
		return true
	}
	if strings.Contains(v, "@") {
		if _, err := mail.ParseAddress(v); err == nil {
			return true
		}
	}
	return false
}
