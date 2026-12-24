package pagewalk

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// PaginateInput is the optional `paginate` block api_invoke_endpoint and
// api_export share. With it set, the gateway walks the pages of a
// collection inside the one tool call, merging the array Items names
// from every page. How the next page is reached is decided per page from
// the signal the response carries: a next URL is followed, pinned to the
// host the walk started on; a cursor is sent back as the parameter
// CursorParam names; with neither, and PageParam named, that parameter is
// advanced by PageStep until a page has no items. In says whether those
// parameters are in the query or in the JSON request body.
type PaginateInput struct {
	// Items is the key of the array merged across pages ("data", "items",
	// "results", "value"), a dotted path to a nested one ("result.items"),
	// or "$" when the page body is the array. Required: guessing the key
	// is how a merged result silently becomes a list of envelopes.
	Items string `json:"items"`
	// CursorParam is the parameter a body cursor (next_cursor,
	// nextPageToken, ...) is sent back as. A cursor signal on a page that
	// names no CursorParam and no PageParam fails the walk.
	CursorParam string `json:"cursor_param,omitempty"`
	// CursorField is the response field the next page is read from, at the top
	// level or as a dotted path ("paging.next.after"), when it is none of the
	// names Detect knows (#3566). It decides alone: a cursor in it is sent back
	// as CursorParam, a URL in it is followed.
	CursorField string `json:"cursor_field,omitempty"`
	// PageParam is the parameter advanced when a page carries no next signal
	// (?page=N, ?offset=N). Its starting value must be present where In says;
	// the first page is requested exactly as given.
	PageParam string `json:"page_param,omitempty"`
	// PageStep is what PageParam is advanced by per page. 1 (the default)
	// suits ?page=N; the page size suits ?offset=N.
	PageStep int `json:"page_step,omitempty"`
	// MaxPages bounds the walk. 0 means defaultMaxPages; the ceiling is
	// maxMaxPages. Reaching it is reported as stopped_by "max_pages", with
	// the signal for the next page in `pagination`.
	MaxPages int `json:"max_pages,omitempty"`
	// In is where CursorParam and PageParam are: "query" (the default), or
	// "body" for an operation that pages by a field of its JSON request body
	// (#3004), where a dotted name reaches a nested field.
	In string `json:"in,omitempty" enums:"query,body"`
}

// WalkStats is what a walk reports on the output of both tools, and what
// the audit row for the one call carries (the observability the per-call
// loop was keeping). The gateway embeds it as a pointer so a single-page
// call's output carries none of these fields rather than zeros.
type WalkStats struct {
	PagesFetched int    `json:"pages_fetched"`
	ItemsMerged  int    `json:"items_merged"`
	StoppedBy    string `json:"stopped_by"`
	// WalkNote says why a walk that ended may not have read everything (#3566): a
	// cursor_field no page had, or a field that looks like the way to the next
	// page and was not followed. It names fields and never a value.
	WalkNote string `json:"pagination_note,omitempty"`
}

// StoppedBy values. "end" is a page with no next signal or no items,
// "max_pages" the caller's page bound, and "max_bytes" the inline byte
// cap of api_invoke_endpoint (api_export fails past its cap instead, the
// all-or-nothing contract a partial asset would break).
const (
	StoppedByEnd      = "end"
	StoppedByMaxPages = "max_pages"
	StoppedByMaxBytes = "max_bytes"
)

// Bounds on PaginateInput.MaxPages.
const (
	defaultMaxPages = 100
	maxMaxPages     = 10000
)

// itemsRootPath is the Items value meaning "the page body is the array".
const itemsRootPath = "$"

// sourcePageParam is the PaginationInfo.Source a page-parameter step
// reports when a walk stops early and hands back where it would have
// continued.
const sourcePageParam = "page_param"

// normalize validates the block and fills the defaults. The returned copy is
// what the walk runs on; the caller's input is left as it was sent, for audit.
func (p PaginateInput) normalize() (PaginateInput, error) {
	if strings.TrimSpace(p.Items) == "" {
		return p, errors.New("apigateway: paginate.items is required: the key of the array merged across pages, or \"$\" when the page body is the array")
	}
	if p.MaxPages < 0 || p.PageStep < 0 {
		return p, errors.New("apigateway: paginate.max_pages and paginate.page_step must be positive")
	}
	if p.MaxPages == 0 {
		p.MaxPages = defaultMaxPages
	}
	if p.MaxPages > maxMaxPages {
		p.MaxPages = maxMaxPages
	}
	if p.PageStep == 0 {
		p.PageStep = 1
	}
	return p, p.checkNext()
}

// checkNext refuses a block that does not say one way to the next page.
func (p PaginateInput) checkNext() error {
	if p.In != "" && p.In != InQuery && p.In != InBody {
		return fmt.Errorf("apigateway: paginate.in is %q: it is \"query\" or \"body\"", p.In)
	}
	if p.CursorField != "" && p.PageParam != "" {
		return errors.New("apigateway: paginate.cursor_field and paginate.page_param each say how the next page is reached: send one")
	}
	return nil
}

// itemsPath splits Items into the keys walked from the page body to the
// merged array. "$" yields no keys: the body itself is the array.
func (p PaginateInput) itemsPath() []string {
	if p.Items == itemsRootPath {
		return nil
	}
	return strings.Split(p.Items, ".")
}

// checkStart refuses a page parameter with no whole number to start from.
// The value must be present: with no starting value there is nothing to
// advance from, and a guessed 0 or 1 is wrong for half the APIs either way.
func (p PaginateInput) checkStart(addr Address) error {
	if p.PageParam == "" {
		return nil
	}
	at := addr.Param(p.PageParam)
	if at == "" {
		return fmt.Errorf("apigateway: paginate.page_param names %q: %s does not carry it; set the first page's value there", p.PageParam, addr.Place())
	}
	if _, err := strconv.Atoi(at); err != nil {
		return fmt.Errorf("apigateway: paginate.page_param names %q: the value in %s is not an integer: %q", p.PageParam, addr.Place(), at)
	}
	return nil
}

// firstScalar unwraps a repeated query value to its first element so a
// parameter sent once per value still reads as one scalar.
func firstScalar(v any) any {
	if list, ok := v.([]any); ok && len(list) > 0 {
		return list[0]
	}
	return v
}

// ScalarString renders one JSON scalar as the text a wire format carries
// it in. The gateway uses it for query-string assembly and multipart
// field encoding, the walk for reading a page parameter back, so a
// number reaching the upstream reads the same whichever side of the
// request it travels on — notably float64, which the JSON decoder
// produces for every number and which %v would otherwise render in
// exponent form.
func ScalarString(val any) string {
	switch v := val.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, base10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, float64Bits)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// Bound is the page bound a walk runs under, and whether it is the caller's:
// false when max_pages was left unset (the default bound) or set past the
// ceiling (which the ceiling replaces). An export judges a walk stopped at
// its bound by whose bound it was (#2057).
func (p PaginateInput) Bound() (pages int, callerSet bool) {
	switch {
	case p.MaxPages <= 0:
		return defaultMaxPages, false
	case p.MaxPages > maxMaxPages:
		return maxMaxPages, false
	default:
		return p.MaxPages, true
	}
}

// PageBounds is the bound a walk runs under when max_pages is unset, and the
// most max_pages may be, for platform_info to report (#2057).
func PageBounds() (defaultPages, ceiling int) {
	return defaultMaxPages, maxMaxPages
}
