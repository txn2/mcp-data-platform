// Package scriptcallast reads the shape of a call in a managed script's
// parsed source: whether it names a member of a module, how its arguments
// are passed, and whether it spreads a computed list or dict into them. It is
// what the source validator (scriptrun.Validate) reads a call through, kept
// apart from scriptrun for its size budget (#2999).
package scriptcallast

import "go.starlark.net/syntax"

// MemberCall recognizes a call on a member of the module named module
// (platform.query(...)) and reports the call with the selection naming it.
func MemberCall(n syntax.Node, module string) (*syntax.CallExpr, *syntax.DotExpr, bool) {
	call, ok := n.(*syntax.CallExpr)
	if !ok {
		return nil, nil, false
	}
	dot, ok := call.Fn.(*syntax.DotExpr)
	if !ok {
		return nil, nil, false
	}
	ident, ok := dot.X.(*syntax.Ident)
	if !ok || ident.Name != module {
		return nil, nil, false
	}
	return call, dot, true
}

// AttrRead recognizes a read of one attribute of a name (run.state).
func AttrRead(n syntax.Node, name, attr string) bool {
	dot, ok := n.(*syntax.DotExpr)
	if !ok || dot.Name.Name != attr {
		return false
	}
	ident, ok := dot.X.(*syntax.Ident)
	return ok && ident.Name == name
}

// HasStarArg reports whether a call spreads a computed list or dict into its
// arguments (f(*args) or f(**kwargs)), which the Starlark AST represents as a
// unary STAR or STARSTAR.
//
// A reader of arguments by position or by keyword cannot read a spread: the
// values are in a variable. A call carrying one is therefore not readable at
// all, and reading past it would let platform.export(**cfg) be reported as a
// portal write while cfg names a bucket.
func HasStarArg(call *syntax.CallExpr) bool {
	for _, arg := range call.Args {
		if un, ok := arg.(*syntax.UnaryExpr); ok && (un.Op == syntax.STAR || un.Op == syntax.STARSTAR) {
			return true
		}
	}
	return false
}

// IsKeywordArg reports whether one call argument is a keyword argument, which
// the Starlark AST represents as a BinaryExpr with Op EQ: the one spelling of
// that convention for every reader that walks call arguments.
func IsKeywordArg(arg syntax.Expr) bool {
	bin, ok := arg.(*syntax.BinaryExpr)
	return ok && bin.Op == syntax.EQ
}

// Arg is the argument a call passes as keyword, or else as its position'th
// positional argument (counted from 1), and whether the call passes it.
func Arg(call *syntax.CallExpr, keyword string, position int) (syntax.Expr, bool) {
	positional := 0
	for _, arg := range call.Args {
		if bin, ok := arg.(*syntax.BinaryExpr); ok && bin.Op == syntax.EQ {
			if key, ok := bin.X.(*syntax.Ident); ok && key.Name == keyword {
				return bin.Y, true
			}
			continue
		}
		positional++
		if positional == position {
			return arg, true
		}
	}
	return nil, false
}
