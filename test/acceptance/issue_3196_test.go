//go:build integration

package acceptance

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"io"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Acceptance for #3196: fetch and every manage_resource action that names one
// file take its mcp:// address as well as its reference, answer with the
// reference, and find a moved file by the address it had. An address the
// caller may not read is answered as one with nothing at it. A deployment that
// writes its references under its own scheme takes its own addresses too.
//
// Wire forms: fetch takes reference, and manage_resource action, reference,
// path, filename, content, content_base64 and content_type, as JSON strings;
// reference is sent as mcp:resource:<id>, as mcp://..., and, in the refscheme
// environment (test/acceptance/environments.txt), as acme:resource:<id> and
// acme://.... references is a JSON array of strings, sent with both forms in
// one call. resources/read takes uri as a string.

// binary3196 files bytes and answers the file.
func binary3196(t *testing.T, c *client, filename, contentType string, data []byte) file3191 {
	t.Helper()
	out := c.call("manage_resource", map[string]any{
		"action": "create", "path": "acceptance/issue-3196", "filename": unique1579() + "-" + filename,
		"display_name": "Acceptance 3196", "description": "Acceptance #3196: a file named by its address.",
		"content_base64": base64.StdEncoding.EncodeToString(data), "content_type": contentType,
	})
	f := file3191{id: asString(out["resource_id"]), uri: asString(out["uri"])}
	if f.id == "" || f.uri == "" {
		t.Fatalf("filing %s: %v", filename, out)
	}
	t.Cleanup(func() { _, _ = c.rest(http.MethodDelete, "/api/v1/resources/"+f.id, http.NoBody) })
	return f
}

// zip3196 is an archive of one member.
func zip3196(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	member, err := w.Create("orders/january.csv")
	if err == nil {
		_, err = io.WriteString(member, "sku,units\nA1,3\n")
	}
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fetched3196 is everything fetch answers for a name, the time it was last read
// aside.
func fetched3196(c *client, ref string) (answer string, parsed map[string]any) {
	c.t.Helper()
	res, text, err := c.callRaw("fetch", map[string]any{"reference": ref, "purpose": "Reading a file by each of its names (acceptance 3196)."})
	if err != nil || res.IsError {
		c.t.Fatalf("fetch %s: %v %s", ref, err, text)
	}
	blocks := make([]string, 0, len(res.Content))
	for _, b := range res.Content {
		blocks = append(blocks, asJSON(b))
	}
	return lastRead3196.ReplaceAllString(strings.Join(blocks, "\n"), ""), c.parse(text)
}

// lastRead3196 is the read stamp a fetch moves, in the quoted JSON of a block.
var lastRead3196 = regexp.MustCompile(`(\\n *)?\\"last_read_at\\": *\\"[^"]*\\",?`)

// feedbackAsk3196 is the sentence the platform ends a session's later refusals
// with, whatever they refuse.
var feedbackAsk3196 = regexp.MustCompile(`(?s) If the (platform cannot do what|tool, parameter or action) you need.*$`)

// act3196 is one manage_resource action on a name, refused or not, with the
// name taken out of what it says.
func act3196(c *client, action, name string, args map[string]any) (refused bool, said string, out map[string]any) {
	c.t.Helper()
	sent := map[string]any{"action": action, "reference": name}
	maps.Copy(sent, args)
	res, text, err := c.callRaw("manage_resource", sent)
	if err != nil {
		c.t.Fatalf("manage_resource %s: %v", action, err)
	}
	if !res.IsError {
		out = c.parse(text)
	}
	return res.IsError, feedbackAsk3196.ReplaceAllString(strings.ReplaceAll(text, name, "<name>"), ""), out
}

// TestIssue3196_FetchReturnsOneDocumentForBothNames: a text, an image and an
// archive are the same document by address and by reference, under the file's
// reference.
func TestIssue3196_FetchReturnsOneDocumentForBothNames(t *testing.T) {
	c := connect(t)
	for what, f := range map[string]file3191{
		"a text":     create3191(t, c, "acc-3196 "+unique1579(), map[string]any{"filename": "note-" + unique1579() + ".txt", "content_type": "text/plain"}),
		"an image":   binary3196(t, c, "chart.png", "image/png", issue1657PNG()),
		"an archive": binary3196(t, c, "orders.zip", "application/zip", zip3196(t)),
	} {
		byReference, _ := fetched3196(c, "mcp:resource:"+f.id)
		byAddress, parsed := fetched3196(c, f.uri)
		if byReference != byAddress {
			t.Errorf("%s: fetch answers the two names differently:\n%s\n%s", what, firstRunes(byReference, 600), firstRunes(byAddress, 600))
		}
		if parsed["found"] != true || parsed["reference"] != "mcp:resource:"+f.id || asMap(parsed["document"])["reference"] != "mcp:resource:"+f.id {
			t.Errorf("%s: fetch by address names %v", what, parsed["reference"])
		}
	}
}

// TestIssue3196_EveryActionTakesAnAddress: get, replace_content, copy,
// download_link and delete act on the file at an address, and answer with its
// reference.
func TestIssue3196_EveryActionTakesAnAddress(t *testing.T) {
	c := connect(t)
	f := create3191(t, c, "The first body.", map[string]any{"filename": "note-" + unique1579() + ".txt", "content_type": "text/plain"})
	ref := "mcp:resource:" + f.id

	got := c.call("manage_resource", map[string]any{"action": "get", "reference": f.uri})
	if got["found"] != true || got["reference"] != ref || asMap(got["resource"])["resource_id"] != f.id {
		t.Errorf("get by address: %v", got)
	}
	replaced := c.call("manage_resource", map[string]any{"action": "replace_content", "reference": f.uri, "content": "The second body."})
	if replaced["reference"] != ref {
		t.Errorf("replace_content by address: %v", replaced)
	}
	if content, refusal := read3191(c, f.uri); content != "The second body." {
		t.Errorf("after replace_content the file holds %q %s", content, refusal)
	}
	copied := copy3192(t, c, map[string]any{"reference": f.uri, "path": "acceptance/issue-3196-copy", "filename": "copy-" + unique1579() + ".txt"})
	if content, refusal := read3191(c, asString(copied["uri"])); content != "The second body." || copied["resource_id"] == f.id {
		t.Errorf("copy by address: %v, holding %q %s", copied, content, refusal)
	}
	link := c.call("manage_resource", map[string]any{"action": "download_link", "reference": f.uri})
	if link["reference"] != ref || asString(link["url"]) == "" {
		t.Fatalf("download_link by address names %v", link["reference"])
	}
	if status, body := anonymousGet(t, asString(link["url"])); status != http.StatusOK || body != "The second body." {
		t.Errorf("the link answered %d %q", status, body)
	}
	if refused, said, _ := act3196(c, "delete", f.uri, nil); refused {
		t.Errorf("delete by address: %s", said)
	}
	if got := c.call("manage_resource", map[string]any{"action": "get", "reference": ref}); got["found"] != false {
		t.Errorf("after delete, get answers %v", got)
	}

	text := map[string]any{"filename": "note-" + unique1579() + ".txt", "content_type": "text/plain"}
	one := create3191(t, c, "One.", text)
	text["filename"] = "note-" + unique1579() + "-two.txt"
	two := create3191(t, c, "Two.", text)
	out := copy3192(t, c, map[string]any{"references": []string{one.uri, "mcp:resource:" + two.id}, "path": "acceptance/issue-3196-" + unique1579()})
	applied := rows3187(t, out, "applied")
	if len(applied) != 2 || applied[0]["from"] != "mcp:resource:"+one.id || applied[1]["from"] != "mcp:resource:"+two.id {
		t.Errorf("a copy naming one file each way: %v", out)
	}
}

// TestIssue3196_AnEarlierAddressFindsAMovedFile: both tools, and
// resources/read, find a moved file by the address it had.
func TestIssue3196_AnEarlierAddressFindsAMovedFile(t *testing.T) {
	c := connect(t)
	f := create3191(t, c, "acc-3196 moved "+unique1579(), map[string]any{"filename": "note-" + unique1579() + ".txt", "content_type": "text/plain"})
	_, said, moved := act3196(c, "move", f.uri, map[string]any{"path": "acceptance/issue-3196-moved-" + unique1579()})
	now := asString(moved["uri"])
	if now == "" || now == f.uri || moved["reference"] != "mcp:resource:"+f.id {
		t.Fatalf("moving by address: %s", said)
	}
	for _, address := range []string{f.uri, now} {
		got := c.call("manage_resource", map[string]any{"action": "get", "reference": address})
		if got["found"] != true || asMap(got["resource"])["uri"] != now {
			t.Errorf("manage_resource get of %s: %v", address, got)
		}
		if answer, parsed := fetched3196(c, address); parsed["reference"] != "mcp:resource:"+f.id || !strings.Contains(answer, f.content) {
			t.Errorf("fetch of %s: %s", address, answer)
		}
		res, err := c.session.ReadResource(c.ctx, &mcp.ReadResourceParams{URI: address})
		if err != nil || len(res.Contents) != 1 || res.Contents[0].Text != f.content {
			t.Errorf("resources/read of %s: %v %v", address, asJSON(res), err)
		}
	}
}

// TestIssue3196_AnUnreadableAddressReadsAsAnAbsentOne: for a person who may not
// read a file, every action and fetch say of its address, and of its
// reference, what they say of one with nothing at it, and change nothing.
func TestIssue3196_AnUnreadableAddressReadsAsAnAbsentOne(t *testing.T) {
	owner, peer := connectAs(t, devOwnerAPIKey), connectAs(t, devPeerAPIKey)
	f := create3191(t, owner, body3191("hidden"), nil)
	// The second name of each pair names nothing.
	for _, pair := range [][2]string{
		{f.uri, f.uri[:strings.LastIndex(f.uri, "/")+1] + "absent-" + unique1579() + ".json"},
		{"mcp:resource:" + f.id, "mcp:resource:" + "0" + unique1579()},
	} {
		for action, args := range map[string]map[string]any{
			"get": nil, "replace_content": {"content": "{}"}, "copy": {"path": "acceptance/issue-3196-taken"},
			"move": {"path": "acceptance/issue-3196-taken"}, "update": {"display_name": "Taken"}, "download_link": nil, "delete": nil,
		} {
			refusedHidden, hidden, got := act3196(peer, action, pair[0], args)
			refusedAbsent, absent, _ := act3196(peer, action, pair[1], args)
			idless := func(s, name string) string {
				return strings.ReplaceAll(s, strings.TrimPrefix(name, "mcp:resource:"), "<id>")
			}
			if refusedHidden != refusedAbsent || idless(hidden, pair[0]) != idless(absent, pair[1]) {
				t.Errorf("%s of a hidden file answers %q, and of an absent one %q", action, hidden, absent)
			}
			if !refusedHidden && got["found"] != false {
				t.Errorf("%s of a hidden file was carried out: %v", action, got)
			}
			noCanary(t, action+"'s answer", []byte(hidden), map[string]string{"hidden file": f.content})
		}
		hidden, parsed := fetched3196(peer, pair[0])
		absent, _ := fetched3196(peer, pair[1])
		if parsed["found"] != false || strings.ReplaceAll(hidden, pair[0], "<name>") != strings.ReplaceAll(absent, pair[1], "<name>") {
			t.Errorf("fetch of a hidden file answers %s, and of an absent one %s", hidden, absent)
		}
	}
	if content, refusal := read3191(owner, f.uri); content != f.content {
		t.Errorf("the file now holds %q %s", content, refusal)
	}
}

// TestIssue3196_TheToolsNameBothForms: the reference parameter of fetch and of
// manage_resource names a reference and an address.
func TestIssue3196_TheToolsNameBothForms(t *testing.T) {
	seen := 0
	for _, tool := range connect(t).tools() {
		if tool.Name != "fetch" && tool.Name != "manage_resource" {
			continue
		}
		seen++
		said := asString(asMap(asMap(asMap(tool.InputSchema)["properties"])["reference"])["description"])
		if !strings.Contains(said, "mcp:resource:") || !strings.Contains(said, "mcp://") {
			t.Errorf("%s's reference says %q", tool.Name, said)
		}
	}
	if seen != 2 {
		t.Errorf("%d of fetch and manage_resource are listed", seen)
	}
}

// TestIssue3196_ADeploymentsOwnScheme: on a stack whose references are written
// under acme, an acme:// address, the mcp:// one, and either reference find the
// same file through both tools and resources/read.
func TestIssue3196_ADeploymentsOwnScheme(t *testing.T) {
	needsScheme2776(t)
	c := connect(t)
	f := create3191(t, c, "acc-3196 scheme "+unique1579(), map[string]any{"filename": "note-" + unique1579() + ".txt", "content_type": "text/plain"})
	if !strings.HasPrefix(f.uri, scheme2776+"://") {
		t.Fatalf("the create answered %s, not an address under %s://", f.uri, scheme2776)
	}
	ref := scheme2776 + ":resource:" + f.id
	want, _ := fetched3196(c, ref)
	stored := "mcp" + strings.TrimPrefix(f.uri, scheme2776)
	for _, name := range []string{f.uri, stored, "mcp:resource:" + f.id} {
		if got, parsed := fetched3196(c, name); got != want || parsed["reference"] != ref {
			t.Errorf("fetch of %s: %s, want %s", name, got, want)
		}
		if got := c.call("manage_resource", map[string]any{"action": "get", "reference": name}); got["found"] != true || got["reference"] != ref {
			t.Errorf("manage_resource get of %s: %v", name, got)
		}
	}
	for _, address := range []string{f.uri, stored} {
		res, err := c.session.ReadResource(c.ctx, &mcp.ReadResourceParams{URI: address})
		if err != nil || len(res.Contents) != 1 || res.Contents[0].Text != f.content {
			t.Errorf("resources/read of %s: %v %v", address, asJSON(res), err)
		}
	}
}
