//go:build integration

package acceptance

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// Acceptance for #3225: the documented platform.read_resource example runs as
// written, and a file's .text is its content as a string: what json.decode
// takes, without a leading byte order mark, and refused for a file that is not
// UTF-8, naming the file, while its .bytes read as they did.
//
// Wire forms: manage_script takes command, name and source as JSON strings and
// args as a JSON object, params as a JSON array of objects; the file a script
// reads is a string, sent as a reference (mcp:resource:<id>) and as an address
// (mcp://...). manage_resource files each through content_base64, a string.

// read3225 reads one file by the parameter ref and hands back fields of it.
const read3225 = `def main():
    """Reads a stored file."""
    f = platform.read_resource(run.params["ref"])
    platform.result({"rate": json.decode(f.text)["rate"], "size": f.size, "bytes": len(f.bytes), "text": type(f.text), "raw": type(f.bytes)})
`

// drafted3225 is the draft of source reading ref.
func drafted3225(t *testing.T, c *client, source, ref string) (draft map[string]any, answer string) {
	t.Helper()
	res, text, err := c.callRaw("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-3225-" + unique1579(), "source": source, "args": map[string]any{"ref": ref},
		"params": []any{map[string]any{"name": "ref", "type": "string", "required": true, "description": "The file to read."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		return map[string]any{}, text
	}
	return c.parse(text), text
}

// TestIssue3225_TheDocumentedExampleRunsAsWritten: the example of
// docs/scripts/text.md, its <id> replaced with a stored photo's, reads it in a
// draft, which stops at the write; a test that answers the write runs the
// script to the end and finds the photo's bytes in what it sent. The page's
// other example, reading a settings file, runs as written too.
func TestIssue3225_TheDocumentedExampleRunsAsWritten(t *testing.T) {
	c := connect(t)
	page, err := os.ReadFile("../../docs/scripts/text.md")
	if err != nil {
		t.Fatal(err)
	}
	example, settings := "", ""
	for _, block := range strings.Split(string(page), "```python\n")[1:] {
		body, _, _ := strings.Cut(block, "```")
		switch {
		case strings.Contains(body, "photo.bytes"):
			example = body
		case strings.Contains(body, "platform.read_resource("):
			settings = body
		}
	}
	png := issue1657PNG()
	photo := binary3196(t, c, "photo.png", "image/png", png)
	source := strings.Replace(example, "<id>", photo.id, 1)
	if source == example {
		t.Fatalf("the page's example names no mcp:resource:<id>: %q", example)
	}
	name := "acc-3225-example-" + unique1579()
	recording := draftStoppedAtWrite1953(t, c, name, source)
	out := c.call("manage_script", map[string]any{"command": "test", "name": name, "source": source + `
def test_sends_the_photo():
    """The copy holds the photo's bytes."""
    testing.replay("` + recording + `")
    testing.answer("manage_resource", {"action": "create"}, testing.sample("manage_resource", "create"))
    main()
    assert.eq(testing.outputs().calls[1].args["content_base64"], "` + base64.StdEncoding.EncodeToString(png) + `")
`})
	if got := firstTest1939(t, out); got["passed"] != true {
		t.Fatalf("the documented example does not run to its end: %v", got)
	}
	stored := binary3196(t, c, "settings.json", "application/json", []byte(`{"rate": 4.25}`))
	draft := c.call("manage_script", map[string]any{
		"command": "run_draft", "name": "acc-3225-settings-" + unique1579(), "source": strings.Replace(settings, "<id>", stored.id, 1),
	})
	if draft["status"] != "succeeded" || draft["result"] == nil {
		t.Errorf("the page's example that reads settings: %v", draft)
	}
}

// TestIssue3225_TextIsWhatJSONDecodeTakes: a stored JSON file, one of them
// starting with a byte order mark, parses from its text, by reference and by
// address; the mark stays in the bytes.
func TestIssue3225_TextIsWhatJSONDecodeTakes(t *testing.T) {
	c := connect(t)
	const settings = `{"rate": 4.25, "town": "Zürich"}`
	for what, data := range map[string]string{"plain": settings, "a byte order mark": "\ufeff" + settings} {
		f := binary3196(t, c, "settings.json", "application/json", []byte(data))
		for _, ref := range []string{"mcp:resource:" + f.id, f.uri} {
			draft, answer := drafted3225(t, c, read3225, ref)
			got := asMap(draft["result"])
			if got["rate"] != 4.25 || got["text"] != "string" || got["raw"] != "bytes" ||
				got["size"] != float64(len(data)) || got["bytes"] != float64(len(data)) {
				t.Errorf("%s, read as %s: %s", what, ref, answer)
			}
		}
	}
}

// TestIssue3225_TextOfAPNGIsRefusedNamingIt: with the file's name, its content
// type and where its content is, and the same file's bytes read whole.
func TestIssue3225_TextOfAPNGIsRefusedNamingIt(t *testing.T) {
	c := connect(t)
	png := issue1657PNG()
	photo := binary3196(t, c, "photo.png", "image/png", png)
	filename := photo.uri[strings.LastIndex(photo.uri, "/")+1:]
	_, answer := drafted3225(t, c, `def main():
    """Reads a photo as text."""
    platform.result(platform.read_resource(run.params["ref"]).text)
`, "mcp:resource:"+photo.id)
	for _, want := range []string{filename, "image/png", "not UTF-8", ".bytes"} {
		if !strings.Contains(answer, want) {
			t.Errorf("the refusal does not say %q: %s", want, answer)
		}
	}
	draft, answer := drafted3225(t, c, `def main():
    """Measures a photo."""
    platform.result(len(platform.read_resource(run.params["ref"]).bytes))
`, "mcp:resource:"+photo.id)
	if draft["status"] != "succeeded" || draft["result"] != float64(len(png)) {
		t.Errorf("the photo's bytes: want %d, got %s", len(png), answer)
	}
}
