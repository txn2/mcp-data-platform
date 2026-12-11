// Package blobsheets answers a content route's request for an Excel
// workbook's sheets (#2952): the sheet list and one page of one sheet as JSON,
// in place of the workbook's bytes. pkg/blobserve calls it through the hook
// Install sets, after the route's own access check, so every content route
// reads workbooks on the access it already has.
package blobsheets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/internal/xlsxread"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
)

// Page sizes for a sheet read: the default, and the most one request takes.
const (
	defaultSheetRows = 200
	maxSheetRows     = 1000
)

// SheetsResponse is a workbook's sheets and one page of one of them.
type SheetsResponse struct {
	Sheets []xlsxread.Sheet `json:"sheets"`
	Page   *SheetPage       `json:"page,omitempty"`
}

// SheetPage is rows of one sheet from one row: the rows holding a value, each
// with its number, and whether rows past the page remain.
type SheetPage struct {
	Sheet   string         `json:"sheet"`
	From    int            `json:"from"`
	Rows    []xlsxread.Row `json:"rows"`
	HasMore bool           `json:"has_more"`
	// Next is the row the next page starts from, 0 when none remains.
	Next int `json:"next"`
}

// sheetsError is the body of a refused sheet read.
type sheetsError struct {
	Error  string   `json:"error"`
	Sheets []string `json:"sheets,omitempty"`
}

// Install makes pkg/blobserve answer a workbook's sheets request with Serve.
func Install() { blobserve.InstallSheets(Serve) }

// Serve answers a sheets request: the sheet list, and a page of the sheet
// named by `sheet` (the first visible sheet when none is named) from `row`,
// `rows` at most. blobserve has set the response's headers.
func Serve(w http.ResponseWriter, r *http.Request, opts blobserve.Options) {
	wb, err := workbookOf(r, opts)
	if err != nil {
		writeSheetsJSON(w, http.StatusUnprocessableEntity, sheetsError{Error: sheetsRefusal(err)})
		return
	}
	q := r.URL.Query()
	name := q.Get("sheet")
	sh := firstVisible(wb)
	if name != "" {
		var ok bool
		if sh, ok = wb.Sheet(name); !ok {
			writeSheetsJSON(w, http.StatusNotFound, sheetsError{Error: "this workbook has no sheet named so", Sheets: wb.Names()})
			return
		}
	}
	out := SheetsResponse{Sheets: wb.Sheets}
	if sh != nil {
		out.Page = page(sh, intParam(q.Get("row"), 1, 1, 1<<20), intParam(q.Get("rows"), defaultSheetRows, 1, maxSheetRows))
	}
	writeSheetsJSON(w, http.StatusOK, out)
}

// sheetsRefusal is what a person reads when a workbook cannot be shown: the
// reader's own sentence for a refusal it names, and nothing a lower layer
// said otherwise.
func sheetsRefusal(err error) string {
	for _, known := range []error{xlsxread.ErrProtected, xlsxread.ErrDamaged, xlsxread.ErrTooLarge} {
		if errors.Is(err, known) {
			return err.Error()
		}
	}
	return xlsxread.ErrDamaged.Error()
}

// page is up to n rows of a sheet from row from.
func page(sh *xlsxread.Sheet, from, n int) *SheetPage {
	rows := sh.From(from, n+1)
	p := &SheetPage{Sheet: sh.Name, From: from, Rows: rows}
	if len(rows) > n {
		p.Rows, p.HasMore, p.Next = rows[:n], true, rows[n].N
	}
	if p.Rows == nil {
		p.Rows = []xlsxread.Row{}
	}
	return p
}

// firstVisible is the sheet a viewer opens on: the first one not hidden, or
// the first when every sheet is hidden.
func firstVisible(wb *xlsxread.Workbook) *xlsxread.Sheet {
	for i := range wb.Sheets {
		if !wb.Sheets[i].Hidden {
			return &wb.Sheets[i]
		}
	}
	if len(wb.Sheets) > 0 {
		return &wb.Sheets[0]
	}
	return nil
}

// intParam reads a bounded integer parameter, def when absent or unreadable.
func intParam(s string, def, lo, hi int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return min(max(n, lo), hi)
}

func writeSheetsJSON(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = wirejson.Encode(w, v)
}

// workbookOf reads the workbook the response describes, from the cache when
// the same version was read already. The cache is keyed by the object's
// validator, after the route authorized this caller for it, so a hit hands a
// caller only a version their route just let them read.
func workbookOf(r *http.Request, opts blobserve.Options) (*xlsxread.Workbook, error) {
	body, err := bodyOf(opts)
	if err != nil {
		return nil, err
	}
	key := opts.ETag
	if key == "" {
		sum := sha256.Sum256(body)
		key = hex.EncodeToString(sum[:])
	}
	if wb, ok := sheetCache.get(key); ok {
		return wb, nil
	}
	wb, err := xlsxread.Read(r.Context(), body, xlsxread.DefaultLimits)
	if err != nil {
		return nil, err //nolint:wrapcheck // the reader's sentences are what the caller is shown
	}
	sheetCache.put(key, wb)
	return wb, nil
}

// bodyOf is the whole object, read from the Source when the route streams
// it, never more than a workbook may be.
func bodyOf(opts blobserve.Options) ([]byte, error) {
	limit := xlsxread.DefaultLimits.MaxFileBytes
	if opts.Source == nil {
		if int64(len(opts.Data)) > limit {
			return nil, xlsxread.ErrTooLarge
		}
		return opts.Data, nil
	}
	if _, err := opts.Source.Seek(0, io.SeekStart); err != nil {
		return nil, xlsxread.ErrDamaged
	}
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(opts.Source, limit+1))
	if err != nil {
		return nil, xlsxread.ErrDamaged
	}
	if n > limit {
		return nil, xlsxread.ErrTooLarge
	}
	return buf.Bytes(), nil
}

// sheetCacheSize is how many read workbooks one process keeps: a viewer
// paging through one workbook reads it once, and a cell budget bounds each.
const sheetCacheSize = 4

// sheetCache holds the most recently read workbooks by validator.
var sheetCache = &workbookCache{}

type workbookCache struct {
	mu      sync.Mutex
	keys    []string
	entries map[string]*xlsxread.Workbook
}

func (c *workbookCache) get(key string) (*xlsxread.Workbook, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	wb, ok := c.entries[key]
	if ok {
		c.touch(key)
	}
	return wb, ok
}

func (c *workbookCache) put(key string, wb *xlsxread.Workbook) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]*xlsxread.Workbook{}
	}
	if _, ok := c.entries[key]; !ok && len(c.keys) >= sheetCacheSize {
		delete(c.entries, c.keys[0])
		c.keys = c.keys[1:]
	}
	c.entries[key] = wb
	c.touch(key)
}

// touch moves key to the most recent end.
func (c *workbookCache) touch(key string) {
	for i, k := range c.keys {
		if k == key {
			c.keys = append(c.keys[:i], c.keys[i+1:]...)
			break
		}
	}
	c.keys = append(c.keys, key)
}
