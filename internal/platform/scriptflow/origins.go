package scriptflow

import (
	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/starcalls"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/origin"
)

// origins is where a value came from, and env the origins of each variable.
type (
	origins = origin.Set
	env     = origin.Env
)

// frame is one expansion of a function body, or the module itself.
type frame struct {
	fn string
	// group is the box the frame's steps are drawn in; chain identifies the
	// expansion, so a helper called from two places makes two steps.
	group string
	chain string
	env   env
	// known holds the variables whose value the source fully determines at
	// this point, exprs the expression each variable was last assigned, and
	// shown the rendered text of an argument that was computed in the caller.
	// dicts holds a variable assigned a dict literal, so a call passing it is
	// read as that dict.
	known map[string]string
	exprs map[string]syntax.Expr
	shown map[string]string
	dicts map[string]*syntax.DictExpr
	// args is what a parameter or a loop variable stands for, scope free:
	// the caller's argument, or an element of what the loop iterates (#2699).
	args  map[string]syntax.Expr
	loops []string
	// lexical is the frame of the enclosing function, for a nested def.
	lexical *frame
	ret     origins
	// wrapper and site are set while expanding a one-call wrapper, which is
	// folded into its step rather than drawn as a box.
	wrapper string
	site    int
	// sites is the position of every call on the stack that led here,
	// outermost first: what a run's thread reports at a call made in this
	// frame (internal/scriptcallsite).
	sites []string
}

func newFrame(fn string) *frame {
	return &frame{
		fn: fn, env: env{}, known: map[string]string{}, exprs: map[string]syntax.Expr{},
		shown: map[string]string{}, dicts: map[string]*syntax.DictExpr{}, args: map[string]syntax.Expr{}, ret: origins{},
	}
}

// lookup returns the origins of a variable visible from f.
func (a *analyzer) lookup(f *frame, name string) origins {
	for fr := f; fr != nil; fr = fr.lexical {
		if t, ok := fr.env[name]; ok {
			return t
		}
	}
	if t, ok := a.top.env[name]; ok {
		return t
	}
	return origins{}
}

// assign binds an assignment target to t. weak adds to the target's origins
// rather than replacing them: an augmented assignment, or a loop variable on
// the second pass.
func (a *analyzer) assign(f *frame, lhs syntax.Expr, t origins, weak bool) {
	switch l := lhs.(type) {
	case *syntax.Ident:
		if cur, ok := f.env[l.Name]; ok && weak {
			cur.Add(t)
			return
		}
		f.env[l.Name] = t.Clone()
	case *syntax.TupleExpr, *syntax.ListExpr:
		for _, x := range starcalls.Items(l) {
			a.assign(f, x, t, weak)
		}
	case *syntax.ParenExpr:
		a.assign(f, l.X, t, weak)
	case *syntax.IndexExpr:
		a.addToBase(f, l.X, t)
	case *syntax.DotExpr:
		a.addToBase(f, l.X, t)
	}
}

// addToBase adds t to the variable an element or field store writes into,
// wherever that variable lives: rows[i] = x and totals.update(x) change rows
// and totals.
func (a *analyzer) addToBase(f *frame, x syntax.Expr, t origins) {
	id := starcalls.Base(x)
	if id == nil {
		return
	}
	for fr := f; fr != nil; fr = fr.lexical {
		if cur, ok := fr.env[id.Name]; ok {
			cur.Add(t)
			return
		}
	}
	if cur, ok := a.top.env[id.Name]; ok {
		cur.Add(t)
		return
	}
	f.env[id.Name] = t.Clone()
}
