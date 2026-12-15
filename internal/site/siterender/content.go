package siterender

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/osteele/liquid/values"

	"github.com/txn2/mcp-data-platform/internal/site/liquidblank"
	"github.com/txn2/mcp-data-platform/internal/site/siteescape"
)

// Content is what a render takes from outside its release (#2955): records in
// folders that people who do not manage the site may write. Their text never
// becomes code, and their pages take only addresses nothing else answers at. A
// collection that does not exist is empty.
type Content struct {
	// Collections are the folders of _data that are content.
	Collections map[string]bool
	// Taken reports an address that something other than a page answers at.
	Taken func(output string) bool
	// Unread names the content collections a publish checks the release
	// without (#3024). A publish reads no content records, so each is empty
	// there, and a page that fails after reading one says so.
	Unread []string
}

// emptyNote is what a page that failed after reading a content collection a
// publish does not read adds to its message, "" for one that read none.
func (r *run) emptyNote() string {
	if len(r.unreadSeen) == 0 {
		return ""
	}
	names := slices.Sorted(maps.Keys(r.unreadSeen))
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = strconv.Quote(name)
	}
	noun := "collection"
	if len(names) > 1 {
		noun = "collections"
	}
	return fmt.Sprintf(" (content %s %s: content collections are empty while a publish is checked, because the same release is served with each environment's own records; a template must work when a collection is empty, for example {%% if posts.first %%})",
		noun, strings.Join(quoted, ", "))
}

// unreadData is what templates see as site.data.<name> for each collection a
// publish checks without: nothing, as before, its read noted for the message.
func (r *run) unreadData(data sortedMap) {
	if r.opts.Content == nil {
		return
	}
	for _, name := range r.opts.Content.Unread {
		if _, held := r.data[name]; held {
			continue
		}
		data[siteescape.Mark(name)] = lazy(func() any {
			if r.unreadSeen != nil {
				r.unreadSeen[name] = true
			}
			return nil
		})
	}
}

// RecordDir is where a content collection stands in the tree.
func RecordDir(collection string) string { return path.Join(dataDir, collection) }

// CollectionOf is the collection an output's input is of, "" for none.
func CollectionOf(input string) string {
	if name, ok := strings.CutPrefix(input, inputData); ok {
		return name
	}
	rest, ok := strings.CutPrefix(input, dataDir+pathSep)
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, pathSep)
	return name
}

// IsContentRecord reports a path in a content folder that is a record: a file
// of data directly in a collection's folder.
func IsContentRecord(rel string) bool {
	collection, name, ok := strings.Cut(rel, pathSep)
	return ok && collection != "" && !strings.Contains(name, pathSep) && isRecord(name)
}

func (r *run) isContent(collection string) bool {
	return r.opts.Content != nil && r.opts.Content.Collections[collection]
}

// contentFilters replaces the filters that would see through a mark, or make
// text a mark was never put on.
func (e *engine) contentFilters() {
	e.cfg.AddFilter("strip_html", func(s string) string { return tag.ReplaceAllString(siteescape.StripTags(s), "") })
	e.cfg.AddFilter("url_encode", func(s string) string { return url.QueryEscape(siteescape.Plain(s)) })
	e.cfg.AddFilter("url_decode", func(s string) (string, error) {
		out, err := url.QueryUnescape(siteescape.Plain(s))
		if err != nil {
			return "", fmt.Errorf("url_decode: %w", err)
		}
		return siteescape.Mark(out), nil
	})
	// The stock filter reads entities, which a record may hold.
	e.cfg.AddFilter("escape_once", func(s string) string {
		return html.EscapeString(entityRead.ReplaceAllStringFunc(s, html.UnescapeString))
	})
}

var (
	tag        = regexp.MustCompile(`<.*?>`)
	entityRead = regexp.MustCompile(`&(?:amp|lt|gt|quot|#34|#39);`)
)

// marked is a record as templates may hold it when it is content.
func marked(v any) any {
	switch val := v.(type) {
	case string:
		return siteescape.Mark(val)
	case sortedMap:
		out := make(sortedMap, len(val))
		for k, item := range val {
			out[siteescape.Mark(k)] = marked(item)
		}
		return out
	case []any:
		for i := range val {
			val[i] = marked(val[i])
		}
	}
	return v
}

// recordOf is the content record an output is generated from, "" for none.
func (r *run) recordOf(in instance) string {
	if m, ok := in.item.(sortedMap); ok {
		if file := fileOf(m); r.isContent(path.Base(path.Dir(file))) {
			return file
		}
	}
	return ""
}

// fileOf is the file a record was read from, "" for a value that is not one.
func fileOf(record sortedMap) string {
	file, _ := record[recordFile].(string)
	return siteescape.Plain(file)
}

// addressIn is an output's address as templates may hold it: a content record
// may have decided it.
func (r *run) addressIn(p *page, output string) string {
	if r.fromContent(p) {
		return siteescape.Mark(urlOf(output))
	}
	return urlOf(output)
}

// fromContent reports an output whose address a content record may decide.
func (r *run) fromContent(p *page) bool {
	source, _ := p.meta["for_each"].(string)
	return r.isContent(source)
}

// contentLast puts the pages content generates after every other, so that it
// is the record whose address is taken that fails.
func (r *run) contentLast() {
	slices.SortStableFunc(r.pages, func(a, b *page) int {
		switch x, y := r.fromContent(a), r.fromContent(b); {
		case x == y:
			return 0
		case x:
			return 1
		}
		return -1
	})
}

// checkAddress refuses an address a content record may not have: one something
// else answers at, one kept for the site itself, or one whose kind of file its
// page did not name.
func (r *run) checkAddress(p *page, output string) error {
	if !r.fromContent(p) {
		return nil
	}
	ext := path.Ext(output)
	switch {
	case ext != ".html" && !strings.HasSuffix(p.str("permalink"), ext):
		return fmt.Errorf("the address %s ends in %s, which the page's permalink does not name", urlOf(output), ext)
	case !allParts(output, addressPart):
		return fmt.Errorf("the address %s is not one a page can have", urlOf(output))
	case r.inUse(output):
		return fmt.Errorf("the address %s is already in use on this site", urlOf(output))
	}
	return nil
}

func allParts(output string, ok func(string) bool) bool {
	for part := range strings.SplitSeq(output, pathSep) {
		if !ok(part) {
			return false
		}
	}
	return true
}

// addressPart reports a name a content record may give a page or its folder.
func addressPart(part string) bool {
	return part != "" && part[0] != '_' && part[0] != '.' && !strings.ContainsAny(part, "\\\x7f<>\"") &&
		!strings.ContainsFunc(part, func(r rune) bool { return r < ' ' })
}

// inUse reports an address something already answers at.
func (r *run) inUse(output string) bool {
	stem := strings.TrimSuffix(strings.TrimSuffix(output, pathSep+indexFile), ".html")
	for _, name := range []string{output, stem, stem + ".html", stem + pathSep + indexFile} {
		if r.copied[name] || r.outputs[name] != "" {
			return true
		}
	}
	return output == notFoundFile || (r.opts.Content.Taken != nil && r.opts.Content.Taken(output))
}

const notFoundFile = "404.html"

var yamlLine = regexp.MustCompile(`\bline (\d+):`)

// lineOf is the line of a record its error is about, 0 when it does not say.
func lineOf(data []byte, err error) int {
	if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
		return 1 + strings.Count(string(data[:min(int(syntax.Offset), len(data))]), "\n")
	}
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

// A content record holds marks where a template writes the characters they
// stand for (#3080). The filters and comparisons that match text against
// text the template names match a mark with its character; the text they
// return keeps the record's marks, so the page escapes it for where it lands.
// What each stock filter does with a mark is listed in compare_test.go (#3080).

// compared is a value as it is compared: each string's marks as the characters
// they stand for, in lists and mapping keys too. It is never written out.
func compared(v any) any {
	switch val := v.(type) {
	case string:
		return siteescape.Compared(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = compared(item)
		}
		return out
	case []string:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = siteescape.Compared(item)
		}
		return out
	case sortedMap:
		out := make(sortedMap, len(val))
		for k, item := range val {
			out[siteescape.Compared(k)] = compared(item)
		}
		return out
	}
	return v
}

func same(a, b any) bool { return values.Equal(compared(a), compared(b)) }

func before(a, b any) bool { return values.Less(compared(a), compared(b)) }

func holds(a, b any) bool {
	return values.ValueOf(compared(a)).Contains(values.ValueOf(compared(b)))
}

// addComparisons registers the filters liquidblank hands comparisons to.
func (e *engine) addComparisons() {
	f := liquidblank.ComparisonFilters
	e.cfg.AddFilter(f["=="], same)
	e.cfg.AddFilter(f["!="], func(a, b any) bool { return !same(a, b) })
	e.cfg.AddFilter(f["<"], before)
	e.cfg.AddFilter(f[">"], func(a, b any) bool { return before(b, a) })
	e.cfg.AddFilter(f["<="], func(a, b any) bool { return before(a, b) || same(a, b) })
	e.cfg.AddFilter(f[">="], func(a, b any) bool { return before(b, a) || same(a, b) })
	e.cfg.AddFilter(f["contains"], holds)
	e.cfg.AddFilter(liquidblank.ComparedFilter, compared)
}

// addMatching replaces the stock filters that find a template's text in a
// value. replace is metered, so addFilters registers it.
func (e *engine) addMatching() {
	e.cfg.AddFilter("remove", func(s, old string) string { return siteescape.Replace(s, old, "", -1) })
	e.cfg.AddFilter("remove_first", func(s, old string) string { return siteescape.Replace(s, old, "", 1) })
	e.cfg.AddFilter("remove_last", func(s, old string) string { return siteescape.ReplaceLast(s, old, "") })
	e.cfg.AddFilter("replace_first", func(s, old, n string) string { return siteescape.Replace(s, old, n, 1) })
	e.cfg.AddFilter("replace_last", siteescape.ReplaceLast)
	e.cfg.AddFilter("split", split)
	e.cfg.AddFilter("where", where)
	e.cfg.AddFilter("sort", sortBy(false))
	e.cfg.AddFilter("sort_natural", sortBy(true))
	e.cfg.AddFilter("uniq", uniq)
}

// whitespace is what split: " " cuts at, as in the stock filter: every ASCII
// space character, \v included (which RE2's \s leaves out).
var whitespace = regexp.MustCompile(`[\t\n\v\f\r ]+`)

// split is the stock filter matching through marks: a single space cuts at
// any run of whitespace, and empty pieces at the end are dropped.
func split(s, sep string) []string {
	out := siteescape.Split(s, sep)
	if sep == " " {
		out = whitespace.Split(s, -1)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if out == nil {
		return []string{}
	}
	return out
}

// property is an item's value at key, a record's marked key included.
func property(item any, key string) any {
	v := values.ValueOf(item)
	if got := v.PropertyValue(values.ValueOf(key)).Interface(); got != nil {
		return got
	}
	return v.PropertyValue(values.ValueOf(siteescape.Mark(key))).Interface()
}

// noTarget is where's target left out: the one-argument form keeps items whose
// value at key holds.
var noTarget = &struct{}{} //nolint:gochecknoglobals // a sentinel

// where is the stock filter, its key and target matched through marks.
func where(list []any, key string, target func(any) any) []any {
	want := target(noTarget)
	out := []any{}
	for _, item := range list {
		got := property(item, key)
		if want == noTarget {
			if truthy(got) {
				out = append(out, item)
			}
			continue
		}
		if same(got, want) {
			out = append(out, item)
		}
	}
	return out
}

// truthy is whether a value counts as true in the one-argument where:
// present, and not false.
func truthy(v any) bool {
	b, isBool := v.(bool)
	return v != nil && (!isBool || b)
}

// sortBy is the stock sort, or sort_natural, ordering by compared values; an
// item with nothing at key comes first, as in the stock filters (sort_natural
// reads it as empty text).
func sortBy(natural bool) func([]any, any) []any {
	return func(list []any, key any) []any {
		out := slices.Clone(list)
		at := func(item any) any {
			if key != nil {
				item = property(item, siteescape.Plain(stringOf(key)))
			}
			item = compared(item)
			if !natural {
				return item
			}
			s, _ := item.(string)
			if key == nil {
				return strings.ToUpper(s)
			}
			return strings.ToLower(s)
		}
		slices.SortStableFunc(out, func(a, b any) int { return order(at(a), at(b)) })
		return out
	}
}

// order compares two sort keys; an item with no key comes first.
func order(a, b any) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	case values.Less(a, b):
		return -1
	case values.Less(b, a):
		return 1
	}
	return 0
}

func stringOf(v any) string { return fmt.Sprint(v) }

// uniq is the stock filter, two strings the same once compared counted once.
func uniq(list []any) []any {
	out := make([]any, 0, len(list))
	seen := map[any]bool{}
	var kept []any
	for _, item := range list {
		key := compared(item)
		switch {
		case key == nil || reflect.TypeOf(key).Comparable():
			if seen[key] {
				continue
			}
			seen[key] = true
		case slices.ContainsFunc(kept, func(k any) bool { return reflect.DeepEqual(k, key) }):
			continue
		default:
			kept = append(kept, key)
		}
		out = append(out, item)
	}
	return out
}
