package resourceupload

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

const pngPrefix = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

func TestLinkTypes(t *testing.T) {
	got, err := linkTypes(IssueRequest{ContentTypes: []string{"image/png", " Image/SVG+XML", "image/png"}})
	if err != nil || strings.Join(got, ",") != "image/png,image/svg+xml" {
		t.Fatalf("linkTypes = %v, %v", got, err)
	}
	if got, err := linkTypes(IssueRequest{ContentType: "text/csv"}); err != nil || got != nil {
		t.Errorf("a single type = %v, %v, want no list", got, err)
	}
	refused := []IssueRequest{
		{ContentType: "text/csv", ContentTypes: []string{"text/csv"}},
		{ContentTypes: []string{"  "}},
		{ContentTypes: []string{"application/x-msdownload"}},
		{ContentTypes: make([]string, maxContentTypes+1)},
	}
	for _, in := range refused {
		if _, err := linkTypes(in); err == nil {
			t.Errorf("linkTypes(%+v) accepted", in)
		}
	}
}

func TestLinkFileType(t *testing.T) {
	listed := func(name string) *link {
		return &link{Filename: name, ContentTypes: []string{"image/png", "image/svg+xml"}}
	}

	t.Run("a single-type link detects as before", func(t *testing.T) {
		l := &link{Filename: "data.csv", ContentType: "text/csv"}
		mime, declared, err := linkFileType(l, "application/zip", []byte("a,b\n"))
		if err != nil || mime != "text/csv" || declared != "text/csv" {
			t.Errorf("= %q %q %v", mime, declared, err)
		}
	})

	t.Run("a listed stated type is used", func(t *testing.T) {
		mime, declared, err := linkFileType(listed("logo.svg"), "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
		if err != nil || mime != "image/svg+xml" || declared != "image/svg+xml" {
			t.Errorf("= %q %q %v", mime, declared, err)
		}
	})

	t.Run("a generic stated type is detected and must be listed", func(t *testing.T) {
		mime, declared, err := linkFileType(listed("photo.png"), "application/octet-stream", []byte(pngPrefix))
		if err != nil || mime != "image/png" || declared != "" {
			t.Errorf("= %q %q %v", mime, declared, err)
		}
	})

	t.Run("a stated type off the list is refused with the list", func(t *testing.T) {
		_, _, err := linkFileType(listed("page.html"), "text/html", []byte("<html>"))
		if !errors.Is(err, ErrTypeNotListed) || !strings.Contains(err.Error(), "image/png, image/svg+xml") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("a detected type off the list is refused", func(t *testing.T) {
		_, _, err := linkFileType(listed("page.html"), "", []byte("<!DOCTYPE html><html>"))
		if !errors.Is(err, ErrTypeNotListed) {
			t.Errorf("err = %v", err)
		}
	})
}

// TestUpload_TypeList: a link issued for a list files each PUT under the type
// it states when that type is listed, answers 415 naming the list for one that
// is not, and records the name the file was given beside its address (#3025,
// #3026).
func TestUpload_TypeList(t *testing.T) {
	f := newService()
	svc, w := f.svc, f.w
	in := IssueRequest{
		Scope: resource.ScopeUser, ScopeID: "u-1", Path: "art", MaxBytes: 1000, MaxFiles: 3,
		ContentTypes: []string{"image/png", "image/svg+xml"},
	}
	issued, err := svc.Issue(context.Background(), in, person, "u-1")
	require.NoError(t, err)
	tok := tokenOf(t, issued.URL)

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"></svg>`)
	_, _, err = svc.UploadAs(context.Background(), tok, "Logo.svg",
		Put{Body: bytes.NewReader(svg), Declared: int64(len(svg)), Sent: "image/svg+xml"})
	require.NoError(t, err)
	require.Len(t, w.created, 1)
	assert.Equal(t, "image/svg+xml", w.created[0].MIMEType)
	assert.Equal(t, "logo.svg", w.created[0].Filename)
	assert.Equal(t, "Logo.svg", w.created[0].OriginalFilename)

	mux := http.NewServeMux()
	svc.Mount(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPut,
		strings.TrimPrefix(issued.URL, "https://platform.example.com")+"/page.html", bytes.NewReader([]byte("<html></html>")))
	req.Header.Set("Content-Type", "text/html")
	mux.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
	assert.Contains(t, rec.Body.String(), "image/png, image/svg+xml")
	assert.NotContains(t, rec.Body.String(), ErrTypeNotListed.Error())
	assert.Len(t, w.created, 1, "nothing was filed")
}

// TestIssue_RecordsTheGivenName: a link issued for a name keeps the name as
// given beside the address it files under (#3026).
func TestIssue_RecordsTheGivenName(t *testing.T) {
	f := newService()
	in := request(100)
	in.Filename = "Site.ZIP"
	issued, err := f.svc.Issue(context.Background(), in, person, "u-1")
	require.NoError(t, err)
	_, _, err = f.svc.Upload(context.Background(), tokenOf(t, issued.URL), "", bytes.NewReader(zipBytes(50)), 50)
	require.NoError(t, err)
	require.Len(t, f.w.created, 1)
	assert.Equal(t, "site.zip", f.w.created[0].Filename)
	assert.Equal(t, "Site.ZIP", f.w.created[0].OriginalFilename)
}
