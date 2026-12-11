package scriptcallast

import (
	"testing"

	"go.starlark.net/syntax"
)

// calls parses src and returns every call expression and attribute read.
func nodes(t *testing.T, src string) []syntax.Node {
	t.Helper()
	f, err := (&syntax.FileOptions{}).Parse("t.star", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []syntax.Node
	syntax.Walk(f, func(n syntax.Node) bool {
		out = append(out, n)
		return true
	})
	return out
}

func firstCall(t *testing.T, src string) *syntax.CallExpr {
	t.Helper()
	for _, n := range nodes(t, src) {
		if c, ok := n.(*syntax.CallExpr); ok {
			return c
		}
	}
	t.Fatalf("no call in %q", src)
	return nil
}

func TestMemberCallAndAttrRead(t *testing.T) {
	var members, reads []string
	for _, n := range nodes(t, "platform.query(1)\nother.query(2)\nf(3)\nx = run.state\ny = run.other\nz = (a+b).state\n(f)()\n") {
		if _, dot, ok := MemberCall(n, "platform"); ok {
			members = append(members, dot.Name.Name)
		}
		if AttrRead(n, "run", "state") {
			reads = append(reads, "run.state")
		}
	}
	if len(members) != 1 || members[0] != "query" || len(reads) != 1 {
		t.Fatalf("members %v reads %v", members, reads)
	}
}

func TestHasStarArgAndIsKeywordArg(t *testing.T) {
	for src, want := range map[string]bool{"f(*a)": true, "f(**k)": true, "f(a, b=1)": false} {
		if got := HasStarArg(firstCall(t, src)); got != want {
			t.Errorf("HasStarArg(%s) = %v", src, got)
		}
	}
	c := firstCall(t, "f(a, b=1)")
	if IsKeywordArg(c.Args[0]) || !IsKeywordArg(c.Args[1]) {
		t.Error("IsKeywordArg")
	}
}

func TestArg(t *testing.T) {
	for src, want := range map[string]bool{
		`f("t", {"a": 1})`: true, `f("t", args={"a": 1})`: true, `f(tool="t", x=1)`: false, `f("t")`: false,
	} {
		if _, got := Arg(firstCall(t, src), "args", 2); got != want {
			t.Errorf("Arg(%s) present = %v", src, got)
		}
	}
}
