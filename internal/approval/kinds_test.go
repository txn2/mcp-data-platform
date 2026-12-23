package approval

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// declared is the string constants this package declares whose names start
// with prefix, by name.
func declared(t *testing.T, prefix string) map[string]string {
	t.Helper()
	files, err := os.ReadDir(".")
	require.NoError(t, err)
	out := map[string]string{}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f.Name(), nil, 0)
		require.NoError(t, err)
		ast.Inspect(parsed, func(n ast.Node) bool {
			v, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range v.Names {
				if !strings.HasPrefix(name.Name, prefix) || i >= len(v.Values) {
					continue
				}
				if lit, ok := v.Values[i].(*ast.BasicLit); ok {
					out[name.Name] = strings.Trim(lit.Value, `"`)
				}
			}
			return true
		})
	}
	return out
}

// TestEveryKindIsAChoiceInThePortal: a kind of request the server knows is
// one a list filters by, and one the Approvals page's Type offers (#3556).
func TestEveryKindIsAChoiceInThePortal(t *testing.T) {
	src, err := os.ReadFile("../../ui/src/pages/approvals/approvalKinds.ts")
	require.NoError(t, err)
	found := regexp.MustCompile(`value: "([a-z_]+)"`).FindAllStringSubmatch(string(src), -1)
	offered := make([]string, 0, len(found))
	for _, m := range found {
		offered = append(offered, m[1])
	}
	slices.Sort(offered)
	kinds := declared(t, "Kind")
	require.NotEmpty(t, kinds)
	for name, kind := range kinds {
		assert.Contains(t, Kinds, kind, "%s is not in Kinds", name)
		assert.Contains(t, kindClauses, kind, "a list filtered by %s would answer every request", name)
	}
	want := slices.Clone(Kinds)
	slices.Sort(want)
	assert.Equal(t, want, offered, "the Type filter's choices (approvalKinds.ts) are not approval.Kinds")
}

// TestEveryPurposeHasAKind: a request filed for any purpose is found under one
// of the kinds, and by the condition that kind filters with.
func TestEveryPurposeHasAKind(t *testing.T) {
	purposes := declared(t, "Purpose")
	require.NotEmpty(t, purposes)
	for name, purpose := range purposes {
		kind := kindOf("", purpose)
		if !slices.Contains(Kinds, kind) {
			// Its kind is its subject's: a call, a plan or a file version.
			assert.Contains(t, []string{PurposeCallAllowance, PurposePlanSend, PurposeFileRead}, purpose, "%s has no kind", name)
			continue
		}
		assert.Contains(t, kindClauses[kind], "'"+purpose+"'", "a list of %s leaves out %s", kind, name)
	}
}

// pagedStore answers total requests a page at a time.
type pagedStore struct {
	*memStore
	total int
	asked []Filter
	fail  error
}

func (p *pagedStore) List(_ context.Context, f Filter) ([]Request, error) {
	p.asked = append(p.asked, f)
	return make([]Request, max(0, min(f.Limit, p.total-f.Offset))), p.fail
}

func (p *pagedStore) Count(context.Context, Filter) (int, error) { return p.total, p.fail }

// TestEveryReadsEachPage: past the most one page holds, the rest is read too,
// under the reader's own rule on each page.
func TestEveryReadsEachPage(t *testing.T) {
	ctx := context.Background()
	for _, total := range []int{0, 3, MaxLimit, MaxLimit*2 + 7} {
		st := &pagedStore{memStore: &memStore{}, total: total}
		s := &Service{Store: st}
		got, err := s.Every(ctx, Actor{Email: "jane@example.com"}, Filter{Status: StatusPending})
		require.NoError(t, err)
		assert.Len(t, got, total)
		for _, f := range st.asked {
			assert.Equal(t, "jane@example.com", f.Requester)
		}
		_, n, err := s.Page(ctx, Actor{Email: "jane@example.com"}, Filter{Limit: 25})
		require.NoError(t, err)
		assert.Equal(t, total, n)
	}
	s := &Service{Store: &pagedStore{memStore: &memStore{}, fail: errors.New("down")}}
	_, err := s.Every(ctx, Actor{Email: "jane@example.com"}, Filter{})
	require.Error(t, err)
	_, _, err = s.Page(ctx, Actor{Email: "jane@example.com"}, Filter{})
	require.Error(t, err)
	_, _, err = s.Page(ctx, Actor{}, Filter{})
	require.Error(t, err, "a caller with no address reads nothing")
}
