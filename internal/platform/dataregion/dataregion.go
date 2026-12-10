// Package dataregion splices a script's payload into the data region of a
// published document (#1389): the one element the data-region selector
// resolves, rewritten through the anchored-editing engine, every other byte
// left as the author wrote it.
package dataregion

import (
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// Splice replaces the interior of the document's marked data region
// with the serialized payload, leaving every other byte as the author wrote it.
//
// The edit is the anchored-editing engine's replace_content on the data-region
// selector, never string interpolation, and the selector must resolve to exactly
// one element — the same uniqueness rule every selector edit obeys. A document
// without the region fails the run with the convention spelled out, rather than
// writing anywhere else.
func Splice(name, body, kind string, payload []byte) (string, error) {
	res, err := textpatch.Apply(body, []textpatch.Edit{{
		Op:       textpatch.OpReplaceContent,
		Selector: script.DataRegionSelector,
		Text:     regionContent(kind, payload),
	}}, textpatch.Options{
		// The element grammar is named explicitly rather than derived from the
		// content type, because a markdown dashboard carries its island as a
		// raw-HTML block — legal markdown that the document's own region grammar
		// (headings) cannot address. For html and jsx this is what the content
		// type derives anyway.
		Syntax:         textpatch.SyntaxHTML,
		MaxResultBytes: scriptrun.MaxOutputBytes,
	})
	if err != nil {
		return "", refreshRegionError(name, kind, err)
	}
	// The element grammar knows nothing of markdown fences, so on a markdown
	// document an id="data" written as EXAMPLE text inside a fenced code block
	// would match the selector. A splice that landed inside a fence would
	// rewrite the example and leave the real page unrefreshed while the run
	// reports success, so it is refused with the actual explanation.
	if kind == contenttype.Markdown && inMarkdownFence(body, res.Edits[0].Line) {
		return "", fmt.Errorf("output %q: the only %s match sits inside a fenced code block, which is example text rather than the document's data region; add the island as a raw-HTML block outside any fence",
			name, script.DataRegionSelector)
	}
	return res.Body, nil
}

// inMarkdownFence reports whether the 1-based line falls inside a fenced code
// block. Fences are line-based: a line opening with ``` or ~~~ starts one, and
// only a line opening with the same delimiter ends it, so a ``` line quoted
// inside a ~~~ block stays content.
func inMarkdownFence(body string, line int) bool {
	var fence byte
	for i, l := range strings.Split(body, "\n") {
		t := strings.TrimLeft(l, " \t")
		var delim byte
		switch {
		case strings.HasPrefix(t, "```"):
			delim = '`'
		case strings.HasPrefix(t, "~~~"):
			delim = '~'
		}
		switch {
		case fence == 0 && delim != 0:
			fence = delim
		case fence != 0 && delim == fence:
			fence = 0
		case i+1 == line:
			return fence != 0
		}
	}
	return false
}

// refreshRegionError translates a splice failure into the author's terms: what
// the document is missing and how to mark it, rather than a patch engine code.
func refreshRegionError(name, kind string, err error) error {
	if patchErr, ok := errors.AsType[*textpatch.Error](err); ok {
		switch patchErr.Code {
		case textpatch.CodeSectionNotFound:
			return fmt.Errorf("output %q has no data region: no element matches %s; mark one in the document, conventionally <script type=\"application/json\" id=\"data\">...</script>, and the refresh replaces only its content",
				name, script.DataRegionSelector)
		case textpatch.CodeAmbiguous:
			msg := fmt.Sprintf("output %q marks more than one element as %s; a document has one data region, so give the others different ids",
				name, script.DataRegionSelector)
			// On markdown the extra match is as likely to be example markup
			// quoted in a code fence, which the element grammar cannot tell from
			// the real island — so the author is told what actually collides.
			if kind == contenttype.Markdown {
				msg += " (an id=\"data\" occurrence inside a fenced code block also matches; rewrite the example so it does not carry the real id)"
			}
			return errors.New(msg)
		}
	}
	return fmt.Errorf("refreshing the data region of output %q: %w", name, err)
}

// regionContent renders the payload as the region's interior in the document's
// own grammar.
//
// An HTML island holds the JSON verbatim; the serializer's \u escaping of '<'
// means it can never terminate the enclosing element. A JSX document is a
// module, where bare JSON between tags would parse as a brace expression and
// break the component — so the payload is wrapped as a template-literal
// expression child, escaped so that evaluating the literal yields exactly the
// serialized JSON. Either way the element's rendered text content IS the
// payload, which is what the dashboard's own code reads back.
func regionContent(kind string, payload []byte) string {
	if kind != contenttype.JSX {
		return string(payload)
	}
	return "{`" + templateLiteralEscaper.Replace(string(payload)) + "`}"
}

// templateLiteralEscaper escapes a string for the inside of a JavaScript
// template literal in one pass: evaluating the literal yields the input
// exactly, and none of backslash, backtick, or ${ survives to close the
// literal or open an interpolation.
var templateLiteralEscaper = strings.NewReplacer("\\", "\\\\", "`", "\\`", "${", "\\${")
