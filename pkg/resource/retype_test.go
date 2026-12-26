package resource

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const pngHead = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

func retypeFixture(name, body, mime string) (Deps, *Resource, *mockS3) {
	s3 := newMockS3()
	res := &Resource{ID: "r1", Filename: name, MIMEType: mime, S3Key: "k/" + name}
	s3.objects[res.S3Key] = []byte(body)
	return Deps{S3Client: s3, S3Bucket: "b"}, res, s3
}

func TestRetype(t *testing.T) {
	ctx := context.Background()
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"></svg>`

	t.Run("an SVG filed as text/plain becomes image/svg+xml from a ranged read", func(t *testing.T) {
		deps, res, s3 := retypeFixture("logo.svg", svg, "text/plain")
		got, err := retype(ctx, deps, res, " Image/SVG+XML ")
		if err != nil || got != "image/svg+xml" {
			t.Fatalf("Retype = %q, %v", got, err)
		}
		if s3.rangeReads != 1 || s3.wholeReads != 0 {
			t.Errorf("reads: range %d whole %d, want one ranged read", s3.rangeReads, s3.wholeReads)
		}
	})

	t.Run("a type the name and bytes contradict is refused, naming both", func(t *testing.T) {
		deps, res, _ := retypeFixture("photo.png", pngHead, "image/png")
		_, err := retype(ctx, deps, res, "image/svg+xml")
		if !isInvalid(err) || !strings.Contains(err.Error(), "image/png") || !strings.Contains(err.Error(), "stays image/png") {
			t.Fatalf("err = %v, want a validation error naming image/png", err)
		}
	})

	t.Run("not a media type", func(t *testing.T) {
		deps, res, _ := retypeFixture("a.txt", "hi", "text/plain")
		if _, err := retype(ctx, deps, res, "   "); !isInvalid(err) {
			t.Fatalf("err = %v, want a validation error", err)
		}
	})

	t.Run("a denied type is refused as at the door", func(t *testing.T) {
		deps, res, _ := retypeFixture("a.exe", "MZ", "application/octet-stream")
		if _, err := retype(ctx, deps, res, "application/x-msdownload"); !isInvalid(err) {
			t.Fatalf("err = %v, want a validation error", err)
		}
	})

	t.Run("a store with no ranged read reads the file and keeps the head", func(t *testing.T) {
		deps, res, s3 := retypeFixture("logo.svg", svg+strings.Repeat(" ", 1<<20), "text/plain")
		deps.S3Client = newWholeOnly(s3)
		got, err := retype(ctx, deps, res, "image/svg+xml")
		if err != nil || got != "image/svg+xml" || s3.wholeReads != 1 {
			t.Fatalf("Retype = %q, %v (whole reads %d)", got, err, s3.wholeReads)
		}
	})

	t.Run("a missing object is an error, not a validation refusal", func(t *testing.T) {
		deps, res, s3 := retypeFixture("logo.svg", svg, "text/plain")
		delete(s3.objects, res.S3Key)
		_, err := retype(ctx, deps, res, "image/svg+xml")
		if err == nil || isInvalid(err) {
			t.Fatalf("err = %v, want a read error", err)
		}
	})

	t.Run("no blob storage", func(t *testing.T) {
		_, res, _ := retypeFixture("logo.svg", svg, "text/plain")
		if _, err := retype(ctx, Deps{}, res, "image/svg+xml"); err == nil {
			t.Fatal("want an error without blob storage")
		}
	})
}

func patchType(t *testing.T, h *Handler, mime string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(Update{MIMEType: &mime})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPatch, "/api/v1/resources/res-1", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandleUpdate_ContentType(t *testing.T) {
	t.Run("the owner changes the type in place, with no new version", func(t *testing.T) {
		store, s3 := newMockStore(), newMockS3()
		h := newTestHandler(store, s3, okExtractor)
		r := seedResource(store, s3, "res-1", ScopeGlobal, "", "user-123")
		r.MIMEType = "text/plain"
		rec := patchType(t, h, "text/csv")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		if store.resources["res-1"].MIMEType != "text/csv" {
			t.Errorf("mime = %q", store.resources["res-1"].MIMEType)
		}
		if string(s3.objects[r.S3Key]) != "hello,world\n" || len(s3.objects) != 1 {
			t.Error("the bytes were rewritten")
		}
	})

	t.Run("a type the file contradicts is a 400 and nothing changes", func(t *testing.T) {
		store, s3 := newMockStore(), newMockS3()
		h := newTestHandler(store, s3, okExtractor)
		r := seedResource(store, s3, "res-1", ScopeGlobal, "", "user-123")
		s3.objects[r.S3Key] = []byte(pngHead)
		r.Filename, r.MIMEType = "photo.png", "image/png"
		rec := patchType(t, h, "image/svg+xml")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
		}
		if store.resources["res-1"].MIMEType != "image/png" {
			t.Error("the type changed")
		}
	})

	t.Run("a caller who cannot modify the file is refused", func(t *testing.T) {
		store, s3 := newMockStore(), newMockS3()
		other := func(_ *http.Request) (*Claims, error) {
			return &Claims{Sub: "other", Email: "o@example.com", Roles: []string{"analyst"}}, nil
		}
		h := newTestHandler(store, s3, other)
		seedResource(store, s3, "res-1", ScopeGlobal, "", "user-123")
		if rec := patchType(t, h, "text/csv"); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})
}

func TestBuildUpdate_MIMEType(t *testing.T) {
	mime := "image/svg+xml"
	q, args := buildUpdate("r1", "ann@example.com", Update{MIMEType: &mime})
	if !strings.Contains(q, "mime_type = $2") || !strings.Contains(q, "WHERE id = $3") {
		t.Errorf("query = %s", q)
	}
	if len(args) != 3 || args[0] != "ann@example.com" || args[1] != mime || args[2] != "r1" {
		t.Errorf("args = %v", args)
	}
	if !(Update{MIMEType: &mime}).Fields() {
		t.Error("a type change is a field change")
	}
}

func TestGivenName(t *testing.T) {
	cases := []struct{ given, address, want string }{
		{"ETL-Runbook.md", "etl-runbook.md", "ETL-Runbook.md"},
		{"My Report.PDF", "my-report.pdf", "My-Report.PDF"},
		{"../../etc/Passwd", "passwd", "Passwd"},
		{"Other.md", "etl-runbook.md", ""},
		{"  ", "a.md", ""},
		{"Résumé.pdf", "résumé.pdf", "Résumé.pdf"},
	}
	for _, tc := range cases {
		if got := (&NewResource{OriginalFilename: tc.given, Filename: tc.address}).GivenName(); got != tc.want {
			t.Errorf("GivenName(%q at %q) = %q, want %q", tc.given, tc.address, got, tc.want)
		}
	}
}

func TestDownloadName(t *testing.T) {
	if got := (&Resource{Filename: "a.md", OriginalFilename: "A.md"}).DownloadName(); got != "A.md" {
		t.Errorf("got %q", got)
	}
	if got := (&Resource{Filename: "a.md"}).DownloadName(); got != "a.md" {
		t.Errorf("got %q", got)
	}
}
