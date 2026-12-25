//go:build integration

package acceptance

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// Acceptance for #3365: a version keeps the words of its change whatever letters
// they have, and the page says how many versions a limit would delete.
//
// Wire forms: PUT /api/v1/portal/assets/{id}/content takes the text as its body
// and the words in X-Change-Summary, as they are and percent-encoded; GET
// /versions/keep-preview keep in the query.

func TestIssue3365_AChangeKeepsItsWordsAndALimitSaysWhatItDeletes(t *testing.T) {
	p := newPair3349(t, "3365")
	id := save2507(t, p.ann.c, "Notes")
	for _, sent := range []string{"Second draft", "UTF-8''%D0%A2%D1%80%D0%B5%D1%82%D0%B8%D0%B9"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, p.ann.c.base+assets3354+"/"+id+"/content", strings.NewReader("# "+sent))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+p.ann.key)
		req.Header.Set("Content-Type", "text/markdown")
		req.Header.Set("X-Change-Summary", sent)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		said, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("saving: %d %s", res.StatusCode, said)
		}
	}
	versions := asJSON(p.ann.c.got(assets3354 + "/" + id + "/versions"))
	for _, want := range []string{"Second draft", "Третий"} {
		if !strings.Contains(versions, want) {
			t.Errorf("the versions do not say %q: %s", want, versions)
		}
	}
	if got := p.ann.c.got(assets3354 + "/" + id + "/versions/keep-preview?keep=1"); number2588(got["deletes"]) != 2 {
		t.Errorf("keeping one of three deletes two: %s", asJSON(got))
	}
	if status, _ := p.bob.c.rest(http.MethodGet, assets3354+"/"+id+"/versions/keep-preview?keep=1", http.NoBody); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("somebody else is answered %d", status)
	}
}
