package liquidblank

import (
	"strings"

	"github.com/osteele/liquid/parser"
)

// The engine compares two strings byte for byte, and a content record holds
// marks where a template writes the characters they stand for (#3080), so
// {% if item.sep == ";" %} never held. Each comparison in if, elsif and unless
// is handed to a filter the renderer registers, which compares the way a mark
// equals its character: x == ";" is read as (x | __same: ";"). A comparison
// with blank or empty is left to the keyword, and one that cannot be taken
// apart is left as written, for the engine to read.

// The case tag compares with the engine's own equality and cannot be replaced,
// so its value and each when value are read through ComparedFilter first:
// {% case x %} is read as {% case x | __compared %}, and {% when ";", y %} as
// {% when (";" | __compared), (y | __compared) %}.

// ComparedFilter names the filter that gives a value as it is compared.
const ComparedFilter = "__compared"

// ComparisonFilters names the filter each comparison is handed to.
var ComparisonFilters = map[string]string{ //nolint:gochecknoglobals // a fixed set
	"==":       "__same",
	"!=":       "__differs",
	"<":        "__before",
	">":        "__after",
	"<=":       "__not_after",
	">=":       "__not_before",
	"contains": "__holds",
}

// Conditions is source with each condition's comparisons to a keyword turned
// to name the keyword first, then every other comparison handed to its filter.
// Text inside raw and comment is left as written, and every line stays where
// it was.
func Conditions(source string) string {
	var out strings.Builder
	quiet := ""
	for _, tok := range parser.Scan(source, parser.SourceLoc{}, nil) {
		text := tok.Source
		if tok.Type == parser.TagTokenType {
			text, quiet = conditionToken(tok, quiet)
		}
		_, _ = out.WriteString(text)
	}
	return out.String()
}

// conditionToken is one tag's source with its condition rewritten, and the end
// tag the scan is waiting for inside raw or comment.
func conditionToken(tok parser.Token, quiet string) (text, waitFor string) {
	text, waitFor = turnToken(tok, quiet)
	if waitFor != "" || tok.Args == "" {
		return text, waitFor
	}
	switch tok.Name {
	case "case":
		return replaceArgs(text, tok.Args, tok.Args+" | "+ComparedFilter), waitFor
	case "when":
		return replaceArgs(text, tok.Args, comparedWhen(tok.Args)), waitFor
	}
	if !conditionTags[tok.Name] {
		return text, waitFor
	}
	args := tok.Args
	if text != tok.Source {
		args = turnCondition(args)
	}
	return replaceArgs(text, args, handComparisons(args)), waitFor
}

// replaceArgs is a tag's source with its arguments replaced.
func replaceArgs(text, args, with string) string {
	if with == args {
		return text
	}
	before, after, found := strings.CutLast(text, args)
	if !found {
		return text
	}
	return before + with + after
}

// comparedWhen is a when tag's values, each read through ComparedFilter; one
// it cannot read is left as written, for the engine to report.
func comparedWhen(args string) string {
	toks, ok := lexCondition(args)
	if !ok || len(toks) == 0 {
		return args
	}
	var b strings.Builder
	from := 0
	for k := 0; k < len(toks); {
		end := operandEnd(toks, k)
		if end == k {
			return args
		}
		_, _ = b.WriteString(args[from:toks[k].from])
		_, _ = b.WriteString("(" + args[toks[k].from:toks[end-1].to] + " | " + ComparedFilter + ")")
		from = toks[end-1].to
		if end == len(toks) {
			break
		}
		if toks[end].text != "," && toks[end].text != "or" {
			return args
		}
		k = end + 1
		if k == len(toks) {
			return args
		}
	}
	_, _ = b.WriteString(args[from:])
	return b.String()
}

// handComparisons is a condition with each comparison handed to its filter.
func handComparisons(cond string) string {
	for range maxTurns {
		toks, ok := lexCondition(cond)
		if !ok {
			return cond
		}
		next, handed := handOne(cond, toks)
		if !handed {
			return cond
		}
		cond = next
	}
	return cond
}

// handOne hands the first comparison it can take apart to its filter.
func handOne(cond string, toks []condToken) (string, bool) {
	for i := 1; i+1 < len(toks); i++ {
		name, ok := ComparisonFilters[toks[i].text]
		if !ok || toks[i].kind == tokOperand {
			continue
		}
		start, end := operandStart(toks, i), operandEnd(toks, i+1)
		if start == i || end == i+1 || inFilter(toks, start) || !endsOperand(toks, end) || keywordOperand(toks, start, i) || keywordOperand(toks, i+1, end) {
			continue
		}
		left := cond[toks[start].from:toks[i-1].to]
		right := cond[toks[i+1].from:toks[end-1].to]
		replaced := cond[toks[start].from:toks[end-1].to]
		handed := "(" + left + " | " + name + ": " + right + ")"
		handed += strings.Repeat("\n", max(strings.Count(replaced, "\n")-strings.Count(handed, "\n"), 0))
		return cond[:toks[start].from] + handed + cond[toks[end-1].to:], true
	}
	return cond, false
}

// keywordOperand reports an operand that is blank or empty alone.
func keywordOperand(toks []condToken, from, to int) bool {
	return to-from == 1 && toks[from].isKeyword()
}

// operandEnd is one past the last token of the operand starting at from: it
// ends at the nearest join, comparison, comma, filter bar or unmatched closing
// bracket.
func operandEnd(toks []condToken, from int) int {
	depth := 0
	for k := from; k < len(toks); k++ {
		switch t := toks[k]; {
		case t.text == "(" || t.text == "[":
			depth++
		case t.text == ")" || t.text == "]":
			if depth == 0 {
				return k
			}
			depth--
		case depth == 0 && t.kind != tokOperand:
			return k
		}
	}
	return len(toks)
}
