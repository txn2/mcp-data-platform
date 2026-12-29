package appwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// pagesOfTest is a site of dana's with one page, whose reads are counted.
type pagesOfTest struct {
	reads int
	err   error
}

func (*pagesOfTest) EnvironmentOwner(_ context.Context, name, _ string) (string, error) {
	if name != "shop" {
		return "", site.ErrNotFound
	}
	return "Dana@example.com", nil
}

func (p *pagesOfTest) LocateTree(_ context.Context, _ sitesvc.Actor, _ site.Ref, _ textpatch.LocateQuery, page sitepatch.Page) (*sitepatch.TreeMatches, error) {
	p.reads++
	if p.err != nil {
		return nil, p.err
	}
	return &sitepatch.TreeMatches{Release: page.Release, Files: []sitepatch.FileMatches{
		{Path: "index.html", Matches: []textpatch.Match{{Context: `fetch("/endpoints/orders")`}, {Context: `fetch("/endpoints/orders/1")`}}},
	}}, nil
}

// Only who owns the site, and an administrator, learn what its pages call, and
// the files of a release are read once.
func TestSiteCalls(t *testing.T) {
	p := &pagesOfTest{}
	c := &siteCalls{pages: p, held: map[string][]string{}}
	ctx := context.Background()
	for _, who := range []application.Actor{{Email: "dana@example.com"}, {Email: "admin@example.com", Admin: true}} {
		calls, read := c.of(ctx, who, "shop/prod", 3)
		assert.True(t, read)
		assert.Equal(t, []string{"orders"}, calls)
	}
	assert.Equal(t, 1, p.reads)
	_, read := c.of(ctx, application.Actor{Email: "sam@example.com"}, "shop/prod", 3)
	assert.False(t, read, "what is held is for the same people")
	_, read = c.of(ctx, application.Actor{Admin: true}, "gone/prod", 3)
	assert.False(t, read)
	_, read = c.of(ctx, application.Actor{Admin: true}, "nonsense", 3)
	assert.False(t, read)

	p.err = errors.New("down")
	_, read = c.of(ctx, application.Actor{Admin: true}, "shop/prod", 4)
	assert.False(t, read, "a read that failed is not held as no calls")
	p.err = nil
	_, read = c.of(ctx, application.Actor{Admin: true}, "shop/prod", 4)
	assert.True(t, read)
}
