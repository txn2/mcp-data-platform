// Package starcalls recognizes the calls in a script's syntax tree that a flow
// is drawn from, and reads their arguments and the variables they write to.
package starcalls

import "go.starlark.net/syntax"

// Each visits every call in a statement, not entering nested defs.
func Each(st syntax.Node, visit func(*syntax.CallExpr)) {
	syntax.Walk(st, func(n syntax.Node) bool {
		if _, ok := n.(*syntax.DefStmt); ok {
			return false
		}
		if c, ok := n.(*syntax.CallExpr); ok {
			visit(c)
		}
		return true
	})
}

// Member recognizes a call on the platform module and names the
// member.
func Member(c *syntax.CallExpr) (string, bool) {
	dot, ok := c.Fn.(*syntax.DotExpr)
	if !ok {
		return "", false
	}
	id, ok := dot.X.(*syntax.Ident)
	if !ok || id.Name != "platform" {
		return "", false
	}
	return dot.Name.Name, true
}

// The platform members that are not steps, because they reach nothing:
// progress reports how far a run has got, remaining_ms and sleep pace it
// (#2004, #2112), and env and environment read a setting of the run itself
// (#3630). A wait in a polling loop is the loop's, not a card of its own.
const (
	memberProgress  = "progress"
	memberRemaining = "remaining_ms"
	memberSleep     = "sleep"
	memberEnv       = "env"
	memberEnvName   = "environment"
)

// NoStep reports whether a platform member draws no step.
func NoStep(member string) bool {
	switch member {
	case memberProgress, memberRemaining, memberSleep, memberEnv, memberEnvName:
		return true
	}
	return false
}

// IsFail reports a call of fail(), which stops the run.
func IsFail(c *syntax.CallExpr) bool {
	id, ok := c.Fn.(*syntax.Ident)
	return ok && id.Name == "fail"
}

// OnParam is node as a call of a member of the transaction parameter tx, with
// at least one argument, and the member it calls; "" when it is not one.
func OnParam(node syntax.Node, tx string) (call *syntax.CallExpr, member string) {
	call, ok := node.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 {
		return nil, ""
	}
	dot, ok := call.Fn.(*syntax.DotExpr)
	if !ok {
		return nil, ""
	}
	if recv, ok := dot.X.(*syntax.Ident); !ok || recv.Name != tx {
		return nil, ""
	}
	return call, dot.Name.Name
}

// Arg is a call's argument by keyword, or by position among the
// positional arguments.
func Arg(call *syntax.CallExpr, name string, pos int) syntax.Expr {
	i := 0
	for _, a := range call.Args {
		if b, ok := a.(*syntax.BinaryExpr); ok && b.Op == syntax.EQ {
			if id, ok := b.X.(*syntax.Ident); ok && id.Name == name {
				return b.Y
			}
			continue
		}
		if i == pos {
			return a
		}
		i++
	}
	return nil
}

// Items is the items of a tuple or list target.
func Items(e syntax.Expr) []syntax.Expr {
	switch e := e.(type) {
	case *syntax.TupleExpr:
		return e.List
	case *syntax.ListExpr:
		return e.List
	}
	return nil
}

// Base is the variable at the root of an index, field or parenthesized
// expression.
func Base(x syntax.Expr) *syntax.Ident {
	for {
		switch e := x.(type) {
		case *syntax.IndexExpr:
			x = e.X
		case *syntax.DotExpr:
			x = e.X
		case *syntax.ParenExpr:
			x = e.X
		case *syntax.Ident:
			return e
		default:
			return nil
		}
	}
}
