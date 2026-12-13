package capturehttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

type fake struct {
	asked sitecapture.Request
	actor sitesvc.Actor
	err   error
}

func (f *fake) Capture(_ context.Context, actor sitesvc.Actor, req sitecapture.Request) (*sitecapture.Result, error) {
	f.asked, f.actor = req, actor
	return &sitecapture.Result{Site: req.Site, Image: []byte("hello"), ContentType: "image/png"}, f.err
}

func TestCapture(t *testing.T) {
	f, signedIn := &fake{}, true
	mux := http.NewServeMux()
	Register(mux, Deps{
		Capturer: f,
		Who: func(w http.ResponseWriter, r *http.Request) (sitesvc.Actor, *http.Request, bool) {
			if !signedIn {
				w.WriteHeader(http.StatusUnauthorized)
			}
			return sitesvc.Actor{Email: "pat@example.com"}, r, signedIn
		},
		Fail: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusTeapot) },
	})
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/portal/sites/news/environments/dev/capture", strings.NewReader(body)))
		return rec
	}
	rec := post(`{"path":"/a/","size":"phone","full_page":true}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"image":"data:image/png;base64,aGVsbG8="`)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, sitecapture.Request{Site: "news", Environment: "dev", Path: "/a/", Size: "phone", FullPage: true}, f.asked)
	assert.Equal(t, "pat@example.com", f.actor.Email)

	rec = post(`{"path":"/","color_scheme":"dark","clip_selector":".hero","output_width":400,"format":"webp","quality":70,"steps":[{"click":"#open"},{"action":"fill","selector":"#q","value":"orders"}]}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, sitecapture.Look{
		ColorScheme: "dark", ClipSelector: ".hero", OutputWidth: 400, Format: "webp", Quality: 70,
		Steps: []sitecapture.Step{
			{Action: headless.StepClick, Selector: "#open"},
			{Action: headless.StepFill, Selector: "#q", Value: "orders"},
		},
	}, f.asked.Look)
	assert.NotContains(t, rec.Body.String(), "orders", "the answer never repeats what a step typed")

	assert.Equal(t, http.StatusBadRequest, post(`{`).Code)
	f.err = errors.New("x")
	assert.Equal(t, http.StatusTeapot, post(`{}`).Code)
	signedIn = false
	assert.Equal(t, http.StatusUnauthorized, post(`{}`).Code)
}
