package starcalls

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/syntax"
)

func expr(t *testing.T, src string) syntax.Expr {
	t.Helper()
	e, err := new(syntax.FileOptions).ParseExpr("t.star", src, 0)
	require.NoError(t, err)
	return e
}

func call(t *testing.T, src string) *syntax.CallExpr {
	t.Helper()
	c, ok := expr(t, src).(*syntax.CallExpr)
	require.True(t, ok, src)
	return c
}

func TestEach_VisitsEveryCallButThoseOfANestedFunction(t *testing.T) {
	f, err := new(syntax.FileOptions).Parse("t.star", "def outer():\n    a(b())\n    def inner():\n        c()\n", 0)
	require.NoError(t, err)
	seen := []string{}
	outer, ok := f.Stmts[0].(*syntax.DefStmt)
	require.True(t, ok)
	for _, st := range outer.Body {
		Each(st, func(c *syntax.CallExpr) { seen = append(seen, Base(c.Fn).Name) })
	}
	assert.Equal(t, []string{"a", "b"}, seen)
}

func TestMember(t *testing.T) {
	for src, want := range map[string]string{"platform.query('x')": "query", "tx.query('x')": "", "query('x')": "", "a.b.query()": ""} {
		got, ok := Member(call(t, src))
		assert.Equal(t, want, got, src)
		assert.Equal(t, want != "", ok, src)
	}
}

func TestNoStep(t *testing.T) {
	for _, m := range []string{"progress", "remaining_ms", "sleep", "env", "environment"} {
		assert.True(t, NoStep(m), m)
	}
	assert.False(t, NoStep("query"))
}

func TestIsFail(t *testing.T) {
	assert.True(t, IsFail(call(t, "fail('x')")))
	assert.False(t, IsFail(call(t, "x.fail('x')")))
	assert.False(t, IsFail(call(t, "failed('x')")))
}

func TestOnParam(t *testing.T) {
	c, member := OnParam(expr(t, "tx.execute('x')"), "tx")
	assert.NotNil(t, c)
	assert.Equal(t, "execute", member)
	for _, src := range []string{"tx.execute()", "other.execute('x')", "execute('x')", "a.tx.execute('x')", "tx"} {
		c, member = OnParam(expr(t, src), "tx")
		assert.Nil(t, c, src)
		assert.Empty(t, member, src)
	}
}

func TestArg(t *testing.T) {
	c := call(t, "f(2, 4, n=3)")
	value := func(e syntax.Expr) any {
		if l, ok := e.(*syntax.Literal); ok {
			return l.Value
		}
		return nil
	}
	assert.EqualValues(t, 3, value(Arg(c, "n", 2)))
	assert.EqualValues(t, 2, value(Arg(c, "none", 0)))
	assert.EqualValues(t, 4, value(Arg(c, "none", 1)))
	assert.Nil(t, Arg(c, "none", 2))
	assert.Nil(t, Arg(c, "none", -1), "an argument that has only a name")
}

func TestItems(t *testing.T) {
	x := &syntax.Ident{Name: "x"}
	assert.Equal(t, []syntax.Expr{x}, Items(&syntax.TupleExpr{List: []syntax.Expr{x}}))
	assert.Len(t, Items(expr(t, "[a, b, c]")), 3)
	assert.Nil(t, Items(x))
}

func TestBase(t *testing.T) {
	for _, src := range []string{"rows", "rows[0]", "rows.name", "(rows)[0].name"} {
		require.NotNil(t, Base(expr(t, src)), src)
		assert.Equal(t, "rows", Base(expr(t, src)).Name, src)
	}
	assert.Nil(t, Base(expr(t, "f()")))
}
