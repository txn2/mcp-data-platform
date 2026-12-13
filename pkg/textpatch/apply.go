package textpatch

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Apply runs an ordered list of edits against body and returns the patched
// document with a per-edit report and a unified diff of the changed hunks.
//
// Every edit resolves against an in-memory copy and the first failure aborts
// the whole call, so a partially applied patch is never written. Edits apply in
// order against the evolving body, which means a later edit may anchor on text
// an earlier edit introduced.
func Apply(body string, edits []Edit, opts Options) (Result, error) {
	if err := checkEditCount(edits, opts); err != nil {
		return Result{}, err
	}

	current := body
	reports := make([]EditResult, 0, len(edits))
	for i, e := range edits {
		next, report, err := applyOne(current, e, i, opts)
		if err != nil {
			return Result{}, err
		}
		current = next
		reports = append(reports, report)
	}

	if err := checkResultSize(current, opts); err != nil {
		return Result{}, err
	}

	return Result{
		Body:      current,
		Edits:     reports,
		Diff:      UnifiedDiff(body, current, opts.DiffContext),
		SizeBytes: len(current),
		Lines:     CountLines(current),
	}, nil
}

// checkEditCount rejects an empty or oversized edit list.
func checkEditCount(edits []Edit, opts Options) error {
	if len(edits) == 0 {
		return newError(CodeBadEdit, -1,
			"Supply at least one edit in \"edits\".", "no edits supplied")
	}
	limit := opts.MaxEdits
	if limit <= 0 {
		limit = DefaultMaxEdits
	}
	if len(edits) > limit {
		return newError(CodeTooLarge, -1,
			"Split the change into several patch calls.",
			"%d edits exceeds the %d-edit limit", len(edits), limit)
	}
	return nil
}

// checkResultSize rejects a patched body over the caller's size cap.
func checkResultSize(body string, opts Options) error {
	if opts.MaxResultBytes > 0 && len(body) > opts.MaxResultBytes {
		return newError(CodeTooLarge, -1,
			"Reduce the size of the inserted text.",
			"patched content is %d bytes, over the %d-byte maximum", len(body), opts.MaxResultBytes)
	}
	return nil
}

// applyOne dispatches a single edit and reports what it did.
func applyOne(body string, e Edit, index int, opts Options) (string, EditResult, error) {
	if err := e.checkEdit(index); err != nil {
		return "", EditResult{}, err
	}
	switch e.op() {
	case OpAppend:
		return body + e.Text, EditResult{Index: index, Op: OpAppend, Matches: 1, Line: CountLines(body) + 1}, nil
	case OpPrepend:
		return e.Text + body, EditResult{Index: index, Op: OpPrepend, Matches: 1, Line: 1}, nil
	case OpReplaceSection:
		return applyReplaceSection(body, e, index, opts.Syntax)
	case OpReplaceContent:
		return applyReplaceContent(body, e, index, opts.Syntax)
	case OpMoveSection:
		return applyMoveSection(body, e, index, opts.Syntax)
	case OpReplace, OpInsertBefore, OpInsertAfter:
		return applyAnchored(body, e, index, opts)
	default:
		return "", EditResult{}, newError(CodeBadEdit, index,
			"Use one of: replace, insert_before, insert_after, replace_section, replace_content, move_section, append, prepend.",
			"unknown op %q", e.Op)
	}
}

// applyAnchored runs the operations that position text relative to an anchor.
func applyAnchored(body string, e Edit, index int, opts Options) (string, EditResult, error) {
	window, err := editWindow(body, e, index, opts.Syntax)
	if err != nil {
		return "", EditResult{}, err
	}
	ms, err := resolveAnchor(body, window, e, index, opts)
	if err != nil {
		return "", EditResult{}, err
	}

	return rewriteSpans(body, ms, e), EditResult{
		Index:      index,
		Op:         e.op(),
		Matches:    len(ms.spans),
		Normalized: ms.normalized,
		Line:       lineAt(body, ms.spans[0].start),
	}, nil
}

// rewriteSpans replaces every matched span in one forward pass.
//
// The spans are ascending and non-overlapping, so the body is copied once
// rather than once per span: an occurrence:"all" edit over a large document
// costs the length of the document, not the length times the match count.
func rewriteSpans(body string, ms matchSet, e Edit) string {
	var out strings.Builder
	out.Grow(len(body))
	cursor := 0
	for i, s := range ms.spans {
		out.WriteString(body[cursor:s.start])
		out.WriteString(anchoredText(ms, i, e, body[s.start:s.end]))
		cursor = s.end
	}
	out.WriteString(body[cursor:])
	return out.String()
}

// anchoredText renders what one matched span becomes under the edit's
// operation. matched is the original text of the span, kept in place by the
// insert operations.
func anchoredText(ms matchSet, i int, e Edit, matched string) string {
	switch e.op() {
	case OpInsertBefore:
		return e.Text + matched
	case OpInsertAfter:
		return matched + e.Text
	default:
		return ms.replacements[i]
	}
}

// editWindow returns the byte range an anchored edit may search: the named
// section or selector-addressed element when one scopes the edit, otherwise the
// whole body.
func editWindow(body string, e Edit, index int, syntax Syntax) (span, error) {
	if !e.region().hasRegion() {
		return span{start: 0, end: len(body)}, nil
	}
	sec, err := resolveRegion(body, syntax, e.region(), index)
	if err != nil {
		return span{}, err
	}
	return span{start: sec.start, end: sec.end}, nil
}

// locateWindow scopes a locate to the section or selector an edit names, or the
// whole body when it names neither.
func locateWindow(body string, e Edit, syntax Syntax) (span, error) {
	if !e.region().hasRegion() {
		return span{start: 0, end: len(body)}, nil
	}
	sec, err := resolveRegion(body, syntax, e.region(), -1)
	if err != nil {
		return span{}, err
	}
	return span{start: sec.start, end: sec.end}, nil
}

// applyReplaceSection swaps a whole region — a markdown or HTML heading section,
// or a selector-addressed element's balanced span — for the edit's text.
func applyReplaceSection(body string, e Edit, index int, syntax Syntax) (string, EditResult, error) {
	sec, err := requireRegion(body, e, index, syntax)
	if err != nil {
		return "", EditResult{}, err
	}
	text := e.Text
	if syntax == SyntaxMarkdown && text != "" && sec.end < len(body) {
		text += blankLinePad(text, lineBreak(body))
	}
	return body[:sec.start] + text + body[sec.end:], EditResult{
		Index:   index,
		Op:      OpReplaceSection,
		Matches: 1,
		Line:    sec.Line,
	}, nil
}

// applyReplaceContent swaps a selector-addressed element's interior for the
// edit's text, leaving the element's own tags byte-for-byte as written. It is
// selector-only: a heading section has no tag pair bracketing an interior, so
// naming one is a mistake answered with the operation that does apply to it.
func applyReplaceContent(body string, e Edit, index int, syntax Syntax) (string, EditResult, error) {
	if e.Selector == "" {
		return "", EditResult{}, newError(CodeBadEdit, index,
			"Supply \"selector\" naming the element whose content to replace. A heading section has no enclosing tags; use replace_section for one.",
			"replace_content needs a \"selector\"")
	}
	sec, err := resolveRegion(body, syntax, e.region(), index)
	if err != nil {
		return "", EditResult{}, err
	}
	if !sec.hasInner {
		return "", EditResult{}, newError(CodeBadEdit, index,
			"The element is void or self-closing, so it has no interior to hold content. Give it an explicit end tag, or swap the whole element with replace_section.",
			"selector %q resolved to an element with no interior", e.Selector)
	}
	return body[:sec.innerStart] + e.Text + body[sec.innerEnd:], EditResult{
		Index:   index,
		Op:      OpReplaceContent,
		Matches: 1,
		Line:    sec.Line,
	}, nil
}

// applyMoveSection relocates a whole region before or after another heading, or
// to the start or end of the document.
func applyMoveSection(body string, e Edit, index int, syntax Syntax) (string, EditResult, error) {
	sec, err := requireRegion(body, e, index, syntax)
	if err != nil {
		return "", EditResult{}, err
	}
	moved := body[sec.start:sec.end]
	remainder := body[:sec.start] + body[sec.end:]

	dest, err := moveDestination(remainder, e, index, syntax)
	if err != nil {
		return "", EditResult{}, err
	}
	out, at := joinMoved(remainder[:dest], moved, remainder[dest:], syntax)
	return out, EditResult{
		Index:   index,
		Op:      OpMoveSection,
		Matches: 1,
		Line:    lineAt(out, at),
	}, nil
}

// joinMoved puts a moved region between the two parts of the body it goes
// into. In markdown a heading is only a heading at the start of its own line,
// so the region is kept off the text before it when that ends without a line
// break, and a blank line separates it from what follows (#3041).
func joinMoved(before, moved, after string, syntax Syntax) (out string, at int) {
	if syntax == SyntaxMarkdown {
		nl := lineBreak(before + moved + after)
		if before != "" && !strings.HasSuffix(before, newline) {
			before += blankLinePad(before, nl)
		}
		if after != "" {
			moved += blankLinePad(moved, nl)
		}
	}
	return before + moved + after, len(before)
}

// blankLinePad is what must follow text for the next line to come after a
// blank one: nothing when text already ends in a blank line.
func blankLinePad(text, nl string) string {
	tail := text[len(strings.TrimRight(text, " \t\r\n")):]
	missing := max(blankLineBreaks-strings.Count(tail, newline), 0)
	if missing == 0 && !strings.HasSuffix(tail, newline) {
		missing = 1
	}
	return strings.Repeat(nl, missing)
}

// blankLineBreaks is how many line breaks end a paragraph: its own and the
// blank line's.
const blankLineBreaks = 2

// lineBreak is the line break a document is written with.
func lineBreak(body string) string {
	if strings.Contains(body, "\r\n") {
		return "\r\n"
	}
	return newline
}

// requireRegion resolves the region an edit names, rejecting an edit that names
// neither a section nor a selector.
func requireRegion(body string, e Edit, index int, syntax Syntax) (Section, error) {
	if !e.region().hasRegion() {
		return Section{}, newError(CodeBadEdit, index,
			"Supply \"section\" naming the heading, or \"selector\" naming the element, to act on.",
			"%s needs a \"section\" or \"selector\"", e.op())
	}
	return resolveRegion(body, syntax, e.region(), index)
}

// moveDestination resolves where a moved region is reinserted in the body it was
// removed from: before or after another heading, or at the document's start or
// end.
func moveDestination(remainder string, e Edit, index int, syntax Syntax) (int, error) {
	switch {
	case e.Position == PositionStart:
		return 0, nil
	case e.Position == PositionEnd:
		return len(remainder), nil
	case e.Position != "":
		return 0, newError(CodeBadEdit, index,
			"\"position\" must be start or end; use \"before\" or \"after\" to move relative to a heading.",
			"invalid position %q", e.Position)
	case e.Before != "":
		target, err := resolveSectionRegion(remainder, syntax, e.Before, index)
		if err != nil {
			return 0, err
		}
		return target.start, nil
	case e.After != "":
		target, err := resolveSectionRegion(remainder, syntax, e.After, index)
		if err != nil {
			return 0, err
		}
		return target.end, nil
	default:
		return 0, newError(CodeBadEdit, index,
			"Supply \"before\" or \"after\" naming another heading, or \"position\" set to start or end.",
			"move_section needs a destination")
	}
}

// Match is one hit reported by Locate: enough to copy a verbatim anchor out of
// the context window without reading the document.
type Match struct {
	// Line is the 1-based line the match starts on.
	Line int `json:"line"`
	// Offset is the byte offset of the match in the document.
	Offset int `json:"offset"`
	// Section is the heading of the innermost section containing the match,
	// empty when the match sits above the first heading.
	Section string `json:"section,omitempty"`
	// Context is the surrounding text, wide enough to paste into a "find"
	// anchor when the match alone would be ambiguous. Empty when the query
	// asks for whole lines instead.
	Context string `json:"context,omitempty"`
	// Lines are the match's whole lines and the lines around them, with
	// their numbers, when the query sets ContextLines (#3011): a line is
	// copied whole into a patch "find" anchor.
	Lines []Line `json:"lines,omitempty"`
}

// Line is one whole line of a document, without its line break.
type Line struct {
	// Number is the 1-based line number.
	Number int    `json:"number"`
	Text   string `json:"text"`
}

// LocateResult reports every hit for a search, and how many there were in
// total, which is the number that tells an agent whether an anchor is safe.
type LocateResult struct {
	// Count is the number of matches found, up to the match cap. Truncated
	// reports whether the scan or the reported list stopped short.
	Count   int     `json:"count"`
	Matches []Match `json:"matches"`
	// Truncated is true when more hits exist than the reported list carries,
	// either because Limit cut the list or the match cap stopped the scan.
	Truncated bool `json:"truncated,omitempty"`
}

// LocateQuery selects what to search for and how much of each hit to report.
type LocateQuery struct {
	// Find is a literal anchor; Pattern is a regex. Exactly one is required.
	Find    string
	Pattern string
	// Section scopes the search to one section when set; Selector scopes it to
	// one selector-addressed element on an HTML document. Occurrence
	// disambiguates a selector that matches several elements.
	Section    string
	Selector   string
	Occurrence string
	// ContextBytes is how much text to include around each hit; 0 uses
	// DefaultContextBytes.
	ContextBytes int
	// ContextLines, when set, reports each hit as its whole lines plus this
	// many whole lines before and after (0 to MaxContextLines), in place of
	// the byte window (#3011).
	ContextLines *int
	// Limit caps the reported matches; 0 uses DefaultLocateLimit. Count
	// always reports the true total up to the match cap.
	Limit int
}

// Locate defaults.
const (
	// DefaultContextBytes is how much surrounding text a match reports.
	DefaultContextBytes = 160
	// DefaultLocateLimit caps reported matches.
	DefaultLocateLimit = 20
	// MaxContextLines is the most lines a match reports on each side.
	MaxContextLines = 10
)

// Locate finds every occurrence of a literal or regex anchor and reports where
// each one sits, what section encloses it, and a context window wide enough to
// copy verbatim into a patch anchor.
//
// The count is the point: an agent that locates first never hits
// PATCH_AMBIGUOUS, and an agent that wanted to change every occurrence learns
// how many there are before deciding.
func Locate(body string, q LocateQuery, opts Options) (LocateResult, error) {
	e := Edit{Find: q.Find, Pattern: q.Pattern, Section: q.Section, Selector: q.Selector, Occurrence: q.Occurrence}
	if err := validateAnchor(e, -1); err != nil {
		return LocateResult{}, err
	}
	if err := validateContextLines(q.ContextLines); err != nil {
		return LocateResult{}, err
	}
	// The outline answers each match's enclosing heading; the window answers the
	// section or selector scope. Both come from the document's syntax.
	secs := Outline(body, opts.Syntax)
	window, err := locateWindow(body, e, opts.Syntax)
	if err != nil {
		return LocateResult{}, err
	}

	// Locate reports every hit rather than narrowing to one, so it scans
	// directly instead of going through the occurrence selector: an anchor
	// with more hits than the cap is the case an agent most needs answered,
	// not refused.
	matches, _, err := anchorMatches(body[window.start:window.end], e, -1, opts)
	if err != nil {
		return LocateResult{}, err
	}
	capped := len(matches) > maxMatches(opts)
	if capped {
		matches = matches[:maxMatches(opts)]
	}
	spans := shiftSpans(matches, window.start)

	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLocateLimit
	}
	return LocateResult{
		Count:     len(spans),
		Matches:   reportMatches(body, spans[:min(limit, len(spans))], secs, q),
		Truncated: capped || len(spans) > limit,
	}, nil
}

// reportMatches is each span's line, section, and its context: the byte
// window, or its whole lines when the query sets ContextLines.
func reportMatches(body string, spans []span, secs []Section, q LocateQuery) []Match {
	var lines []string
	if q.ContextLines != nil {
		// A final line break ends the last line; it does not start another.
		lines = strings.Split(strings.TrimSuffix(body, newline), newline)
	}
	out := make([]Match, 0, len(spans))
	for _, s := range spans {
		m := Match{Line: lineAt(body, s.start), Offset: s.start, Section: sectionAt(secs, s.start)}
		if lines != nil {
			m.Lines = matchLines(lines, m.Line, lineAt(body, max(s.start, s.end-1)), *q.ContextLines)
		} else {
			m.Context = contextWindow(body, s, q.ContextBytes)
		}
		out = append(out, m)
	}
	return out
}

// validateContextLines refuses a context_lines outside 0 to MaxContextLines.
func validateContextLines(n *int) error {
	if n == nil || (*n >= 0 && *n <= MaxContextLines) {
		return nil
	}
	return newError(CodeBadEdit, -1,
		fmt.Sprintf("Pass context_lines from 0 to %d, or leave it out for a window of context_bytes.", MaxContextLines),
		"context_lines %d is outside 0 to %d", *n, MaxContextLines)
}

// matchLines is the whole lines from first to last (1-based) and around
// lines on each side, within the document.
func matchLines(lines []string, first, last, around int) []Line {
	from, to := max(1, first-around), min(len(lines), last+around)
	out := make([]Line, 0, to-from+1)
	for n := from; n <= to; n++ {
		out = append(out, Line{Number: n, Text: lines[n-1]})
	}
	return out
}

// contextWindow returns the text around a match, expanded to rune boundaries
// so the window is always valid UTF-8.
func contextWindow(body string, s span, width int) string {
	if width <= 0 {
		width = DefaultContextBytes
	}
	pad := width / 2
	start, end := max(0, s.start-pad), min(len(body), s.end+pad)
	for start > 0 && !utf8.RuneStart(body[start]) {
		start--
	}
	for end < len(body) && !utf8.RuneStart(body[end]) {
		end++
	}
	return body[start:end]
}
