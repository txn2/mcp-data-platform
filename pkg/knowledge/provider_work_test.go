package knowledge

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

type namedProvider struct{ name string }

func (p namedProvider) Name() string                               { return p.name }
func (namedProvider) Scope() Scope                                 { return ScopePerUser }
func (namedProvider) Search(context.Context, Query) ([]Hit, error) { return nil, nil }

func TestRouterAdd(t *testing.T) {
	r := NewRouter(nil, nil)
	before := len(r.providers)
	r.Add(namedProvider{name: SourceWork})
	r.Add(namedProvider{name: SourceWork})
	r.Add(nil)
	assert.Len(t, r.providers, before+1, "a second provider of a held name is ignored")
	var none *Router
	none.Add(namedProvider{name: SourceWork})
	assert.Contains(t, KnownSources(), SourceWork)
}
