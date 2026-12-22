// Package scriptdefs reads what a script defines and what the platform calls
// in it, from its syntax alone: every def by a key that tells two nested defs
// of one name apart, the def a name refers to where it is written (#2848), and
// the calls the platform makes after the module runs. The script flow graph
// reads a script through it.
package scriptdefs

import (
	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
)

// Table is every def of a script by its key: a module-level def by its name,
// a nested one by the key of the function it is written in, a dot and its
// name. Two nested defs of one name in two functions are two functions, which
// a table keyed by the bare name made one: the last in the file (#2848).
type Table struct {
	// Funcs is every def by its key, and KeyOf each def's key.
	Funcs map[string]*syntax.DefStmt
	KeyOf map[*syntax.DefStmt]string
	// ParentOf is the key of the function a nested def is written in, by the
	// nested def's key.
	ParentOf map[string]string
}

// Collect reads every def in stmts, nested ones included, under its key.
func Collect(stmts []syntax.Stmt) *Table {
	t := &Table{Funcs: map[string]*syntax.DefStmt{}, KeyOf: map[*syntax.DefStmt]string{}, ParentOf: map[string]string{}}
	t.collect(stmts, "")
	return t
}

// collect records the defs of stmts, written in the function of key parent.
func (t *Table) collect(stmts []syntax.Stmt, parent string) {
	for _, s := range stmts {
		switch s := s.(type) {
		case *syntax.DefStmt:
			key := s.Name.Name
			if parent != "" {
				key = parent + "." + key
				t.ParentOf[key] = parent
			}
			t.Funcs[key], t.KeyOf[s] = s, key
			t.collect(s.Body, key)
		case *syntax.ForStmt:
			t.collect(s.Body, parent)
		case *syntax.IfStmt:
			t.collect(s.True, parent)
			t.collect(s.False, parent)
		}
	}
}

// Resolve is the def a name written in the function of key scope ("" at
// module level) refers to, and its key: a def nested in that function, then
// in each function enclosing it, then a module-level def, as Starlark
// resolves a name. A def nested in another function is not visible outside
// it. It is nil, with an empty key, for a name no def holds there.
func (t *Table) Resolve(scope, name string) (string, *syntax.DefStmt) {
	for s := scope; s != ""; s = t.ParentOf[s] {
		if d := t.Funcs[s+"."+name]; d != nil {
			return s + "." + name, d
		}
	}
	if d := t.Funcs[name]; d != nil {
		return name, d
	}
	return "", nil
}

// EntryCalls are the calls the platform can make after the module runs, one
// for each function it calls (#3243): main() for a run, handle(req) for an
// endpoint's request (#2172, #2315), a form's form_spec(req) then
// form_submit(req, values) in the order a person meets them (#2176), a
// policy's decide(call) and a transform's transform(call, result) (#2852), and
// a declared integration's function (#2683). A script that answers an endpoint
// and can also be run by hand defines more than one, and each is read: a
// statement reached from handle() alone is as much the script's as one main()
// reaches. None when it makes none.
func EntryCalls(file *syntax.File) []*syntax.CallExpr {
	var calls []*syntax.CallExpr
	if main := scriptdialect.EntryPoint(file); main != nil {
		calls = append(calls, &syntax.CallExpr{Fn: main.Name, Lparen: main.Def, Rparen: main.Def})
	}
	if handler := scriptdialect.HandlerOf(file); handler != nil {
		calls = append(calls, call(handler, reqArg))
	}
	calls = append(calls, formCalls(file)...)
	for _, e := range []struct {
		name string
		args []string
	}{
		{scriptdialect.DecideName, []string{"call"}},
		{scriptdialect.TransformName, []string{"call", "result"}},
	} {
		if d := scriptdialect.DefOf(file, e.name, len(e.args)); d != nil {
			calls = append(calls, call(d, e.args...))
		}
	}
	if fn, ok := scriptdialect.Integrations[scriptdialect.DeclaredIntegration(file)]; ok {
		if d := scriptdialect.DefOf(file, fn, 1); d != nil {
			calls = append(calls, call(d, reqArg))
		}
	}
	return calls
}

// formCalls are a form's two calls, spec then submission, or none when the
// script does not define both.
func formCalls(file *syntax.File) []*syntax.CallExpr {
	var spec, submit *syntax.CallExpr
	for _, s := range file.Stmts {
		d, ok := s.(*syntax.DefStmt)
		switch {
		case !ok:
		case d.Name.Name == scriptdialect.FormSpecName && len(d.Params) == 1:
			spec = call(d, reqArg)
		case d.Name.Name == scriptdialect.FormSubmitName && len(d.Params) == 2:
			submit = call(d, reqArg, "values")
		}
	}
	if spec == nil || submit == nil {
		return nil
	}
	return []*syntax.CallExpr{spec, submit}
}

// reqArg is the name an entry's request argument is drawn with.
const reqArg = "req"

// call is the platform's call of d with arguments of the names given.
func call(d *syntax.DefStmt, args ...string) *syntax.CallExpr {
	c := &syntax.CallExpr{Fn: d.Name, Lparen: d.Def, Rparen: d.Def}
	for _, name := range args {
		c.Args = append(c.Args, &syntax.Ident{NamePos: d.Def, Name: name})
	}
	return c
}
