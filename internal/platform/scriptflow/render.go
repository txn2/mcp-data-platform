package scriptflow

import (
	"maps"
	"strings"

	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/stmtlookup"

	"github.com/txn2/mcp-data-platform/internal/scriptconst"
)

// scope is what the source says about the names visible at one point, one
// entry per name: the innermost frame that binds a name answers for it. A step
// keeps a copy of the scope it was written in (keep), so rendering it later sees
// the names as they were at the call.
type scope struct {
	// frame and top are where names are looked up, in a scope that is read at
	// once. vars, global and gdicts are the copy of one that is kept.
	frame, top *frame

	vars   map[string]binding
	global map[string]syntax.Expr
	gdicts map[string]*syntax.DictExpr
	// resolve is the function a name refers to in this scope (#2848), and body
	// the statements of the function the scope is in (nil at module scope):
	// what a statement list is followed through (stmtlookup, #2699).
	resolve func(name string) *syntax.DefStmt
	loaded  map[string]stmtlookup.Loaded
	body    []syntax.Stmt
	// lists is stmtlookup.Grown(body), read once when Bound first asks.
	lists map[string][]syntax.Expr
}

// binding is what one frame knows about one variable: its text when the
// source fully determines it, the text of an argument the caller computed, the
// expression it was assigned, and the dict literal it holds.
type binding struct {
	known    string
	isKnown  bool
	shown    string
	hasShown bool
	expr     syntax.Expr
	dict     *syntax.DictExpr
	// arg is what a parameter or a loop variable stands for, scope free
	// (stmtlookup.Substitute): the caller's argument, or an element of what
	// the loop iterates (#2699).
	arg syntax.Expr
}

// scopeOf is the scope visible from f as it is now: its own names, then its
// lexical parents', then the module's expressions for names bound at module
// scope. It reads the frames when a name is asked for, so it is for what is
// read before the walk goes on; keep copies it for what is read later.
func (a *analyzer) scopeOf(f *frame) *scope {
	fn := ""
	if f != nil {
		fn = f.fn
	}
	sc := &scope{
		frame: f, top: a.top, loaded: a.loaded,
		resolve: func(name string) *syntax.DefStmt {
			_, d := a.resolve(fn, name)
			return d
		},
	}
	if d := a.funcs[fn]; d != nil {
		sc.body = d.Body
	}
	return sc
}

// keep is sc with every name as it is now, whatever the walk assigns after.
func (sc *scope) keep() *scope {
	sc.vars = map[string]binding{}
	for fr := sc.frame; fr != nil && fr != sc.top; fr = fr.lexical {
		fr.addTo(sc.vars)
	}
	if sc.top != nil {
		sc.global, sc.gdicts = maps.Clone(sc.top.exprs), maps.Clone(sc.top.dicts)
	}
	return sc
}

// at is what the innermost frame that binds name knows about it.
func (sc *scope) at(name string) (binding, bool) {
	if sc.vars != nil {
		b, ok := sc.vars[name]
		return b, ok
	}
	for fr := sc.frame; fr != nil && fr != sc.top; fr = fr.lexical {
		if b, ok := fr.binding(name); ok {
			return b, true
		}
	}
	return binding{}, false
}

// moduleExpr and moduleDict are what a name bound at module scope was assigned.
func (sc *scope) moduleExpr(name string) syntax.Expr {
	if sc.vars == nil && sc.top != nil {
		return sc.top.exprs[name]
	}
	return sc.global[name]
}

func (sc *scope) moduleDict(name string) *syntax.DictExpr {
	if sc.vars == nil && sc.top != nil {
		return sc.top.dicts[name]
	}
	return sc.gdicts[name]
}

// binding is everything the frame knows about one name, false for one it does
// not bind.
func (f *frame) binding(name string) (binding, bool) {
	var b binding
	var isExpr, isDict, isArg bool
	b.expr, isExpr = f.exprs[name]
	b.shown, b.hasShown = f.shown[name]
	b.known, b.isKnown = f.known[name]
	b.dict, isDict = f.dicts[name]
	b.arg, isArg = f.args[name]
	return b, isExpr || b.hasShown || b.isKnown || isDict || isArg
}

// addTo adds what the frame knows about each name it binds to vars, except the
// names that are there.
func (f *frame) addTo(vars map[string]binding) {
	add := func(name string) {
		if _, ok := vars[name]; !ok {
			vars[name], _ = f.binding(name)
		}
	}
	for name := range f.exprs {
		add(name)
	}
	for name := range f.shown {
		add(name)
	}
	for name := range f.known {
		add(name)
	}
	for name := range f.dicts {
		add(name)
	}
	for name := range f.args {
		add(name)
	}
}

// renderer renders expressions against a scope.
func (a *analyzer) renderer(sc *scope) *scriptconst.Renderer {
	r := &scriptconst.Renderer{Source: a.srcOf}
	r.Name = func(id *syntax.Ident) (string, bool) { return a.name(r, sc, id) }
	return r
}

// name renders one identifier. Which table answers is the resolver's call: a
// name bound at module scope is a module constant or a computed global, and
// any other name is the enclosing function's.
func (a *analyzer) name(r *scriptconst.Renderer, sc *scope, id *syntax.Ident) (string, bool) {
	if scriptconst.IsModuleName(id) {
		if v, ok := a.consts.Value(id); ok {
			return v, true
		}
		if x := sc.moduleExpr(id.Name); x != nil {
			v, _ := r.Nested(x)
			return v, false
		}
		return "{" + id.Name + "}", false
	}
	b, _ := sc.at(id.Name)
	switch {
	case b.isKnown:
		return b.known, true
	case b.hasShown:
		return b.shown, false
	case b.expr != nil:
		v, _ := r.Nested(b.expr)
		return v, false
	}
	if v, ok := sc.loaded[id.Name].Constant(); ok {
		return v, true
	}
	return "{" + id.Name + "}", false
}

// renderIn renders e in the scope f currently sees.
func (a *analyzer) renderIn(f *frame, e syntax.Expr) (string, bool) {
	return a.renderer(a.scopeOf(f)).Render(e)
}

// dictIn resolves an argument to the dict literal it is, or names.
func (a *analyzer) dictIn(f *frame, e syntax.Expr) *syntax.DictExpr {
	return a.scopeOf(f).dict(e)
}

// dict resolves e to a dict literal: the literal itself, or a variable
// assigned one.
func (sc *scope) dict(e syntax.Expr) *syntax.DictExpr {
	switch e := e.(type) {
	case *syntax.DictExpr:
		return e
	case *syntax.ParenExpr:
		return sc.dict(e.X)
	case *syntax.Ident:
		if scriptconst.IsModuleName(e) {
			return sc.moduleDict(e.Name)
		}
		b, _ := sc.at(e.Name)
		return b.dict
	}
	return nil
}

// Bound is the expression a name was last assigned, in the function or at
// module scope (#2615, #2623), or nil when the source assigns it none; Known
// is a local's value when the analyzer knows it. They are how a statement's
// lookup is followed (stmtlookup).
func (sc *scope) Bound(id *syntax.Ident) syntax.Expr {
	if scriptconst.IsModuleName(id) {
		return sc.moduleExpr(id.Name)
	}
	if grown := sc.grownList(id); grown != nil {
		return grown
	}
	b, _ := sc.at(id.Name)
	if b.expr != nil {
		return b.expr
	}
	if b.arg != nil {
		return b.arg
	}
	return sc.loaded[id.Name].Expr()
}

// grownList is a list the function builds under id in more than one step
// (assigned, then appended to, extended or added to), as one concatenation of
// every part, so a statement list passed on after it was grown carries each
// statement added to it (#2699). Nil for a name built in one step, which
// Bound reads as it was assigned.
func (sc *scope) grownList(id *syntax.Ident) syntax.Expr {
	if sc.body == nil {
		return nil
	}
	if sc.lists == nil {
		sc.lists = stmtlookup.Grown(sc.body)
	}
	parts := sc.lists[id.Name]
	if len(parts) < 2 {
		return nil
	}
	var out syntax.Expr
	for _, p := range parts {
		if marker, ok := p.(*syntax.Ident); ok && marker.Name == id.Name && marker.Binding == nil {
			// What the name held before the function grew it: its argument.
			b, _ := sc.at(id.Name)
			if p = b.arg; p == nil {
				p = stmtlookup.Opaque(id.Name)
			}
		}
		if out == nil {
			out = p
			continue
		}
		out = &syntax.BinaryExpr{Op: syntax.PLUS, X: out, Y: p}
	}
	return out
}

// Func is the function the source defines under name, or one it loads from a
// library, read in that library's scope; nil for none.
func (sc *scope) Func(name string) (*syntax.DefStmt, stmtlookup.Resolver) {
	if d := sc.localFunc(name); d != nil {
		return d, nil
	}
	return sc.loaded[name].Def()
}

// localFunc is the function the source defines that name refers to in this
// scope, nil for none.
func (sc *scope) localFunc(name string) *syntax.DefStmt {
	if sc.resolve == nil {
		return nil
	}
	return sc.resolve(name)
}

// Known is the constant string id holds in this scope, when it holds one
// (#2623): what a lookup's candidates resolve through.
func (sc *scope) Known(id *syntax.Ident) (string, bool) {
	b, ok := sc.at(id.Name)
	return b.known, ok && b.isKnown
}

// text is a node's source text on one line.
func (a *analyzer) text(n syntax.Node) string {
	start, end := n.Span()
	first, last := int(start.Line), min(int(end.Line), len(a.lines))
	if first < 1 || first > last {
		return ""
	}
	span := a.lines[first-1 : last]
	parts := make([]string, 0, len(span))
	for i, l := range span {
		lo, hi := 0, len(l)
		if first+i == int(end.Line) {
			hi = min(int(end.Col)-1, len(l))
		}
		if i == 0 {
			lo = min(int(start.Col)-1, hi)
		}
		parts = append(parts, strings.TrimSpace(l[lo:hi]))
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// srcOf is an expression's source text, closing brackets included: the parser
// ends an index or slice span before its "]".
func (a *analyzer) srcOf(e syntax.Expr) string {
	switch e := e.(type) {
	case *syntax.IndexExpr:
		return a.srcOf(e.X) + "[" + a.srcOf(e.Y) + "]"
	case *syntax.SliceExpr:
		lo, hi := "", ""
		if e.Lo != nil {
			lo = a.srcOf(e.Lo)
		}
		if e.Hi != nil {
			hi = a.srcOf(e.Hi)
		}
		return a.srcOf(e.X) + "[" + lo + ":" + hi + "]"
	}
	return a.text(e)
}
