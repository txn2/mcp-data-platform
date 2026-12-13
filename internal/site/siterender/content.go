package siterender

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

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
