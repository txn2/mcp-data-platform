package unarchive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// buildTar is an uncompressed tar of the entries.
func buildTar(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	gz := buildTarGz(t, entries...)
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := out.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestList_Formats(t *testing.T) {
	members := []tarEntry{{name: "site/index.html", body: []byte("<p>hi</p>")}, {name: "site/css", typeflag: tar.TypeDir}, {name: "site/app.js", body: []byte("x()")}}
	for name, tt := range map[string]struct {
		body   []byte
		format Format
	}{
		"zip": {buildZip(t, zipEntry{name: "site/index.html", body: []byte("<p>hi</p>")}, zipEntry{name: "site/css", mode: "dir"},
			zipEntry{name: "site/app.js", body: []byte("x()")}), FormatZip},
		"tar":    {buildTar(t, members...), FormatTar},
		"tar.gz": {buildTarGz(t, members...), FormatTarGz},
	} {
		t.Run(name, func(t *testing.T) {
			l, ok := List(tt.body, ListLimits{})
			if !ok || l.Format != tt.format || l.Total != 2 || l.StoppedEarly {
				t.Fatalf("listing = %+v, %v", l, ok)
			}
			want := []ListedMember{{Name: "site/index.html", Size: 9}, {Name: "site/app.js", Size: 3}}
			if fmt.Sprint(l.Members) != fmt.Sprint(want) {
				t.Errorf("members = %v; want %v", l.Members, want)
			}
		})
	}
}

func TestList_NamesTheFirstAndCountsAll(t *testing.T) {
	entries := make([]zipEntry, 2000)
	for i := range entries {
		entries[i] = zipEntry{name: fmt.Sprintf("f%04d.txt", i), body: []byte("x")}
	}
	l, ok := List(buildZip(t, entries...), ListLimits{})
	if !ok || l.Total != 2000 || len(l.Members) != DefaultListMembers || l.Members[199].Name != "f0199.txt" {
		t.Errorf("listing of %d named %d, last %v", l.Total, len(l.Members), l.Members[len(l.Members)-1])
	}
	l, _ = List(buildZip(t, entries[:5]...), ListLimits{Members: 2})
	if l.Total != 5 || len(l.Members) != 2 {
		t.Errorf("listing = %+v", l)
	}
}

// A tar.gz is read only as far as the bound on decompressed bytes, and says
// so.
func TestList_TarGzStopsAtTheBound(t *testing.T) {
	big := bytes.Repeat([]byte("a"), 64<<10)
	entries := make([]tarEntry, 10)
	for i := range entries {
		entries[i] = tarEntry{name: fmt.Sprintf("part-%d.csv", i), body: big}
	}
	body := buildTarGz(t, entries...)
	l, ok := List(body, ListLimits{Decompressed: 200 << 10})
	if !ok || !l.StoppedEarly || l.Total == 0 || l.Total >= 10 {
		t.Errorf("listing = %d members, stopped early %v; want fewer than 10, stopped", l.Total, l.StoppedEarly)
	}
	if l, _ := List(body, ListLimits{}); l.StoppedEarly || l.Total != 10 {
		t.Errorf("under the default bound: %d, stopped early %v", l.Total, l.StoppedEarly)
	}
}

func TestList_NotAnArchive(t *testing.T) {
	for name, body := range map[string][]byte{
		"text":            []byte("hello"),
		"a gzip of one":   buildGzip(t, []byte("a,b\n1,2\n")),
		"a broken gzip":   {0x1f, 0x8b, 0x00},
		"a broken zip":    []byte("PK\x03\x04broken"),
		"empty":           nil,
		"a short gzip":    {0x1f, 0x8b},
		"a tar too short": []byte("ustar"),
	} {
		if l, ok := List(body, ListLimits{}); ok {
			t.Errorf("%s listed as %+v", name, l)
		}
	}
	if !IsGzip(buildGzip(t, []byte("x"))) || IsGzip([]byte("PK")) {
		t.Error("IsGzip")
	}
}

// A tar that breaks partway is listed as far as it reads, and says it stopped.
func TestList_ACorruptTarStopsEarly(t *testing.T) {
	body := buildTar(t, tarEntry{name: "a.txt", body: []byte("a")}, tarEntry{name: "b.txt", body: bytes.Repeat([]byte("b"), 2048)})
	l, ok := List(body[:1024+512+100], ListLimits{})
	if !ok || !l.StoppedEarly || l.Total != 2 {
		t.Errorf("listing = %+v, %v", l, ok)
	}
}

// A name past the bound is cut, so one member cannot fill the answer.
func TestList_ALongNameIsCut(t *testing.T) {
	long := strings.Repeat("é", maxListedName)
	l, _ := List(buildTarGz(t, tarEntry{name: long, body: []byte("x")}), ListLimits{})
	if len(l.Members) != 1 || len(l.Members[0].Name) > maxListedName+3 || !strings.HasSuffix(l.Members[0].Name, "...") || !utf8.ValidString(l.Members[0].Name) {
		t.Errorf("name of %d bytes", len(l.Members[0].Name))
	}
}
