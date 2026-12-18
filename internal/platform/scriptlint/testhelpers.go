package scriptlint

import (
	"fmt"
	"strings"

	"go.starlark.net/resolve"
	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
)

// topLevel is what reaches a function named outside every def.
const topLevel = "the script's top level"

// reach is the functions a run can call, each with what names it: the
// function it was first found in, topLevel, or "" for one the platform calls.
type reach struct {
	defs map[string]*syntax.DefStmt
	// bound is every identifier that binds a name rather than reading one.
	bound map[*syntax.Ident]bool
	by    map[string]string
}

// reached finds the top-level functions a run can reach. The rest may use
// testing and assert as a test does (#2116): a shared fake_login() that
// declares a flow's answers, called by several tests. A run reaches the
// functions the platform calls, every top-level statement that is not a
// function, and every function either of them names, transitively; a function
// passed as a value counts, since a run might call it through the value.
func (l *linter) reached() *reach {
	defs, roots := l.partition()
	r := &reach{defs: defs, bound: l.bindingIdents(), by: map[string]string{}}
	for name := range defs {
		if scriptdialect.IsEntry(l.file, name) {
			r.by[name] = ""
		}
	}
	for _, s := range roots {
		r.from(s, topLevel)
	}
	for _, s := range l.file.Stmts {
		if d, ok := s.(*syntax.DefStmt); ok && defs[d.Name.Name] == d && scriptdialect.IsEntry(l.file, d.Name.Name) {
			r.from(d, d.Name.Name)
		}
	}
	return r
}

// partition splits the file's statements into the functions that are not
// tests, by name, and the top-level statements that are not definitions.
func (l *linter) partition() (defs map[string]*syntax.DefStmt, roots []syntax.Node) {
	defs = map[string]*syntax.DefStmt{}
	for _, s := range l.file.Stmts {
		d, ok := s.(*syntax.DefStmt)
		switch {
		case ok && scriptdialect.IsTest(s):
		case ok:
			defs[d.Name.Name] = d
		default:
			roots = append(roots, s)
		}
	}
	return defs, roots
}

// from marks every function n, the body of by, refers to, and every function
// those refer to in turn. Only a reference that resolves to the function
// counts (#3163): a local, a parameter, an attribute or a keyword argument of
// the same spelling is another name.
func (r *reach) from(n syntax.Node, by string) {
	syntax.Walk(n, func(n syntax.Node) bool {
		id, ok := n.(*syntax.Ident)
		if !ok || r.bound[id] || !isGlobal(id) {
			return true
		}
		d, isDef := r.defs[id.Name]
		if _, seen := r.by[id.Name]; !isDef || seen {
			return true
		}
		r.by[id.Name] = by
		r.from(d, id.Name)
		return true
	})
}

// isGlobal reports whether id resolves to a name of the script's top level.
// The resolver gives an attribute and a keyword argument's name no binding.
func isGlobal(id *syntax.Ident) bool {
	b, ok := id.Binding.(*resolve.Binding)
	return ok && b.Scope == resolve.Global
}

// inTestHelper reports what a test-only helper does that only a test may: a
// recording is named by the test that replays it, where a save reads it and
// keeps it from being swept.
func (l *linter) inTestHelper(d *syntax.DefStmt) {
	syntax.Walk(d, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok {
			if id, isIdent := call.Fn.(*syntax.Ident); isIdent && strings.HasPrefix(id.Name, scriptdialect.TestPrefix) {
				l.outsideTests(call, "")
			}
		}
		dot, ok := n.(*syntax.DotExpr)
		if !ok || dot.Name.Name != "replay" {
			return true
		}
		if id, isIdent := dot.X.(*syntax.Ident); isIdent && id.Name == scriptrun.TestingName {
			l.add(finding{
				rule: RuleTestModuleOutsideTest, line: int(dot.Name.NamePos.Line),
				message: fmt.Sprintf("`testing.replay` is called in %s, which is not a test", d.Name.Name),
				hint: "A test names the recording it replays itself, as testing.replay(\"<run id>\"), so a save " +
					"knows which recordings to keep. Call testing.replay in the test and the helper after it.",
			})
		}
		return true
	})
}
