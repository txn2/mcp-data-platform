package pgcopy

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestRecords(t *testing.T) {
	var b bytes.Buffer
	WriteTextRecord(&b, []any{"a\tb", nil, `c\d`, "e\nf\r"})
	if got := b.String(); got != "a\\tb\t\\N\tc\\\\d\te\\nf\\r\n" {
		t.Errorf("text record %q", got)
	}
	b.Reset()
	WriteCSVRecord(&b, []any{"plain", nil, "", `say "hi", ok`, "x\ny"})
	if got := b.String(); got != "plain,,\"\",\"say \"\"hi\"\", ok\",\"x\ny\"\n" {
		t.Errorf("csv record %q", got)
	}
	fields := make([]any, 2)
	TextFields([][]byte{[]byte("1"), nil}, fields)
	if fields[0] != "1" || fields[1] != nil {
		t.Errorf("fields %v", fields)
	}
	if CSVOptions(true) != " WITH (FORMAT csv, HEADER true)" || CSVOptions(false) != " WITH (FORMAT csv, HEADER false)" {
		t.Error("csv options")
	}
}

func TestBounded(t *testing.T) {
	exact := &Bounded{R: strings.NewReader("12345"), Limit: 5}
	got, err := io.ReadAll(exact)
	if err != nil || string(got) != "12345" || exact.Over {
		t.Errorf("a stream at its limit: %q %v %v", got, err, exact.Over)
	}
	past := &Bounded{R: strings.NewReader("123456"), Limit: 5}
	got, err = io.ReadAll(past)
	if !errors.Is(err, ErrPastLimit) || !past.Over || string(got) != "12345" {
		t.Errorf("a stream past its limit: %q %v %v", got, err, past.Over)
	}
}
