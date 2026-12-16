package zipout

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

var stamp = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

func entry(name, body string) Entry {
	return Entry{Name: name, Modified: stamp, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(body)), nil
	}}
}

func TestCleanName(t *testing.T) {
	ok := map[string]string{
		"a.csv":            "a.csv",
		"dir/a.csv":        "dir/a.csv",
		`dir\sub\a.csv`:    "dir/sub/a.csv",
		"./dir//a.csv":     "dir/a.csv",
		"dir/./a.csv":      "dir/a.csv",
		"..a.csv":          "..a.csv",
		"name with: colon": "name with: colon",
	}
	for in, want := range ok {
		got, err := CleanName(in)
		if err != nil || got != want {
			t.Errorf("CleanName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{
		"../a.csv", "dir/../../a.csv", `..\a.csv`, `dir\..\a.csv`, "/etc/passwd", `\\server\share\a`,
		"C:/a.csv", `c:\a.csv`, "C:a.csv", "", ".", "dir/", "a\x00b", "//",
	} {
		if got, err := CleanName(bad); !errors.Is(err, ErrUnsafeName) {
			t.Errorf("CleanName(%q) = %q, %v; want ErrUnsafeName", bad, got, err)
		}
	}
}

func readZip(t *testing.T, b []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("reading the zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(body)
		if !f.Modified.Equal(stamp) {
			t.Errorf("%s modified %v, want %v", f.Name, f.Modified, stamp)
		}
	}
	return out
}

func TestWriteRoundTrips(t *testing.T) {
	var buf bytes.Buffer
	bin := string([]byte{0, 1, 2, 0xff, 0xfe})
	err := Write(context.Background(), &buf, []Entry{entry("a.csv", "id\n1\n"), entry(`sub\b.bin`, bin), entry("empty.txt", "")})
	if err != nil {
		t.Fatal(err)
	}
	got := readZip(t, buf.Bytes())
	want := map[string]string{"a.csv": "id\n1\n", "sub/b.bin": bin, "empty.txt": ""}
	if len(got) != len(want) {
		t.Fatalf("entries %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestWriteEmptyListIsAnEmptyZip(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(context.Background(), &buf, nil); err != nil {
		t.Fatal(err)
	}
	if got := readZip(t, buf.Bytes()); len(got) != 0 {
		t.Fatalf("entries %v", got)
	}
}

func TestWriteZeroModifiedUsesNow(t *testing.T) {
	var buf bytes.Buffer
	e := entry("a", "x")
	e.Modified = time.Time{}
	if err := Write(context.Background(), &buf, []Entry{e}); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(zr.File[0].Modified) > time.Hour {
		t.Fatalf("modified %v", zr.File[0].Modified)
	}
}

func TestWriteRefusesBeforeWritingAnything(t *testing.T) {
	cases := map[string][]Entry{
		"unsafe":    {entry("a", "x"), entry("../b", "y")},
		"duplicate": {entry("dir/a", "x"), entry(`dir\a`, "y")},
		"no open":   {{Name: "a"}},
	}
	for name, entries := range cases {
		var buf bytes.Buffer
		if err := Write(context.Background(), &buf, entries); err == nil {
			t.Errorf("%s: no error", name)
		}
		if buf.Len() != 0 {
			t.Errorf("%s: wrote %d bytes", name, buf.Len())
		}
	}
	if err := Write(context.Background(), io.Discard, []Entry{entry("a", "x"), entry("a", "y")}); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("duplicate: %v", err)
	}
}

func TestWriteOpenFailure(t *testing.T) {
	boom := errors.New("gone")
	e := Entry{Name: "a", Open: func() (io.ReadCloser, error) { return nil, boom }}
	if err := Write(context.Background(), io.Discard, []Entry{e}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestWriteWriterFailure(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	if err := Write(context.Background(), failWriter{}, []Entry{entry("a", big)}); err == nil {
		t.Fatal("no error copying")
	}
	if err := Write(context.Background(), failWriter{}, nil); err == nil {
		t.Fatal("no error closing")
	}
}

func TestWriteStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Write(ctx, io.Discard, []Entry{entry("a", "x")}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	e := Entry{Name: "a", Open: func() (io.ReadCloser, error) {
		cancel2()
		return io.NopCloser(strings.NewReader("x")), nil
	}}
	if err := Write(ctx2, io.Discard, []Entry{e}); !errors.Is(err, context.Canceled) {
		t.Fatalf("mid-entry err = %v", err)
	}
}
