package blobserve

import (
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// SheetsParam is the query parameter that asks a content route for an Excel
// workbook's sheets as JSON in place of its bytes (#2952). The portal's
// workbook viewer reads a sheet a page at a time through it, so a workbook is
// never handed to the browser whole. It is answered in Serve, after the
// route's own access check, which is what makes every content route (a
// resource, an asset version, a public share, a site file) read workbooks on
// the access it already has.
const SheetsParam = "sheets"

// SheetsServer writes a workbook's sheets for a SheetsParam request, after
// Serve has set the response's headers.
type SheetsServer func(w http.ResponseWriter, r *http.Request, opts Options)

// sheetsServer is the installed SheetsServer; with none, a workbook is served
// as its bytes.
var sheetsServer atomic.Pointer[SheetsServer] //nolint:gochecknoglobals // the installed reader, set once at startup

// InstallSheets sets what answers a SheetsParam request. The reader lives
// outside this package (internal/blobsheets), which stays free of the
// workbook parser.
func InstallSheets(s SheetsServer) { sheetsServer.Store(&s) }

// serveSheets answers a sheets request with the installed reader, reporting
// false when the request is not one or none is installed.
func serveSheets(w http.ResponseWriter, r *http.Request, opts Options) bool {
	if !wantsSheets(r, opts) {
		return false
	}
	s := sheetsServer.Load()
	if s == nil {
		return false
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", sandboxCSP)
	h.Set("Cache-Control", revalidateCacheControl)
	h.Set("Vary", "Cookie")
	(*s)(w, r, opts)
	return true
}

// wantsSheets reports whether r asks for a workbook's sheets.
func wantsSheets(r *http.Request, opts Options) bool {
	if r.Method != http.MethodGet || !r.URL.Query().Has(SheetsParam) {
		return false
	}
	switch contenttype.Normalize(opts.ContentType) {
	case contenttype.XLSX, contenttype.XLSM:
		return true
	}
	name := strings.ToLower(opts.Name)
	return strings.HasSuffix(name, ".xlsx") || strings.HasSuffix(name, ".xlsm")
}
