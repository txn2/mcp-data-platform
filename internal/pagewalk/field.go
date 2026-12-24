package pagewalk

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The response field a walk reads its next page from when the caller names it
// (paginate.cursor_field, #3566), and the note on one nobody named.

// lookupField is the value at a field path of a page body, and whether the
// page carries it. A field whose own name is the whole path ("@odata.nextLink")
// is found before its dotted parts.
func lookupField(body any, name string) (any, bool) {
	obj, ok := body.(map[string]any)
	if !ok {
		return nil, false
	}
	return bodyField(obj, fieldPath(obj, name))
}

// fieldSignal is the next page the named field gives, nil when the field is
// absent or holds nothing, and whether the page carries it. The field decides
// alone: neither a Link header nor a field of another name is read beside it.
func fieldSignal(body any, name string) (sig *PaginationInfo, present bool, err error) {
	raw, ok := lookupField(body, name)
	if !ok {
		return nil, false, nil
	}
	switch raw.(type) {
	case map[string]any, []any:
		return nil, true, fmt.Errorf("apigateway: paginate.cursor_field %q is not one value: name the field inside it that holds the cursor", name)
	case bool:
		return nil, true, fmt.Errorf("apigateway: paginate.cursor_field %q is true or false, which is no cursor: name the field that holds the cursor", name)
	}
	val := stringifyCursor(raw)
	if val == "" {
		return nil, true, nil
	}
	return signalOf(name, raw, val), true, nil
}

// signalOf is the signal a body field gives: a URL is followed, and anything
// else is a cursor.
func signalOf(name string, raw any, val string) *PaginationInfo {
	info := &PaginationInfo{HasMore: true, Source: "body:" + name}
	if isURLLikeCursor(name, val) {
		info.NextURL = val
		return info
	}
	info.NextCursor, info.numeric = val, isNumeric(raw)
	return info
}

// isNumeric reports whether a decoded value was a number in the body.
func isNumeric(v any) bool {
	switch v.(type) {
	case float64, json.Number:
		return true
	}
	return false
}

// neverPresentNote says that no page carried the named field: one page of a
// collection that has one, or a path the response does not have.
func neverPresentNote(name string, pages int) string {
	return fmt.Sprintf("No page had the field %q that paginate.cursor_field names, so the walk ended after page %d. "+
		"If the collection has more, the path is wrong: a nested field is written with dots, from the top of the body.", name, pages)
}

// unfollowedNote names a field of a page body that looks like the way to the
// next page and that nothing read, "" when there is none. It names the field
// and never its value. cursorParam is the parameter the caller said a cursor
// is sent back as, and sent the value it had on this page's request: a field
// repeating that is the API saying where it is, not where to go.
func unfollowedNote(body any, cursorParam, sent string) string {
	obj, ok := body.(map[string]any)
	if !ok {
		return ""
	}
	f := finder{param: plainName(cursorParam[strings.LastIndex(cursorParam, ".")+1:]), sent: sent}
	if slices.Contains(whereNames, f.param) {
		f.param = ""
	}
	name, isURL := f.find(obj, nil, 0)
	if name == "" {
		return ""
	}
	note := fmt.Sprintf("The response has a value in %q, which may be the way to the next page and was not followed. "+
		"If the collection has more, pass paginate with cursor_field %q", name, name)
	if cursorParam == "" && !isURL {
		note += " and cursor_param, the parameter it is sent back as"
	}
	return note + "."
}

// The two names that are both a field and an object holding one.
const (
	nextName = "next"
	pageName = "page"
)

// Names a paging field and the objects that hold one go by, as plainName
// writes them. The names Detect reads at the top level are among them: they
// are nested here, or hold something Detect does not follow.
var (
	nextNames = []string{
		nextName, "nextcursor", "nextpagetoken", "nexttoken", "nextpage", "nexturl", "nextlink", "nexthref",
		"nextoffset", "nextmarker", "endcursor",
	}
	// insideNext are the names a value has inside an object called next.
	insideNext    = []string{"after", "cursor", "href", "url", "link", "token", pageName, "offset"}
	pagingObjects = []string{
		"paging", "pagination", "pageinfo", "meta", "metadata", "links", "responsemetadata", pageName, nextName,
	}
	// whereNames are parameters a response repeats to say which page this is,
	// so a field of the same name is not the way to another.
	whereNames = []string{pageName, "offset", "skip", "start"}
	// saysNoMore are the names under which a page says whether another
	// follows; false beside a cursor means the cursor leads nowhere.
	saysNoMore = []string{"hasmore", "hasnext", "hasnextpage", "morepages"}
)

const (
	// nestedPagingDepth is how many objects deep a paging field is looked for:
	// response.meta.paging.next.after is past it.
	nestedPagingDepth = 3
	// maxNamedField is the longest field name a note repeats.
	maxNamedField = 64
)

// finder looks for a field a walk could have followed.
type finder struct {
	param, sent string
}

// find is the path of the first such field of obj, in name order, and whether
// it holds a URL. A page that says no other follows has none.
func (f finder) find(obj map[string]any, path []string, depth int) (name string, isURL bool) {
	if endsHere(obj) {
		return "", false
	}
	keys := namedKeys(obj)
	for _, k := range keys {
		if val := stringifyCursor(obj[k]); val != "" && !isBool(obj[k]) && f.names(k, path, val) {
			return strings.Join(append(slices.Clone(path), k), "."), isURLLikeCursor(k, val)
		}
	}
	if depth >= nestedPagingDepth {
		return "", false
	}
	return f.findWithin(obj, keys, path, depth+1)
}

// findWithin is find in the objects of obj that a paging field is kept in.
func (f finder) findWithin(obj map[string]any, keys, path []string, depth int) (name string, isURL bool) {
	for _, k := range keys {
		inner, ok := obj[k].(map[string]any)
		if !ok || !slices.Contains(pagingObjects, plainName(k)) {
			continue
		}
		if name, isURL := f.find(inner, append(slices.Clone(path), k), depth); name != "" {
			return name, isURL
		}
	}
	return "", false
}

// isBool reports a field that says whether another page follows, not which.
func isBool(v any) bool {
	_, ok := v.(bool)
	return ok
}

// namedKeys are the keys of obj a path and a note can hold, in order.
func namedKeys(obj map[string]any) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		if k != "" && len(k) <= maxNamedField && !strings.Contains(k, ".") {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// names reports whether a field holding val is called what a way to the next
// page is called: a next-page name, the caller's own cursor parameter unless it
// repeats what was sent, or any cursor name inside an object called next.
func (f finder) names(key string, path []string, val string) bool {
	plain := plainName(key)
	if slices.Contains(nextNames, plain) {
		return true
	}
	if len(path) > 0 && plainName(path[len(path)-1]) == "next" && slices.Contains(insideNext, plain) {
		return true
	}
	return f.param != "" && plain == f.param && val != f.sent
}

// endsHere reports a page that says no other follows it.
func endsHere(obj map[string]any) bool {
	for k, v := range obj {
		if more, ok := v.(bool); ok && !more && slices.Contains(saysNoMore, plainName(k)) {
			return true
		}
	}
	return false
}

// plainName is a field name without its case and separators, so next_cursor,
// nextCursor and next-cursor are one name.
func plainName(name string) string {
	return strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(name))
}

// errCursorRepeats is a page whose cursor is the one its own request was sent
// with: following it reads the same page until max_pages.
var errCursorRepeats = errors.New("apigateway: the response gives the same cursor or link this page was requested with, so the walk would repeat it")
