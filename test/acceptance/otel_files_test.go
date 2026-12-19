//go:build integration

package acceptance

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The dev collector starts a new file for a signal once one reaches 50 MB
// (dev/otel-collector.yml), minutes apart under the suite, and keeps the one
// before it beside it as traces-<time>-size.jsonl. What was written just before
// is then in the older file, so a criterion that reads what the collector
// received reads both.

// otelLookback is how long after it was replaced a file is still read by a
// criterion that waits for a span or a log record: longer than any waits.
const otelLookback = 5 * time.Minute

// otelRotated is the newest file moved aside for path and written to after
// since, or "" when there is none.
func otelRotated(path string, since time.Time) string {
	ext := filepath.Ext(path)
	moved, err := filepath.Glob(strings.TrimSuffix(path, ext) + "-*-size" + ext)
	if err != nil {
		return ""
	}
	newest := ""
	for _, f := range moved {
		if st, err := os.Stat(f); err == nil && st.ModTime().After(since) {
			newest, since = f, st.ModTime()
		}
	}
	return newest
}

// otelReader reads a signal's files in the order they were written.
type otelReader struct {
	io.Reader
	files []*os.File
}

func (r otelReader) Close() error {
	var err error
	for _, f := range r.files {
		err = errors.Join(err, f.Close())
	}
	return err
}

// openOTel opens what the collector wrote to path, and to the file it replaced
// within otelLookback.
func openOTel(path string) (io.ReadCloser, error) {
	// The current file is opened before the older one is looked for, so a
	// replacement in between is read once, from the file it was moved to.
	current, err := os.Open(path) // #nosec G304 -- the dev stack's own file
	if err != nil {
		return nil, err
	}
	files := []*os.File{current}
	if moved := otelRotated(path, time.Now().Add(-otelLookback)); moved != "" {
		if old, err := os.Open(moved); err == nil { // #nosec G304 -- as above
			files = []*os.File{old, current}
			a, errA := old.Stat()
			b, errB := current.Stat()
			if errA == nil && errB == nil && os.SameFile(a, b) {
				files = []*os.File{old}
				_ = current.Close()
			}
		}
	}
	readers := make([]io.Reader, len(files))
	for i, f := range files {
		readers[i] = f
	}
	return otelReader{Reader: io.MultiReader(readers...), files: files}, nil
}

// gained is what was written to path after it held mark bytes at since: the
// rest of the file that has been replaced since then, and all of the new one.
func gained(path string, mark int64, since time.Time) ([]byte, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- the dev stack's own file
	if err != nil {
		return nil, err
	}
	moved := otelRotated(path, since)
	if moved == "" {
		return data[min(mark, int64(len(data))):], nil
	}
	old, err := os.ReadFile(moved) // #nosec G304 -- as above
	if err != nil {
		return nil, err
	}
	return append(old[min(mark, int64(len(old))):], data...), nil
}

// TestOTelFilesAreReadAcrossAReplacement: a line written just before the
// collector starts a new file is still read, once, by a criterion that waits
// for it and by one that searches what was gained.
func TestOTelFilesAreReadAcrossAReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "traces.jsonl")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		f, err := openOTel(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close() //nolint:errcheck // test
		data, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	start := time.Now().Add(-time.Minute)
	write("traces-2026-01-01T00-00-00.000-size.jsonl", "long ago\n")
	if err := os.Chtimes(filepath.Join(dir, "traces-2026-01-01T00-00-00.000-size.jsonl"), time.Time{}, start.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	write("traces.jsonl", "before\nduring\n")
	if got := read(); got != "before\nduring\n" {
		t.Errorf("with nothing replaced lately it read %q", got)
	}
	mark := int64(len("before\n"))
	if got, err := gained(path, mark, start); err != nil || string(got) != "during\n" {
		t.Errorf("gained %q, %v", got, err)
	}
	// One replica's log is named as the other's is, and is not its older file.
	write("air.log", "one\n")
	write("air-b.log", "two\n")
	if got, err := gained(filepath.Join(dir, "air.log"), 0, start); err != nil || string(got) != "one\n" {
		t.Errorf("a log with a neighbor gained %q, %v", got, err)
	}

	if err := os.Rename(path, filepath.Join(dir, "traces-2026-01-02T00-00-00.000-size.jsonl")); err != nil {
		t.Fatal(err)
	}
	write("traces.jsonl", "after\n")
	if got := read(); got != "before\nduring\nafter\n" {
		t.Errorf("across a replacement it read %q", got)
	}
	if got, err := gained(path, mark, start); err != nil || string(got) != "during\nafter\n" {
		t.Errorf("gained %q across a replacement, %v", got, err)
	}
}
