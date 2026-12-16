//go:build integration

package acceptance

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// #3092: fetch of an archive (zip, tar.gz) answers its record, its members
// (names and sizes, the first 200, and how many in all) and the calls that
// hand over the file: manage_resource download_link and extract, and its URI.
// Any other file nothing reads as text, a document or an image answers its
// record and the same pointers. None of their bytes are returned. A text file,
// a PDF, a docx and a PNG come back as before.
//
// Every criterion uploads a real file into the managed-resource library with
// manage_resource and reads it back with fetch through the real MCP client.
// In the portal a resource's preview already shows its record and a Download
// button; fetch is the agent's read of the same file, so there is nothing new
// to see there.
//
// Wire forms: fetch takes one parameter, reference, a string; it is sent as
// the mcp:resource:<id> string create answered. The upload sends a binary file
// as content_base64 and a text file as content. The forms that change are on
// the result: no embedded-resource block, and document.archive, an object.

const (
	purpose3092 = "Acceptance for #3092: fetch of an archive answers its listing, not its bytes."
	folder3092  = "acceptance/issue-3092"
	// marker3092 is inside every member of the archives here, and never in an
	// answer.
	marker3092 = "member-text-3092-never-returned"
)

// upload3092 stores a file and answers its reference.
func upload3092(c *client, filename, contentType string, body []byte, asText bool) string {
	c.t.Helper()
	args := map[string]any{
		"action": "create", "path": folder3092, "filename": filename,
		"display_name": "Acceptance 3092 " + filename, "description": "Written by the #3092 acceptance run.",
		"content_type": contentType, "if_exists": "replace",
	}
	if asText {
		args["content"] = string(body)
	} else {
		args["content_base64"] = base64.StdEncoding.EncodeToString(body)
	}
	ref, _ := c.call("manage_resource", args)["reference"].(string)
	if ref == "" {
		c.t.Fatalf("manage_resource create returned no reference for %s", filename)
	}
	return ref
}

// fetch3092 reads a reference and answers the blocks, the JSON text and the
// document.
func fetch3092(c *client, ref string) (blocks []mcp.Content, text string, doc map[string]any) {
	c.t.Helper()
	res, text, err := c.callRaw("fetch", map[string]any{"reference": ref, "purpose": purpose3092})
	if err != nil || res.IsError {
		c.t.Fatalf("fetch %s: %v %s", ref, err, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		c.t.Fatalf("fetch %s answered no JSON object: %v", ref, err)
	}
	doc, _ = out["document"].(map[string]any)
	if doc == nil {
		c.t.Fatalf("fetch %s carried no document: %s", ref, text)
	}
	return res.Content, text, doc
}

// noBytes3092 holds an answer to carrying none of the file's bytes.
func noBytes3092(t *testing.T, blocks []mcp.Content, text string, file []byte) {
	t.Helper()
	for _, b := range blocks {
		switch b.(type) {
		case *mcp.EmbeddedResource, *mcp.ImageContent:
			t.Errorf("the answer carried the file as a %T block", b)
		}
	}
	if head := base64.StdEncoding.EncodeToString(file[:min(len(file), 45)]); strings.Contains(text, head[:min(len(head), 60)]) {
		t.Error("the answer holds the file's bytes as base64")
	}
	if strings.Contains(text, marker3092) {
		t.Error("the answer holds a member's content")
	}
}

// pointers3092 holds a note to naming the calls that hand over the file.
func pointers3092(t *testing.T, doc map[string]any, ref string, extract bool) {
	t.Helper()
	note := asString(doc["note"])
	content, _ := doc["content"].(map[string]any)
	uri := asString(content["uri"])
	if uri == "" || !strings.Contains(note, uri) {
		t.Errorf("note %q does not name the file's URI %q", note, uri)
	}
	if !strings.Contains(note, "manage_resource action=download_link reference="+ref) {
		t.Errorf("note %q does not name download_link for %s", note, ref)
	}
	if got := strings.Contains(note, "action=extract reference="+ref); got != extract {
		t.Errorf("note %q names extract: %v; want %v", note, got, extract)
	}
}

// tarGz3092 is a gzipped tar of members of the given sizes, each holding the
// marker and then bytes that do not compress, so the archive is about as large
// as its members.
func tarGz3092(t *testing.T, random bool, sizes ...int) []byte {
	t.Helper()
	rng := rand.New(rand.NewPCG(3092, 3092))
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for i, size := range sizes {
		body := make([]byte, size)
		copy(body, marker3092)
		if random {
			for j := len(marker3092); j < size; j++ {
				body[j] = byte(rng.IntN(256))
			}
		}
		if err := tw.WriteHeader(&tar.Header{Name: fmt.Sprintf("site-assets/part-%02d.bin", i), Mode: 0o644, Size: int64(size), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// zip3092 is a zip of n small members.
func zip3092(t *testing.T, n int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := range n {
		w, err := zw.Create(fmt.Sprintf("bundle/file-%04d.txt", i))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(marker3092))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestIssue3092_ATarGzAnswersItsListing: a 400 KB tar.gz answers its filename,
// size, content type and member names, and no base64 body; the calls its note
// names work.
func TestIssue3092_ATarGzAnswersItsListing(t *testing.T) {
	c := connect(t)
	file := tarGz3092(t, true, 100<<10, 100<<10, 100<<10, 100<<10)
	if len(file) < 400<<10 {
		t.Fatalf("the fixture is %d bytes; want about 400 KB", len(file))
	}
	name := fmt.Sprintf("site-assets-%d.tar.gz", time.Now().UnixNano())
	ref := upload3092(c, name, "application/gzip", file, false)
	blocks, text, doc := fetch3092(c, ref)

	content, _ := doc["content"].(map[string]any)
	if content["filename"] != name || int(content["size_bytes"].(float64)) != len(file) || content["mime_type"] != "application/gzip" {
		t.Errorf("record = %v; want the filename, size and content type", content)
	}
	archive, _ := doc["archive"].(map[string]any)
	members := listOf(archive, "members")
	if archive["format"] != "tar.gz" || archive["total"] != float64(4) || len(members) != 4 || archive["stopped_early"] != nil {
		t.Fatalf("archive = %v", archive)
	}
	if members[0]["name"] != "site-assets/part-00.bin" || members[0]["size_bytes"] != float64(100<<10) {
		t.Errorf("first member = %v", members[0])
	}
	if len(text) > 32<<10 {
		t.Errorf("the answer is %d bytes; a listing is a few hundred", len(text))
	}
	noBytes3092(t, blocks, text, file)
	pointers3092(t, doc, ref, true)

	// The calls the note names hand the file over.
	link := c.call("manage_resource", map[string]any{"action": "download_link", "reference": ref})
	if asString(link["url"]) == "" {
		t.Errorf("download_link answered %v", link)
	}
	extracted := c.call("manage_resource", map[string]any{
		"action": "extract", "reference": ref, "path": folder3092 + "/extracted-" + unique1579(), "if_exists": "replace",
	})
	if got := listOf(extracted, "members"); len(got) != 4 {
		t.Errorf("extract wrote %d members; want 4: %v", len(got), extracted)
	}
}

// TestIssue3092_AZipOfTwoThousandNamesTheFirst: the first 200 members are
// listed and the total says 2,000; no member's text is read.
func TestIssue3092_AZipOfTwoThousandNamesTheFirst(t *testing.T) {
	c := connect(t)
	file := zip3092(t, 2000)
	ref := upload3092(c, fmt.Sprintf("bundle-%d.zip", time.Now().UnixNano()), "application/zip", file, false)
	blocks, text, doc := fetch3092(c, ref)
	archive, _ := doc["archive"].(map[string]any)
	members := listOf(archive, "members")
	if archive["format"] != "zip" || archive["total"] != float64(2000) || len(members) != 200 || members[199]["name"] != "bundle/file-0199.txt" {
		t.Fatalf("archive: format %v, total %v, %d listed", archive["format"], archive["total"], len(members))
	}
	if note := asString(doc["note"]); !strings.Contains(note, "2000 files; the first 200 are listed") {
		t.Errorf("note = %q", note)
	}
	noBytes3092(t, blocks, text, file)
	pointers3092(t, doc, ref, true)
}

// TestIssue3092_ALargeTarGzStopsAtTheBound: a tar.gz that decompresses past
// the bound is read only that far, and the answer says it stopped early.
func TestIssue3092_ALargeTarGzStopsAtTheBound(t *testing.T) {
	c := connect(t)
	file := tarGz3092(t, false, 10<<20, 10<<20, 10<<20, 10<<20, 10<<20)
	ref := upload3092(c, fmt.Sprintf("zeros-%d.tar.gz", time.Now().UnixNano()), "application/gzip", file, false)
	blocks, text, doc := fetch3092(c, ref)
	archive, _ := doc["archive"].(map[string]any)
	total, _ := archive["total"].(float64)
	if archive["stopped_early"] != true || total < 1 || total >= 5 {
		t.Errorf("archive = %v; want fewer than the 5 members and stopped early", archive)
	}
	if note := asString(doc["note"]); !strings.Contains(note, "or more: the listing stopped before its end") {
		t.Errorf("note = %q", note)
	}
	noBytes3092(t, blocks, text, file)
}

// TestIssue3092_AnotherBinaryAnswersPointers: a file nothing reads answers its
// record and the download pointer, not its bytes.
func TestIssue3092_AnotherBinaryAnswersPointers(t *testing.T) {
	c := connect(t)
	file := append([]byte{0x00, 0x17, 0x42, 0xff}, []byte(marker3092)...)
	ref := upload3092(c, fmt.Sprintf("thing-%d.bin", time.Now().UnixNano()), "application/octet-stream", file, false)
	blocks, text, doc := fetch3092(c, ref)
	if doc["archive"] != nil || asString(doc["body"]) != "" {
		t.Errorf("document = %v", doc)
	}
	noBytes3092(t, blocks, text, file)
	pointers3092(t, doc, ref, false)
}

// TestIssue3092_TextPDFDocxAndPNGAreUnchanged: what a reader reads comes back
// as before.
func TestIssue3092_TextPDFDocxAndPNGAreUnchanged(t *testing.T) {
	c := connect(t)
	stamp := time.Now().UnixNano()

	_, _, doc := fetch3092(c, upload3092(c, fmt.Sprintf("dict-%d.csv", stamp), "text/csv", []byte("column,meaning\ngross_margin_pct,margin\n"), true))
	if !strings.Contains(asString(doc["body"]), "gross_margin_pct") {
		t.Errorf("text body = %q", doc["body"])
	}

	pdf, err := os.ReadFile("../../internal/docread/testdata/objstream.pdf")
	if err != nil {
		t.Fatal(err)
	}
	_, _, doc = fetch3092(c, upload3092(c, fmt.Sprintf("report-%d.pdf", stamp), "application/pdf", pdf, false))
	if !strings.Contains(asString(doc["body"]), "Quarterly revenue summary") {
		t.Errorf("PDF body = %q", doc["body"])
	}

	docx := docx3092(t)
	_, _, doc = fetch3092(c, upload3092(c, fmt.Sprintf("memo-%d.docx", stamp), "application/zip", docx, false))
	if body := asString(doc["body"]); !strings.Contains(body, "Word document") || !strings.Contains(body, "Quarterly memo") || doc["archive"] != nil {
		t.Errorf("a docx stored as application/zip: body %q, archive %v", body, doc["archive"])
	}

	png := issue1657PNG()
	blocks, _, _ := fetch3092(c, upload3092(c, fmt.Sprintf("chart-%d.png", stamp), "image/png", png, false))
	found := false
	for _, b := range blocks {
		if img, ok := b.(*mcp.ImageContent); ok && bytes.Equal(img.Data, png) {
			found = true
		}
	}
	if !found {
		t.Errorf("the PNG came back as %s; want an image block", blockKinds(blocks))
	}
}

// TestIssue3092_TheFetchDescriptionSaysWhatAnArchiveReturns: the tool's own
// description names the listing and the pointers.
func TestIssue3092_TheFetchDescriptionSaysWhatAnArchiveReturns(t *testing.T) {
	c := connect(t)
	tools, err := c.session.ListTools(c.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "fetch" {
			continue
		}
		raw := asJSON(tool.InputSchema) + tool.Description
		for _, want := range []string{"An archive (zip, tar, tar.gz) comes back as its record and its members", "action=download_link", "action=extract", "without its bytes"} {
			if !strings.Contains(raw, want) {
				t.Errorf("the fetch description lacks %q", want)
			}
		}
		return
	}
	t.Fatal("fetch is not registered")
}

// docx3092 is a minimal Word document: the OOXML content-type part and a body.
func docx3092(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, part := range [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types/>`},
		{"word/document.xml", `<?xml version="1.0" encoding="UTF-8"?><document><body><t>Quarterly memo</t></body></document>`},
	} {
		w, err := zw.Create(part[0])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(part[1]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
