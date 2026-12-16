package resourcebatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

func TestTargetsRefusesWhatItCannotDo(t *testing.T) {
	over := make([]string, Max+1)
	for i := range over {
		over[i] = fmt.Sprintf("f%d.csv", i)
	}
	for name, c := range map[string]struct {
		refs, names []string
		single      bool
	}{
		"over the limit":      {names: over},
		"both lists":          {refs: []string{"a"}, names: []string{"b"}},
		"a list and one file": {refs: []string{"a"}, single: true},
		"only empty names":    {names: []string{" ", ""}},
	} {
		got, refusal := Targets(c.refs, c.names, c.single)
		assert.Nil(t, got, name)
		assert.Contains(t, refusal, "Nothing was deleted", name)
	}
	got, refusal := Targets(nil, []string{"a.csv", " a.csv ", "b.csv"}, false)
	assert.Empty(t, refusal)
	assert.Equal(t, []Target{{Filename: "a.csv"}, {Filename: "b.csv"}}, got, "a name given twice is one file")
	got, _ = Targets([]string{"mcp:resource:r1"}, nil, false)
	assert.Equal(t, []Target{{Reference: "mcp:resource:r1"}}, got)
}

// finder sees only the files in seen.
type finder struct {
	seen   map[string]*resource.Resource
	failed bool
	asked  toolkit.ResourceAddress
}

func (f *finder) Get(_ context.Context, id string, _ resource.Claims) (*resource.Resource, error) {
	if r := f.seen[id]; r != nil {
		return r, nil
	}
	return nil, errors.New("not found")
}

func (f *finder) Locate(_ context.Context, addr toolkit.ResourceAddress, _ resource.Claims) (*resource.Resource, string, error) {
	f.asked = addr
	if f.failed {
		return nil, "", errors.New("you cannot read that library")
	}
	return f.seen[addr.Filename], "", nil
}

func parseRef(ref string) (string, error) {
	if id, ok := strings.CutPrefix(ref, "mcp:resource:"); ok {
		return id, nil
	}
	return "", errors.New("acts on managed resources only")
}

// A file the caller cannot see, at an address or by reference, reads in the
// same words as one that is not there.
func TestFindNeverRevealsAFileTheCallerCannotSee(t *testing.T) {
	r1 := &resource.Resource{ID: "r1"}
	f := &finder{seen: map[string]*resource.Resource{"r1": r1, "a.csv": r1}}
	lookup := Lookup{Finder: f, Folder: toolkit.ResourceAddress{Scope: "user", Path: "exports"}, ParseRef: parseRef}
	ctx := context.Background()

	got, reason := lookup.Find(ctx, resource.Claims{}, Target{Reference: "mcp:resource:r1"})
	assert.Equal(t, r1, got)
	assert.Empty(t, reason)
	got, _ = lookup.Find(ctx, resource.Claims{}, Target{Filename: "a.csv"})
	assert.Equal(t, r1, got)
	assert.Equal(t, toolkit.ResourceAddress{Scope: "user", Path: "exports", Filename: "a.csv"}, f.asked)

	for _, target := range []Target{{Reference: "mcp:resource:hidden"}, {Filename: "hidden.csv"}, {Reference: "mcp://user/u2/x/hidden.csv"}} {
		_, reason = lookup.Find(ctx, resource.Claims{}, target)
		assert.Equal(t, NotVisible, reason, target)
	}
	f.failed = true
	_, reason = lookup.Find(ctx, resource.Claims{}, Target{Reference: "mcp://persona/ops/a.csv"})
	assert.Equal(t, NotVisible, reason, "a library the caller cannot read reads as nothing there")

	_, reason = lookup.Find(ctx, resource.Claims{}, Target{Reference: "mcp:asset:a1"})
	assert.Contains(t, reason, "managed resources only")
	_, reason = lookup.Find(ctx, resource.Claims{}, Target{Reference: "mcp://user/u1/"})
	assert.Contains(t, reason, "is neither an mcp:resource:<id> reference nor an mcp:// address")
}

func TestAddressOfURI(t *testing.T) {
	got, ok := AddressOfURI("mcp://persona/analyst/reports/q3/summary.csv")
	require.True(t, ok)
	assert.Equal(t, toolkit.ResourceAddress{Scope: "persona", ScopeID: "analyst", Path: "reports/q3", Filename: "summary.csv"}, got)
	got, ok = AddressOfURI("mcp://global/top.csv")
	require.True(t, ok)
	assert.Equal(t, toolkit.ResourceAddress{Scope: "global", Filename: "top.csv"}, got)
	_, ok = AddressOfURI("not a uri")
	assert.False(t, ok)
}

func TestTargetsForAnotherAction(t *testing.T) {
	_, refusal := TargetsFor(nil, []string{"a", "b", "c"}, false, 2, "copied")
	assert.Equal(t, "at most 2 files per call; this one names 3. Nothing was copied", refusal)
	_, refusal = TargetsFor(nil, nil, false, 2, "moved")
	assert.Contains(t, refusal, "Nothing was moved")
	assert.Equal(t, "Copied 11 of 12 files, each as its own call would be. 1 skipped; each skipped file says why.", Done("Copied", 12, 11, 1))
	assert.Equal(t, "Moved 2 of 2 files, each as its own call would be.", Done("Moved", 2, 2, 0))
}

func TestMessageSaysWhatTheCallDid(t *testing.T) {
	assert.Equal(t, "Deleted 3 of 3 files, each with its version history.", Message(3, 3, 0, 0))
	got := Message(3, 2, 1, 1)
	assert.Contains(t, got, "Deleted 2 of 3 files")
	assert.Contains(t, got, "1 skipped; each skipped file says why.")
	assert.Contains(t, got, "1 were forced past what still pointed at them")
}
