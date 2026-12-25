package eprun

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/filescan/filescantest"
)

// scannedForm is the photo form with its file field scanned.
var scannedForm = strings.Replace(photoForm, `"max_files": 2,`, `"max_files": 2, "scan": True,`, 1)

var infectedPNG = append(append([]byte{}, pngFile...), filescantest.Marker...)

// scanStored is what a fixture's form stored.
type scanStored struct {
	*library
	*deliveries
}

// scanFixture is the photo form's fixture with its file field scanned by the
// clamd at addr, and what it stored.
func scanFixture(t *testing.T, source, addr string) (f *fixture, token string, stored scanStored) {
	t.Helper()
	lib, d := &library{}, &deliveries{}
	f, now := photoFixture(t, &epcollect.Collector{Sources: formSource{found: true}, Writer: d, Files: lib, MaxFileBytes: limitOf(1 << 20)})
	f.scripts.save(source)
	f.bindings.touch("orders")
	f.runner.Scanner = filescan.New(nil, filescan.Config{Address: addr, MaxBytes: 2048})
	_, token = showForm(t, f, nil)
	*now = now.Add(5 * time.Second)
	return f, token, scanStored{library: lib, deliveries: d}
}

func TestScan_AFileThatIsNotCleanRefusesTheSubmission(t *testing.T) {
	for name, tc := range map[string]struct {
		addr   string
		data   []byte
		told   string
		reason string
		kept   string
	}{
		"infected":     {filescantest.Start(t, filescantest.Detecting), infectedPNG, "was refused, because a virus was found in it.", "virus", "the file is infected: Test.File"},
		"scanner down": {filescantest.Down(t), pngFile, "could not be checked for viruses. Try again later.", "unchecked", "the file scanner could not be reached"},
		"too large":    {filescantest.Start(t, filescantest.Detecting), append(append([]byte{}, pngFile...), make([]byte, 3000)...), "is too large to be checked for viruses.", "too_large_to_check", "larger than the file scanner takes"},
	} {
		t.Run(name, func(t *testing.T) {
			f, token, stored := scanFixture(t, scannedForm, tc.addr)
			ct, body := multipartSubmission(t, token, "Ana", map[string][]byte{"my logo.png": tc.data})
			resp, out := postMultipart(t, f, ct, body)
			require.Equal(t, http.StatusUnprocessableEntity, resp.Status, string(resp.Body))
			assert.Equal(t, map[string]any{"photos": `"my logo.png" ` + tc.told}, out["errors"])
			assert.Equal(t, map[string]any{"photos": []any{map[string]any{"index": 0.0, "name": "my logo.png", "reason": tc.reason}}}, out["files"], "the page marks the file itself (#3534)")
			assert.NotContains(t, string(resp.Body), "Test.File", "a submitter is not told the signature")
			assert.Empty(t, stored.saved, "a refused file is not stored")
			assert.Empty(t, stored.events, "and neither is its submission")

			require.Len(t, f.bindings.failures, 1, "the form's history keeps the refusal")
			kept := f.bindings.failures[0]
			assert.Equal(t, http.StatusUnprocessableEntity, kept.Status)
			assert.Contains(t, kept.Error, `file field "photos": `)
			assert.Contains(t, kept.Error, tc.kept)
			for _, never := range []string{filescantest.Marker, "PNG", "logo", tc.addr} {
				assert.NotContains(t, kept.Error, never)
			}
		})
	}
}

func TestScan_ACleanFileIsAccepted(t *testing.T) {
	f, token, stored := scanFixture(t, scannedForm, filescantest.Start(t, filescantest.Detecting))
	ct, body := multipartSubmission(t, token, "Ana", map[string][]byte{"logo.png": pngFile})
	resp, _ := postMultipart(t, f, ct, body)
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	assert.Contains(t, stored.saved, "logo.png")
	assert.Len(t, stored.events, 1)
	assert.Empty(t, f.bindings.failures)
}

// A form that does not ask for a scan, and one on a deployment with no
// scanner, take a file as they did before there was one.
func TestScan_WhatIsNotScanned(t *testing.T) {
	for name, tc := range map[string]struct{ source, addr string }{
		"a field that asks for none": {photoForm, filescantest.Start(t, filescantest.Detecting)},
		"no scanner set":             {scannedForm, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f, token, stored := scanFixture(t, tc.source, tc.addr)
			ct, body := multipartSubmission(t, token, "Ana", map[string][]byte{"logo.png": infectedPNG})
			resp, _ := postMultipart(t, f, ct, body)
			require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
			assert.Contains(t, stored.saved, "logo.png")
		})
	}
}

// A preview refuses what its endpoint would, and tells its author why.
func TestServePreview_Scans(t *testing.T) {
	f, _, _ := scanFixture(t, scannedForm, filescantest.Start(t, filescantest.Detecting))
	p := Preview{ID: "fp1", Script: f.scripts.sc, Version: 1, Source: scannedForm, Exec: starlarkExec(t, scannedForm)}
	resp, err := f.runner.ServePreview(t.Context(), p, Request{Method: "GET"})
	require.NoError(t, err)
	token, _ := decode(t, resp.Body)["form_token"].(string)
	shown := f.runner.Now()
	f.runner.Now = func() time.Time { return shown.Add(5 * time.Second) }
	ct, body := multipartSubmission(t, token, "Ana", map[string][]byte{"logo.png": infectedPNG})
	resp, err = f.runner.ServePreview(t.Context(), p, Request{Method: "POST", Header: http.Header{"Content-Type": {ct}}, Body: body})
	require.ErrorContains(t, err, "the file is infected: Test.File")
	assert.Equal(t, http.StatusUnprocessableEntity, resp.Status)
	assert.Empty(t, f.bindings.failures, "a preview records nothing")
}

// platform.scan in a request's handler asks the deployment's scanner.
func TestScan_InAHandler(t *testing.T) {
	f := newFixture(t, `def handle(req):
    """The verdict on the body."""
    return {"json": platform.scan(req["body"])}
`)
	f.runner.Scanner = filescan.New(nil, filescan.Config{Address: filescantest.Start(t, filescantest.Detecting)})
	resp := f.serve(t, Request{Method: "POST", Body: []byte("\x00\xff" + filescantest.Marker)})
	require.Equal(t, http.StatusOK, resp.Status, string(resp.Body))
	assert.Equal(t, map[string]any{"verdict": "infected", "signature": "Test.File", "message": ""}, decode(t, resp.Body))
}
