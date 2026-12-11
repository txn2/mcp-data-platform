package blobsheets_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/txn2/mcp-data-platform/internal/blobsheets"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
)

func TestMain(m *testing.M) {
	blobsheets.Install()
	os.Exit(m.Run())
}

const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// sheetsWorkbook has a hidden first sheet and a visible one of 450 rows.
func sheetsWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Lookups")
	_ = f.SetCellValue("Lookups", "A1", "hidden lookup")
	orders, _ := f.NewSheet("Orders")
	f.SetActiveSheet(orders) // the active sheet cannot be hidden
	require.NoError(t, f.SetSheetVisible("Lookups", false))
	for r := 1; r <= 450; r++ {
		_ = f.SetSheetRow("Orders", fmt.Sprintf("A%d", r), &[]any{fmt.Sprintf("order %d", r), r})
	}
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	return buf.Bytes()
}

func sheetsGet(t *testing.T, query string, opts blobserve.Options) (rec *httptest.ResponseRecorder, body map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/content?"+query, http.NoBody)
	rec = httptest.NewRecorder()
	blobserve.Serve(rec, req, opts)
	if rec.Header().Get("Content-Type") == "application/json" {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	}
	return rec, body
}

func TestServe_SheetsReadsAWorkbookAPageAtATime(t *testing.T) {
	data := sheetsWorkbook(t)
	opts := blobserve.Options{Name: "orders.xlsx", ContentType: xlsxType, Data: data}

	rec, body := sheetsGet(t, "sheets", opts)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "private, no-cache", rec.Header().Get("Cache-Control"))
	sheets := as[[]any](t, body["sheets"])
	require.Len(t, sheets, 2)
	assert.Equal(t, true, as[map[string]any](t, sheets[0])["hidden"])
	assert.InDelta(t, 450, as[map[string]any](t, sheets[1])["rows"], 0)
	page := as[map[string]any](t, body["page"])
	assert.Equal(t, "Orders", page["sheet"], "the viewer opens on the first visible sheet")
	assert.Len(t, page["rows"], 200)
	assert.Equal(t, true, page["has_more"])
	assert.InDelta(t, 201, page["next"], 0)

	_, body = sheetsGet(t, "sheets&sheet=Orders&row=401&rows=5000", opts)
	page = as[map[string]any](t, body["page"])
	assert.Len(t, page["rows"], 50, "rows past the sheet's end are not invented; rows is capped")
	assert.Equal(t, false, page["has_more"])
	first := as[map[string]any](t, as[[]any](t, page["rows"])[0])
	assert.InDelta(t, 401, first["n"], 0)
	assert.Equal(t, []any{"order 401", "401"}, first["cells"])

	rec, body = sheetsGet(t, "sheets&sheet=Nope", opts)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, []any{"Lookups", "Orders"}, body["sheets"])
}

func TestServe_SheetsRefusalsAndOtherFiles(t *testing.T) {
	rec, body := sheetsGet(t, "sheets", blobserve.Options{Name: "x.xlsx", ContentType: xlsxType, Data: []byte("PK\x03\x04 not really")})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, body["error"], "damaged or is not an Excel workbook")

	ole := append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 64)...)
	_, body = sheetsGet(t, "sheets", blobserve.Options{Name: "x.xlsx", ContentType: xlsxType, Data: ole})
	assert.Contains(t, body["error"], "protected with a password")

	rec, _ = sheetsGet(t, "sheets", blobserve.Options{Name: "notes.txt", ContentType: "text/plain", Data: []byte("hello")})
	assert.Equal(t, "hello", rec.Body.String(), "a file that is not a workbook is served as itself")

	rec, _ = sheetsGet(t, "", blobserve.Options{Name: "orders.xlsx", ContentType: xlsxType, Data: []byte("bytes")})
	assert.Equal(t, "bytes", rec.Body.String(), "no sheets parameter, the bytes")
}

// A streamed workbook is read through its Source, and a repeat read of the
// same version comes from the cache.
func TestServe_SheetsFromASource(t *testing.T) {
	data := sheetsWorkbook(t)
	reads := 0
	src := blobserve.NewRangeSource(int64(len(data)), func(off, n int64) ([]byte, error) {
		reads++
		end := min(off+n, int64(len(data)))
		return data[off:end], nil
	})
	opts := blobserve.Options{Name: "orders.xlsm", ContentType: "application/octet-stream", Source: src, ETag: `"o-source-test"`}
	rec, body := sheetsGet(t, "sheets", opts)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Len(t, body["sheets"], 2)
	before := reads
	_, _ = sheetsGet(t, "sheets&sheet=Lookups", opts)
	assert.Equal(t, before, reads, "the same version is read once")
}

// as is v as a T, failing the test when it is not one.
func as[T any](t *testing.T, v any) T {
	t.Helper()
	out, ok := v.(T)
	require.True(t, ok, "%v is %T", v, v)
	return out
}
