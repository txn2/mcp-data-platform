package refscheme

import "slices"

// The tools whose requests or results hold a script's code or report its runs.
const (
	toolManageScript = "manage_script"
	toolRunScript    = "run_script"
)

// scriptCodeArguments are manage_script's arguments that hold a script's code
// or a piece of it: the source, the edits a patch applies, and what a locate
// looks for.
var scriptCodeArguments = []string{"source", "edits", "find", "pattern"}

// scriptCodeResults are the result fields that hold code: the source, the
// content get_content reads, the context, text and lines around a match, and
// the diff of a change. An agent writes its next edit from what these say, so
// one shown under the scheme is an edit that finds nothing (#3222).
var scriptCodeResults = []string{
	"source", "content", "context", "edits", "find", "pattern", "replace", "text", "before", "after", "diff", "lines",
}

// scriptRunResults are the result fields that report what a script did:
// what it printed and returned, the state it saved, its error, and its tests
// with their logs and failures. A script runs canonical, so these hold the
// mcp: form; shown under the scheme, an agent wrote a test expecting acme:
// that the script never produces, and its failure read `got "acme:..." want
// "acme:..."` (#2788).
var scriptRunResults = []string{"log", "result", "state", "checkpoint", "state_discarded", "error", "failure", "tests"}

// ScriptVerbatim is what manage_script and run_script keep as written (#2788):
// a script's code both ways, and what its runs report. A script's own
// arguments are data, whatever they are called (#3222), so run_script keeps
// none. The scheme still applies where a script's output leaves for a person:
// an endpoint's answer and a delivered notification.
func ScriptVerbatim() map[string]Verbatim {
	return map[string]Verbatim{
		toolManageScript: {Arguments: scriptCodeArguments, Results: slices.Concat(scriptCodeResults, scriptRunResults)},
		toolRunScript:    {Results: scriptRunResults},
	}
}
