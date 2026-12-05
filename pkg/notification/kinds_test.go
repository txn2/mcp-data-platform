package notification

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestEveryKindHasACategory lists every Kind constant this package declares
// and fails on one that is not filed under a category a person chooses email
// for, or Account (#2906), so a new kind cannot fall into a default.
func TestEveryKindHasACategory(t *testing.T) {
	kinds := kindConstants(t)
	if len(kinds) < 20 {
		t.Fatalf("found %d Kind constants; the parse is not reading the package", len(kinds))
	}
	for name, value := range kinds {
		category, ok := KindCategory(value)
		if !ok {
			t.Errorf("%s (%q) is filed under no category: add it to kindCategory", name, value)
			continue
		}
		if !EmailCategory(category) && category != CategoryAccount {
			t.Errorf("%s is filed under %q, which is not a category a person chooses email for", name, category)
		}
		t.Logf("%-28s %-26q -> %s (%s)", name, value, category, CategoryLabel(category))
	}
}

// kindConstants returns every string constant named Kind* in the package's
// non-test source, by name.
func kindConstants(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					collectKinds(t, vs, out)
				}
			}
		}
	}
	return out
}

// collectKinds adds the Kind* string constants of one spec to out.
func collectKinds(t *testing.T, vs *ast.ValueSpec, out map[string]string) {
	t.Helper()
	for i, id := range vs.Names {
		if !strings.HasPrefix(id.Name, "Kind") || i >= len(vs.Values) {
			continue
		}
		lit, ok := vs.Values[i].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		v, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatal(err)
		}
		out[id.Name] = v
	}
}

// TestCategoryForFilesByKind checks the enqueue path files a row by its
// kind, not by the category the trigger named, and keeps the named category
// for a payload with no known kind.
func TestCategoryForFilesByKind(t *testing.T) {
	if got := categoryFor(Payload{Kind: KindFeedbackReceived}, CategoryShare); got != CategoryComment {
		t.Errorf("General feedback acknowledgement filed under %q, want comment (Feedback)", got)
	}
	if got := categoryFor(Payload{Kind: KindVendorLibraryUntrusted}, CategoryChannel); got != CategoryScriptRun {
		t.Errorf("vendor library warning filed under %q, want script_run (Automations)", got)
	}
	if got := categoryFor(Payload{Kind: KindApprovalQueue}, CategoryReviewQueue); got != CategoryApproval {
		t.Errorf("approvals queue alert filed under %q, want approval", got)
	}
	if got := categoryFor(Payload{}, CategoryChannel); got != CategoryChannel {
		t.Errorf("a payload with no kind filed under %q, want the named channel", got)
	}
}
