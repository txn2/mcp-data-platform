package notifyrender

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// declaredStrings are the values of the string constants a Go file declares
// whose names start with prefix.
func declaredStrings(t *testing.T, path, prefix string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range vs.Names {
			if !strings.HasPrefix(name.Name, prefix) || i >= len(vs.Values) {
				continue
			}
			if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				v, _ := strconv.Unquote(lit.Value)
				out = append(out, v)
			}
		}
		return true
	})
	return out
}

// TestSubject_EveryKindHasItsOwnSentence is #2876: a kind the renderer does
// not name used to take the comment sentence, so a site share read "alice
// commented on ...". Every kind pkg/notification declares must have a
// sentence of its own; the neutral line is for a value nobody declared.
func TestSubject_EveryKindHasItsOwnSentence(t *testing.T) {
	kinds := declaredStrings(t, "../../../pkg/notification/notification.go", "Kind")
	if len(kinds) < 15 {
		t.Fatalf("read %d kinds from pkg/notification; the parse is wrong", len(kinds))
	}
	for _, kind := range kinds {
		p := notification.Payload{
			Kind: kind, ItemTitle: "T", Actor: "x@y.z",
			Review:     &notification.ReviewQueue{Pending: 2},
			Connection: &notification.ConnectionAuth{},
		}
		n := notification.Notification{Payload: p}
		got := compose(n, facts{}).Subject
		if got == "" || got == neutralLetter(n, facts{}).Subject {
			t.Errorf("kind %q has no sentence of its own: it reads %q", kind, got)
		}
	}
}
