package knowledge

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// zipOf is a zip holding n small files.
func zipOf(t *testing.T, n int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := range n {
		w, err := zw.Create(fmt.Sprintf("assets/file-%04d.txt", i))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("secret-member-text"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// tarGzOf is a gzipped tar of the named files, each holding body.
func tarGzOf(t *testing.T, body []byte, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range names {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write(body)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fetchBin fetches the seeded res_bin with body as its bytes.
func fetchBin(t *testing.T, mimeType, filename string, body []byte) *Document {
	t.Helper()
	store := seededResources()
	store.resources[3].MIMEType, store.resources[3].Filename = mimeType, filename
	p := NewResourcesProvider(store, &fakeResourceBlobs{objects: map[string][]byte{"k-bin": body}}, "bucket", nil)
	doc, _, err := p.Fetch(context.Background(), "mcp:resource:res_bin", Caller{})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	return doc
}

// A tar.gz answers its record, its members and the calls that hand it over,
// and none of its bytes (#3092).
func TestResourcesProvider_FetchATarGzListsItsMembers(t *testing.T) {
	doc := fetchBin(t, "application/gzip", "site-assets.tar.gz", tarGzOf(t, []byte("body{}"), "css/site.css", "js/app.js"))
	if doc.Attachment != nil || doc.Body != "" || doc.Archive == nil {
		t.Fatalf("doc = %+v", doc)
	}
	a := doc.Archive
	if a.Format != "tar.gz" || a.Total != 2 || a.StoppedEarly || len(a.Members) != 2 || a.Members[1] != (ArchiveMember{Name: "js/app.js", SizeBytes: 6}) {
		t.Errorf("archive = %+v", a)
	}
	for _, want := range []string{"tar.gz archive of 2 files", "action=download_link reference=mcp:resource:res_bin", "action=extract reference=mcp:resource:res_bin", "mcp://global/references/logo.png"} {
		if !strings.Contains(doc.Note, want) {
			t.Errorf("note %q lacks %q", doc.Note, want)
		}
	}
	raw, _ := json.Marshal(doc)
	if !strings.Contains(string(raw), `"archive":{"format":"tar.gz","members":[{"name":"css/site.css","size_bytes":6}`) {
		t.Errorf("the document renders as %s", raw)
	}
}

// A zip of 2,000 files names the first 200 and counts them all; none of its
// members' text is read into the answer.
func TestResourcesProvider_FetchALargeZipNamesTheFirst(t *testing.T) {
	doc := fetchBin(t, "application/zip", "bundle.zip", zipOf(t, 2000))
	a := doc.Archive
	if a == nil || a.Total != 2000 || len(a.Members) != 200 || a.Members[199].Name != "assets/file-0199.txt" {
		t.Fatalf("archive = %+v", a)
	}
	if !strings.Contains(doc.Note, "zip archive of 2000 files; the first 200 are listed") {
		t.Errorf("note = %q", doc.Note)
	}
	if raw, _ := json.Marshal(doc); strings.Contains(string(raw), "secret-member-text") {
		t.Error("the answer holds a member's content")
	}
}

// An uncompressed tar is listed, and the note says extract does not read it.
func TestResourcesProvider_FetchATarSaysExtractDoesNotReadIt(t *testing.T) {
	gz := tarGzOf(t, []byte("a"), "one.txt")
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	var plain bytes.Buffer
	_, _ = plain.ReadFrom(r)
	doc := fetchBin(t, "application/x-tar", "one.tar", plain.Bytes())
	if doc.Archive == nil || doc.Archive.Format != "tar" || doc.Archive.Total != 1 {
		t.Fatalf("archive = %+v", doc.Archive)
	}
	if !strings.Contains(doc.Note, "not an uncompressed tar") || strings.Contains(doc.Note, "path=<folder>") {
		t.Errorf("note = %q", doc.Note)
	}
	if !strings.Contains(doc.Note, ", each listed in archive") {
		t.Errorf("note = %q; want every member said to be listed", doc.Note)
	}
}

// A gzip of one file is no archive of members, but extract reads it.
func TestResourcesProvider_FetchAGzipPointsToExtract(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, _ = gz.Write([]byte("a,b\n1,2\n"))
	_ = gz.Close()
	doc := fetchBin(t, "application/gzip", "rows.csv.gz", buf.Bytes())
	if doc.Archive != nil || doc.Attachment != nil {
		t.Fatalf("doc = %+v", doc)
	}
	if !strings.Contains(doc.Note, "action=extract") || !strings.Contains(doc.Note, "action=download_link") {
		t.Errorf("note = %q", doc.Note)
	}
}

// A PDF with no extractor bound says why, then points to the download.
func TestResourcesProvider_FetchAnUnreadPDFSaysWhy(t *testing.T) {
	doc := fetchBin(t, "application/pdf", "scan.pdf", []byte("%PDF-1.5 whatever"))
	if doc.Attachment != nil || !strings.HasPrefix(doc.Note, "No PDF text extractor is configured. This file") ||
		strings.Contains(doc.Note, "served as bytes") || !strings.Contains(doc.Note, "action=download_link") {
		t.Errorf("doc = %+v", doc)
	}
}

func TestCapitalizeFirst(t *testing.T) {
	if capitalizeFirst("") != "" || capitalizeFirst("abc") != "Abc" {
		t.Error("capitalizeFirst")
	}
}
