package assetrefs_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// listedResources is a library that lists its folders, as the store does.
type listedResources struct {
	*fakeResources
	files []resource.Resource
	calls int
	err   error
}

func (l *listedResources) List(context.Context, resource.Filter) ([]resource.Resource, int, error) {
	l.calls++
	return l.files, len(l.files), l.err
}

func suggesting(err error) (*assetrefs.Declarer, *listedResources) {
	file := func(scope resource.Scope, scopeID, folder, name string) resource.Resource {
		prefix := "mcp://global/"
		if scope == resource.ScopePersona {
			prefix = "mcp://persona/" + scopeID + "/"
		}
		return resource.Resource{ID: name, Scope: scope, ScopeID: scopeID, Path: folder, Filename: name, URI: prefix + folder + "/" + name}
	}
	lib := &listedResources{fakeResources: fixtureResources(), err: err, files: []resource.Resource{
		file(resource.ScopeGlobal, "", "brand", "photo.png"), file(resource.ScopeGlobal, "", "brand", "banner-large.png"),
		file(resource.ScopeGlobal, "", "brand/old", "photo.jpeg"), file(resource.ScopePersona, "finance", "brand", "missing.svg"),
	}}
	d := assetrefs.NewDeclarer(newFakeRefs(), fixtureAssets())
	d.BindResources(lib, "")
	return d, lib
}

func TestResolve_NamesEveryReferenceItRefuses(t *testing.T) {
	d, lib := suggesting(nil)
	_, err := d.Resolve(t.Context(), []string{
		logoURI, "mcp://global/brand/photo.jpg", "mcp://global/brand/baner-large.png", missingResourceURI, closedAssetRef, "https://example.com/x",
	}, analystAuthor(), "")
	require.ErrorIs(t, err, assetrefs.ErrRefused)
	msg := err.Error()
	assert.Contains(t, msg, "5 references cannot be used")
	assert.Contains(t, msg, `"mcp://global/brand/photo.jpg" (did you mean "mcp://global/brand/photo.png"?)`)
	assert.Contains(t, msg, `(did you mean "mcp://global/brand/banner-large.png"?)`)
	assert.Contains(t, msg, closedAssetRef)
	assert.Contains(t, msg, "https://example.com/x")
	assert.Equal(t, 1, strings.Count(msg, assetrefs.ErrRefused.Error()))
	assert.NotContains(t, msg, "finance", "a file this author cannot read is never named")
	assert.NotContains(t, msg, "photo.jpeg", "only the same folder")
	assert.Equal(t, 1, lib.calls, "one folder is listed once")
}

func TestResolve_SuggestsNothingOfALibraryTheAuthorCannotSee(t *testing.T) {
	d, lib := suggesting(nil)
	_, err := d.Resolve(t.Context(), []string{"mcp://persona/finance/brand/missing.png"}, analystAuthor(), "")
	require.ErrorIs(t, err, assetrefs.ErrRefused)
	assert.NotContains(t, err.Error(), "did you mean")
	assert.Zero(t, lib.calls)

	_, err = d.Resolve(t.Context(), []string{"mcp://persona/finance/brand/missing.png"}, financeAuthor(), "")
	assert.ErrorContains(t, err, "missing.svg")
}

func TestResolve_AListingThatFailsStillRefuses(t *testing.T) {
	d, lib := suggesting(errStore)
	lib.files = nil
	_, err := d.Resolve(t.Context(), []string{missingResourceURI}, analystAuthor(), "")
	require.ErrorIs(t, err, assetrefs.ErrRefused)
	assert.NotContains(t, err.Error(), "did you mean")
}
