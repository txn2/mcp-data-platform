package planbody

import (
	"bytes"
	"encoding/json"
	"slices"
	"unicode/utf8"

	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// Placeholder is what a script is handed for a file that is not written yet:
// tokens in place of what writing it names it.
func (o *Output) Placeholder() *scriptrun.ExportResult {
	out := &scriptrun.ExportResult{Bytes: len(o.Data)}
	switch {
	case o.Destination.IsPortal():
		out.AssetID = o.Token + tokenAsset
	case o.Destination.IsResource():
		out.ResourceID, out.ResourceURI = o.Token+tokenResource, o.Token+tokenURI
		out.ResourceRef = refscheme.Resource + out.ResourceID
		out.Key, out.Scope, out.ScopeID = o.Key, o.Library.Scope, o.Library.ScopeID
	default:
		out.Bucket, out.Key = o.Destination.Bucket, o.Token+tokenKey
	}
	return out
}

// maxShown is how much of one call's arguments an approver is shown.
const maxShown = 256 << 10

// Shown is what an effect sends, as a person reads it.
func (e *Effect) Shown() (text string, cut bool) {
	var raw []byte
	switch {
	case e.Output == nil:
		raw = e.given()
	case utf8.Valid(e.Output.Data):
		raw = e.Output.Data
	default:
		return "", true
	}
	if len(raw) <= maxShown {
		return string(raw), false
	}
	raw = slices.Clone(raw[:maxShown])
	for len(raw) > 0 && !utf8.Valid(raw) {
		raw = raw[:len(raw)-1]
	}
	return string(raw), true
}

// given are the arguments of a call as an approver reads them.
func (e *Effect) given() []byte {
	raw := []byte(e.Args)
	var args map[string]any
	if e.Kind == KindDatabase && Decode(raw, &args) == nil {
		// A password a statement sets is no more shown here than in a run's
		// recording.
		raw, _ = json.Marshal(scriptsession.RecordedArgs(e.Tool, args))
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") != nil {
		return raw
	}
	return pretty.Bytes()
}

// NeedsAnswers is the name a script sets to True at its top level when it
// builds later calls from what its writes answered.
const NeedsAnswers = "NEEDS_ANSWERS"

// HintAnswers is what a script that cannot be planned from placeholder
// answers is told to set.
const HintAnswers = "Set " + NeedsAnswers + " = True at the top of the script: the run is then measured with nothing written, " +
	"and run again for real once it is approved."

// NeedsItsAnswers reads NEEDS_ANSWERS from a script's top level.
func NeedsItsAnswers(source string) bool {
	file, err := scriptdialect.Options.Parse("script", source, 0)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(file.Stmts, func(stmt syntax.Stmt) bool {
		set, ok := stmt.(*syntax.AssignStmt)
		if !ok || set.Op != syntax.EQ {
			return false
		}
		name, named := set.LHS.(*syntax.Ident)
		value, valued := set.RHS.(*syntax.Ident)
		return named && valued && name.Name == NeedsAnswers && value.Name == "True"
	})
}
