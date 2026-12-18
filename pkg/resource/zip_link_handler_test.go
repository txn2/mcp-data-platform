package resource

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/zipout"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// zipAsked is what the handler asked the minter for.
type zipAsked struct {
	By, Name, Path, Expires string
	Folder                  ScopeFilter
	Files                   []*Resource
	Whole                   bool
}

type zipFixture struct {
	h     *Handler
	store *mockStore
	asked *zipAsked
}

func zipHandler(t *testing.T) *zipFixture {
	t.Helper()
	f := &zipFixture{store: newMockStore()}
	s3 := newMockS3()
	for i, p := range []string{"exports/2026-q3", "exports/2026-q3", "exports/2026-q3/raw", "exports/other"} {
		r := seedResource(f.store, s3, fmt.Sprintf("mine-%d", i), ScopeUser, "user-123", "user-123")
		r.Path, r.Filename = p, fmt.Sprintf("orders-%d.csv", i)
	}
	seedResource(f.store, s3, "theirs", ScopeUser, "someone-else", "someone-else")
	deps := Deps{
		Store: f.store, S3Client: s3, S3Bucket: "b", URIScheme: "mcp",
		ZipLink: func(_ context.Context, by, name string, folder ScopeFilter, path string, files []*Resource, whole bool, expires string) (string, time.Time, error) {
			z := zipAsked{By: by, Name: name, Path: path, Expires: expires, Folder: folder, Files: files, Whole: whole}
			if z.Expires == "2h" {
				return "", time.Time{}, errors.New("expires is single_download or 6h")
			}
			f.asked = &z
			return "https://p.example.com/api/v1/resources/zips/tok/" + z.Name, time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC), nil
		},
	}
	f.h = NewHandler(deps, memberExtractor, nil)
	return f
}

// failingList is a store whose listing fails.
type failingList struct{ *mockStore }

func (failingList) List(context.Context, Filter) ([]Resource, int, error) {
	return nil, 0, errors.New("db down")
}

func postZip(h *Handler, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/resources/zip-links", strings.NewReader(body)))
	return rec
}

// TestHandleZipLink: selected files and a selected folder, with everything
// beneath it, mint one link to a zip named after the folder in view; a file
// the caller cannot download is left out by id, never named.
func TestHandleZipLink(t *testing.T) {
	f := zipHandler(t)
	rec := postZip(f.h, `{"scope":"user","scope_id":"user-123","path":"exports/2026-q3","ids":["mine-0","mine-1","mine-1","theirs","nope"],"folders":["exports/2026-q3/raw"],"expires":"6h"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out zipLinkResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	assert.Equal(t, "https://p.example.com/api/v1/resources/zips/tok/2026-q3.zip", out.URL)
	assert.Equal(t, "2026-q3.zip", out.Name)
	assert.Equal(t, "6h", out.Expires)
	assert.Equal(t, 3, out.Files)
	assert.Equal(t, []zipLeftOut{{ID: "theirs", Reason: msgNotDownloadable}, {ID: "nope", Reason: msgNotDownloadable}}, out.LeftOut)
	assert.NotContains(t, rec.Body.String(), "test.csv", "a refused file's name is never given")
	require.NotNil(t, f.asked)
	assert.Equal(t, ScopeFilter{Scope: ScopeUser, ScopeID: "user-123"}, f.asked.Folder)
	assert.Equal(t, "exports/2026-q3", f.asked.Path)
	assert.Equal(t, "user-123", f.asked.By, "the link records who minted it")

	rec = postZip(f.h, `{"scope":"user","path":"","ids":["mine-3"],"folders":["exports/other"]}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"name":"files.zip"`)
	assert.Contains(t, rec.Body.String(), `"expires":"single_download"`)
	assert.Contains(t, rec.Body.String(), `"left_out":[]`)
	assert.Equal(t, ScopeFilter{Scope: ScopeUser, ScopeID: "user-123"}, f.asked.Folder, "the caller's own library, named without an id")
	assert.Len(t, f.asked.Files, 1, "a file selected and inside a selected folder is in it once")
}

func TestHandleZipLinkRefusals(t *testing.T) {
	f := zipHandler(t)
	for body, want := range map[string]string{
		`not json`: "could not be read",
		`{"scope":"user","scope_id":"user-123","ids":["theirs"]}`:                                      "none of the selected files",
		`{"scope":"user","scope_id":"someone-else","folders":["samples"]}`:                             "cannot read that library",
		`{"scope":"user","scope_id":"user-123","ids":["mine-0"],"expires":"2h"}`:                       "single_download or 6h",
		`{"scope":"user","scope_id":"user-123","path":"exports","folders":["exports"],"expires":"6h"}`: "",
	} {
		rec := postZip(f.h, body)
		if want == "" {
			assert.Equal(t, http.StatusOK, rec.Code, body)
			continue
		}
		assert.Equal(t, http.StatusBadRequest, rec.Code, body)
		assert.Contains(t, rec.Body.String(), want, body)
	}

	s3 := newMockS3()
	for i := range maxZipFiles + 1 {
		seedResource(f.store, s3, fmt.Sprintf("bulk-%d", i), ScopeUser, "user-123", "user-123").Path = "big"
	}
	// A folder holds every file beneath it at any count (#3153): the minter
	// bounds it by bytes, told it is a whole folder.
	rec := postZip(f.h, `{"scope":"user","scope_id":"user-123","folders":["big"]}`)
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, f.asked)
	assert.Len(t, f.asked.Files, maxZipFiles+1)
	assert.True(t, f.asked.Whole, "a selection holding a folder is bounded by bytes")

	// Past the most files a folder zip holds, the folder is refused naming
	// its count, before a link records them.
	for i := maxZipFiles + 1; i <= zipout.MaxFolderFiles; i++ {
		seedResource(f.store, s3, fmt.Sprintf("bulk-%d", i), ScopeUser, "user-123", "user-123").Path = "big"
	}
	f.asked = nil
	rec = postZip(f.h, `{"scope":"user","scope_id":"user-123","folders":["big"]}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "up to 100,000 files beneath its folders. The folder big holds 100001")
	assert.Nil(t, f.asked, "no link is minted")

	ids := make([]string, 0, maxZipFiles+1)
	for i := range maxZipFiles + 1 {
		ids = append(ids, fmt.Sprintf("%q", fmt.Sprintf("bulk-%d", i)))
	}
	rec = postZip(f.h, `{"scope":"user","scope_id":"user-123","ids":[`+strings.Join(ids, ",")+`]}`)
	assert.Contains(t, rec.Body.String(), "up to 1,000 files picked one by one. This selection has 1001")
	rec = postZip(f.h, `{"scope":"user","scope_id":"user-123","ids":["bulk-1","bulk-2"]}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, f.asked.Whole, "files picked one by one keep the file limit")

	failing := NewHandler(Deps{Store: failingList{f.store}, ZipLink: func(context.Context, string, string, ScopeFilter, string, []*Resource, bool, string) (string, time.Time, error) {
		return "", time.Time{}, nil
	}}, memberExtractor, nil)
	rec = postZip(failing, `{"scope":"user","scope_id":"user-123","folders":["exports"]}`)
	assert.Contains(t, rec.Body.String(), "could not be listed")

	h := NewHandler(Deps{Store: f.store}, memberExtractor, nil)
	assert.Equal(t, http.StatusServiceUnavailable, postZip(h, `{}`).Code)
	h = NewHandler(Deps{Store: f.store}, failExtractor, nil)
	assert.Equal(t, http.StatusUnauthorized, postZip(h, `{}`).Code)

	rec = httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/resources/zip-links", bytes.NewReader(make([]byte, maxZipBody+10))))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}
