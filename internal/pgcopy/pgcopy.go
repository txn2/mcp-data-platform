// Package pgcopy is what the application database's COPY writes and reads
// that holds no connection: a row in COPY's text and CSV formats (#2453), and
// a stream bounded by a copy's byte limit (#3148).
package pgcopy

import (
	"bytes"
	"errors"
	"io"
	"strings"
)

// WriteTextRecord writes one row in COPY's text format: fields separated by a
// tab, null (a field that is not a string) as \N, a backslash, tab, newline
// or carriage return escaped.
func WriteTextRecord(b *bytes.Buffer, fields []any) {
	for i, f := range fields {
		if i > 0 {
			_ = b.WriteByte('\t')
		}
		s, ok := f.(string)
		if !ok {
			_, _ = b.WriteString(`\N`)
			continue
		}
		_, _ = b.WriteString(textEscaper.Replace(s))
	}
	_ = b.WriteByte('\n')
}

//nolint:gochecknoglobals // a fixed escaper
var textEscaper = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)

// WriteCSVRecord writes one row as COPY's CSV does: null as nothing, an empty
// string as "", a field holding a comma, quote, newline or carriage return
// quoted with its quotes doubled.
func WriteCSVRecord(b *bytes.Buffer, fields []any) {
	for i, f := range fields {
		if i > 0 {
			_ = b.WriteByte(',')
		}
		s, ok := f.(string)
		if !ok {
			continue
		}
		if s == "" || strings.ContainsAny(s, ",\"\n\r") {
			_, _ = b.WriteString(`"` + strings.ReplaceAll(s, `"`, `""`) + `"`)
			continue
		}
		_, _ = b.WriteString(s)
	}
	_ = b.WriteByte('\n')
}

// TextFields fills fields with a row's values as text, a null as nil.
func TextFields(values [][]byte, fields []any) {
	for i, v := range values {
		if v == nil {
			fields[i] = nil
			continue
		}
		fields[i] = string(v)
	}
}

// CSVOptions is the WITH clause a COPY FROM STDIN of CSV takes, its first
// line skipped when header is set.
func CSVOptions(header bool) string {
	if header {
		return " WITH (FORMAT csv, HEADER true)"
	}
	return " WITH (FORMAT csv, HEADER false)"
}

// ErrPastLimit is a Bounded stream that went past its limit.
var ErrPastLimit = errors.New("the stream is past the copy's byte limit")

// Bounded reads R and fails with ErrPastLimit past Limit bytes; Over says it
// did, which a caller reads after the copy whatever error the copy wrapped
// it in.
type Bounded struct {
	R     io.Reader
	Limit int64
	read  int64
	Over  bool
}

func (b *Bounded) Read(p []byte) (int, error) {
	if b.read >= b.Limit {
		// One byte more tells a stream that ends exactly at the limit from
		// one past it.
		var one [1]byte
		if n, _ := b.R.Read(one[:]); n > 0 {
			b.Over = true
			return 0, ErrPastLimit
		}
		return 0, io.EOF
	}
	if left := b.Limit - b.read; int64(len(p)) > left {
		p = p[:left]
	}
	n, err := b.R.Read(p)
	b.read += int64(n)
	return n, err //nolint:wrapcheck // the stream's own error, which the copy reports
}
