package codeversions

import (
	"slices"
	"strings"

	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
)

// The changes of a function.
const (
	functionNew     = "new"
	functionChanged = "changed"
	functionGone    = "gone"
)

// testStart begins the name of a test.
const testStart = "test_"

// Function is one function of a library that is different.
type Function struct {
	Name   string `json:"name" example:"is_holiday"`
	Change string `json:"change" example:"changed" enums:"new,changed,gone"`
	// Used is that the automation loads it.
	Used bool `json:"used,omitempty"`
}

// part is something a library defines at its top level: what it says, and the
// names it mentions.
type part struct {
	text     string
	mentions []string
	function bool
}

// parts reads what source defines, in its order. A source that does not parse
// defines nothing.
func parts(source string) (out map[string]part, order []string) {
	file, err := scriptdialect.Options.Parse("library", source, 0)
	if err != nil {
		return nil, nil
	}
	lines := strings.Split(source, "\n")
	out, order = map[string]part{}, []string{}
	add := func(name string, stmt syntax.Stmt, function bool, extra string) {
		if _, twice := out[name]; !twice {
			order = append(order, name)
		}
		out[name] = part{text: textOf(lines, stmt) + extra, mentions: mentioned(stmt), function: function}
	}
	for _, stmt := range file.Stmts {
		switch s := stmt.(type) {
		case *syntax.DefStmt:
			add(s.Name.Name, s, true, "")
		case *syntax.AssignStmt:
			for _, name := range assigned(s.LHS) {
				add(name, s, false, "")
			}
		case *syntax.LoadStmt:
			module, _ := s.Module.Value.(string)
			for i := range min(len(s.To), len(s.From)) {
				add(s.To[i].Name, nil, false, module+"#"+s.From[i].Name)
			}
		}
	}
	return out, order
}

func textOf(lines []string, stmt syntax.Stmt) string {
	if stmt == nil {
		return ""
	}
	start, end := stmt.Span()
	from, to := max(int(start.Line)-1, 0), min(int(end.Line), len(lines))
	if from >= to {
		return ""
	}
	return strings.TrimSpace(strings.Join(lines[from:to], "\n"))
}

func assigned(x syntax.Expr) []string {
	var out []string
	syntax.Walk(x, func(n syntax.Node) bool {
		if id, ok := n.(*syntax.Ident); ok {
			out = append(out, id.Name)
		}
		return true
	})
	return out
}

func mentioned(stmt syntax.Stmt) []string {
	if stmt == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	syntax.Walk(stmt, func(n syntax.Node) bool {
		if id, ok := n.(*syntax.Ident); ok && !seen[id.Name] {
			seen[id.Name] = true
			out = append(out, id.Name)
		}
		return true
	})
	return out
}

// differ is the functions that are new, changed or gone from one source to
// another, tests left out. A function counts as changed too when something it
// uses is.
func differ(before, after string) []Function {
	was, _ := parts(before)
	is, order := parts(after)
	changed := changedParts(was, is)
	out := []Function{}
	for _, name := range order {
		if !is[name].function || !changed[name] || strings.HasPrefix(name, testStart) {
			continue
		}
		kind := functionChanged
		if old, had := was[name]; !had || !old.function {
			kind = functionNew
		}
		out = append(out, Function{Name: name, Change: kind})
	}
	return append(out, goneFrom(was, is)...)
}

// changedParts is the names whose part is new, changed or gone, and those that
// mention one of them.
func changedParts(was, is map[string]part) map[string]bool {
	changed := map[string]bool{}
	for name, p := range is {
		if old, had := was[name]; !had || old.text != p.text {
			changed[name] = true
		}
	}
	for name := range was {
		if _, still := is[name]; !still {
			changed[name] = true
		}
	}
	for spread := true; spread; {
		spread = false
		for name, p := range is {
			if !changed[name] && slices.ContainsFunc(p.mentions, func(m string) bool { return changed[m] }) {
				changed[name], spread = true, true
			}
		}
	}
	return changed
}

// goneFrom is the functions of was that are not there any more, by name.
func goneFrom(was, is map[string]part) []Function {
	gone := []Function{}
	for name, p := range was {
		if _, still := is[name]; !still && p.function && !strings.HasPrefix(name, testStart) {
			gone = append(gone, Function{Name: name, Change: functionGone})
		}
	}
	slices.SortFunc(gone, func(x, y Function) int { return strings.Compare(x.Name, y.Name) })
	return gone
}

// offered is the functions of a library that a script can load.
func offered(source string) []string {
	is, order := parts(source)
	out := []string{}
	for _, name := range order {
		if is[name].function && !strings.HasPrefix(name, testStart) && !strings.HasPrefix(name, "_") {
			out = append(out, name)
		}
	}
	return out
}
