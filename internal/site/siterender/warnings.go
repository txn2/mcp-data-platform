package siterender

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/editdist"
)

// maxWarnings is how many warnings one render reports.
const maxWarnings = 50

// Warning is one thing in a tree that does nothing (#2960): the site renders,
// and some part of a page is silently empty.
type Warning struct {
	File    string `json:"file" example:"_layouts/base.html"`
	Line    int    `json:"line,omitempty" example:"12"`
	Message string `json:"message" example:"site.data.baners is empty: the site has no folder _data/baners"`
}

var (
	liquidMarkup = regexp.MustCompile(`(?s)\{\{.*?\}\}|\{%.*?%\}`)
	// rawOrComment is what Liquid does not run.
	rawOrComment = regexp.MustCompile(`(?s)\{%-?\s*raw\s*-?%\}.*?\{%-?\s*endraw\s*-?%\}|\{%-?\s*comment\s*-?%\}.*?\{%-?\s*endcomment\s*-?%\}`)
	// dataRead is a read of site.data.<name> or site.data["<name>"]; a quoted
	// string is matched first so that one is never read as code.
	dataRead = regexp.MustCompile(`(?:^|[^\w.\-"'])site\.data(?:\.([\w-]+)|\[\s*(?:"([^"]*)"|'([^']*)')\s*\])|"[^"]*"|'[^']*'`)
)

// warnings are what the tree holds that nothing reads, and what its templates
// read that it does not hold.
func (r *run) warnings() []Warning {
	if !r.liquid {
		return nil
	}
	out := append(slices.Clone(r.clashes), r.unrendered...)
	if out == nil {
		out = []Warning{}
	}
	for _, name := range r.strays {
		out = append(out, strayRecord(name))
	}
	for _, name := range r.templates {
		// What content holds may change after the release does.
		if len(out) >= maxWarnings || r.opts.Content != nil {
			break
		}
		body, err := r.readFile(name)
		if err != nil {
			continue // the render says what is wrong with a file it uses
		}
		out = append(out, r.emptyReads(name, string(body))...)
	}
	return out[:min(len(out), maxWarnings)]
}

// strayRecord is a file directly under _data, where only folders are read.
func strayRecord(name string) Warning {
	ext := strings.ToLower(path.Ext(name))
	if !slices.Contains([]string{extJSON, extYAML, extYAMLShort, extMarkdownShort, extMarkdown}, ext) {
		ext = extJSON
	}
	stem := strings.TrimSuffix(path.Base(name), path.Ext(name))
	return Warning{File: name, Message: fmt.Sprintf(
		"nothing reads this file: site.data.%s is a folder of records, one file each, such as %s/%s/<record>%s", stem, dataDir, stem, ext)}
}

// emptyReads are the reads of site.data.<name> in one template that name no
// folder, each name once per line.
func (r *run) emptyReads(file, body string) []Warning {
	body = rawOrComment.ReplaceAllStringFunc(body, func(s string) string { return strings.Repeat("\n", strings.Count(s, "\n")) })
	out, seen := []Warning{}, map[string]bool{}
	for _, at := range liquidMarkup.FindAllStringIndex(body, -1) {
		for _, m := range dataRead.FindAllStringSubmatchIndex(body[at[0]:at[1]], -1) {
			name := nameRead(body[at[0]:at[1]], m)
			if name == "" || name == "size" || r.data[name] != nil {
				continue
			}
			line := 1 + strings.Count(body[:at[0]+m[1]], "\n")
			if key := fmt.Sprint(line, name); !seen[key] {
				seen[key] = true
				out = append(out, Warning{File: file, Line: line, Message: r.emptyRead(name)})
			}
		}
	}
	return out
}

// nameRead is the name a match of dataRead found in markup.
func nameRead(markup string, m []int) string {
	name := ""
	for g := 2; g < len(m); g += 2 {
		if m[g] >= 0 {
			name = markup[m[g]:m[g+1]]
		}
	}
	return name
}

func (r *run) emptyRead(name string) string {
	msg := fmt.Sprintf("site.data.%s is empty: the site has no folder %s/%s", name, dataDir, name)
	best, bestDist := "", -1
	for _, have := range slices.Sorted(maps.Keys(r.data)) {
		d := editdist.Between(name, have)
		if d <= max(1, len(name)/3) && (bestDist < 0 || d < bestDist) {
			best, bestDist = have, d
		}
	}
	if best != "" {
		msg += fmt.Sprintf("; did you mean site.data.%s?", best)
	}
	return msg
}

// renderFrontMatter is a for_each page's front matter as one output reads it
// (#2977): every string value holding Liquid rendered with the output's item,
// paginator and site, and permalink the address the output is served at. A
// value that does not render fails the output, naming the key.
func (r *run) renderFrontMatter(in instance, output string, vars map[string]any) (sortedMap, error) {
	meta := maps.Clone(in.page.meta)
	if meta == nil {
		meta = sortedMap{}
	}
	for _, key := range slices.Sorted(maps.Keys(meta)) {
		value, ok := meta[key].(string)
		if !ok || key == "permalink" || key == "for_each" || !hasLiquid(value) {
			continue
		}
		rendered, err := r.inline(in.page.src+"#"+key, value, vars)
		if err != nil {
			return nil, fmt.Errorf("front matter %s: %w", key, err)
		}
		meta[key] = rendered
	}
	if _, set := meta["permalink"]; set {
		meta["permalink"] = r.addressIn(in.page, output)
	}
	return meta, nil
}

// hasLiquid reports whether a value holds Liquid markup.
func hasLiquid(v string) bool {
	return strings.Contains(v, "{{") || strings.Contains(v, "{%")
}

// noteUnrendered records an output still holding Liquid markup, which is
// served as written (#2977). A page whose own body holds a raw or comment
// block may mean to show markup, and is left alone.
func (r *run) noteUnrendered(in instance, output string, body []byte) {
	if !r.liquid || len(r.unrendered) >= maxWarnings {
		return
	}
	if !liquidMarkup.Match(body) {
		return
	}
	if src, err := r.pageBody(in.page.src); err == nil && rawOrComment.MatchString(src) {
		return
	}
	r.unrendered = append(r.unrendered, Warning{File: in.page.src, Message: fmt.Sprintf(
		"%s still holds Liquid markup ({{ ... }} or {%% ... %%}), which is served as written: a value it reads holds markup that is not rendered", output)})
}

// noteTaxonomyClash records a for_each over a collection named tags or
// categories while pages also carry that field (#3149): the collection wins,
// so the pages' own values make no page.
func (r *run) noteTaxonomyClash(p *page, field string) {
	if !slices.ContainsFunc(r.pages, func(q *page) bool { _, ok := q.meta[field]; return ok }) {
		return
	}
	w := Warning{File: p.src, Message: fmt.Sprintf(
		"for_each: %[1]s walks the collection %[2]s/%[1]s, not the %[1]s field of the site's pages: a collection named %[1]s wins over the pages' %[1]s. "+
			"To make a page per value of the pages' field, rename the collection; templates read the collection as site.data.%[1]s", field, dataDir)}
	if !slices.Contains(r.clashes, w) {
		r.clashes = append(r.clashes, w)
	}
}
