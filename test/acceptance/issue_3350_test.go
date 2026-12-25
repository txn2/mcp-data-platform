//go:build integration

package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Acceptance for #3350: a search over every library finds words in the names
// and in the text of files, says where, and tells nobody of files they cannot
// open.
//
// Wire forms: GET /api/v1/portal/resources/list and /{id}/place take q in the
// query.

func TestIssue3350_ASearchFindsNamesForWhoCanOpenThem(t *testing.T) {
	p := newPair3349(t, "3350n")
	word := fmt.Sprintf("quokka%d", time.Now().UnixNano())
	named := file3349(t, p.ann.c, "List "+word, "acc3350", "x\n1\n")
	if got := ids3349(t, p.ann.c.got(files3349+"/list?q="+word)); got != named {
		t.Errorf("the file with the word in its name: %q", got)
	}
	if got := number2588(p.bob.c.got(files3349 + "/list?q=" + word)["total"]); got != 0 {
		t.Errorf("another person finds %d", got)
	}
}

// note3350 is a Markdown file in the caller's own library. The index reads its
// text; of a table of values it reads the details only (#2111).
func note3350(t *testing.T, c *client, content string) string {
	t.Helper()
	out := c.call("manage_resource", map[string]any{
		"action": "create", "filename": "notes.md", "display_name": "Notes", "path": "acc3350", "description": "Acceptance of the file pages.",
		"content": content, "content_type": "text/markdown",
	})
	id, _ := out["resource_id"].(string)
	if id == "" {
		t.Fatalf("creating a file: %v", out)
	}
	t.Cleanup(func() { c.rest(http.MethodDelete, "/api/v1/resources/"+id, http.NoBody) })
	return id
}

// The text of a file is read by the index, so this runs in the embeddings
// environment (test/acceptance/environments.txt).
func TestIssue3350_ASearchFindsWordsInTheTextAndShowsThem(t *testing.T) {
	p := newPair3349(t, "3350")
	word := fmt.Sprintf("quokka%d", time.Now().UnixNano())
	named := file3349(t, p.ann.c, "List "+word, "acc3350", "x\n1\n")
	inside := note3350(t, p.ann.c, "# Notes\n\nThe "+word+" was seen at the lake.\n")
	waitFor(t, "the text of the file to be indexed", func() (bool, string) {
		got := p.ann.c.got(files3349 + "/list?q=" + word)
		if number2588(got["total"]) != 2 {
			return false, asJSON(got)
		}
		if ids3349(t, got) != named+" "+inside {
			t.Errorf("the file with the word in its name comes first: %s", ids3349(t, got))
		}
		found := asJSON(rows(t, got, "items")[1]["found"])
		return strings.Contains(found, word) && strings.Contains(found, `"match":true`), found
	})
	place := p.ann.c.got(files3349 + "/" + inside + "/place?q=" + word)
	if place["previous"] != named || number2588(place["position"]) != 2 {
		t.Errorf("its place in the results: %v", place)
	}
	if got := number2588(p.bob.c.got(files3349 + "/list?q=" + word)["total"]); got != 0 {
		t.Errorf("another person finds %d", got)
	}
}
