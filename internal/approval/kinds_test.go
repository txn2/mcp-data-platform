package approval

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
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

// TestEveryKindIsAFilter: a kind of request the server knows is one a list
// filters by (#3556). What the Approvals page offers is apprlist.Types, which
// apprlist's TestEveryPurposeIsAType holds.
func TestEveryKindIsAFilter(t *testing.T) {
	kinds := declared(t, "Kind")
	require.NotEmpty(t, kinds)
	for name, kind := range kinds {
		assert.Contains(t, Kinds, kind, "%s is not in Kinds", name)
		assert.Contains(t, kindClauses, kind, "a list filtered by %s would answer every request", name)
	}
	assert.Len(t, kinds, len(Kinds))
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

// TestAPageIsCountedUnderTheReadersOwnRule holds that a page and its number
// are asked for with the reader's own reach.
func TestAPageIsCountedUnderTheReadersOwnRule(t *testing.T) {
	ctx := context.Background()
	st := &pagedStore{memStore: &memStore{}, total: 57}
	s := &Service{Store: st}
	got, n, err := s.Page(ctx, Actor{Email: "jane@example.com"}, Filter{Limit: 25})
	require.NoError(t, err)
	assert.Equal(t, 57, n)
	assert.Len(t, got, 25)
	require.Len(t, st.asked, 1)
	assert.Equal(t, "jane@example.com", st.asked[0].Requester)

	s = &Service{Store: &pagedStore{memStore: &memStore{}, fail: errors.New("down")}}
	_, _, err = s.Page(ctx, Actor{Email: "jane@example.com"}, Filter{})
	require.Error(t, err)
	_, _, err = s.Page(ctx, Actor{}, Filter{})
	require.Error(t, err, "a caller with no address reads nothing")
}
