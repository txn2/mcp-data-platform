package assetwire

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/filelist"
)

// Recording the opening of a file is a POST, but whether the person may open
// the file is a question of reading: Resources refuses a POST to a person who
// only views, and the opening of a file shared with them was not kept (#3654).
func TestOpeningAFileIsAskedAsAReading(t *testing.T) {
	asked := ""
	k := &kinds{fileCaller: func(r *http.Request, _ *access.User) (filelist.Caller, error) {
		asked = r.Method
		return filelist.Caller{}, nil
	}}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/portal/recents", http.NoBody)
	opener, ok := k.of(r).(*openings)
	if !ok {
		t.Fatal("the rules of a request are not those of the sections")
	}
	if _, err := opener.fileCaller(opener.r, nil); err != nil || asked != http.MethodGet {
		t.Errorf("Resources is asked with %q, %v", asked, err)
	}
	if r.Method != http.MethodPost {
		t.Errorf("the request itself became a %s", r.Method)
	}
}
