package projectwire

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// scriptListing answers List from a fixed set, matching Search as the
// store's free text does.
type scriptListing struct {
	all []script.Script
	err error
}

func (l scriptListing) List(_ context.Context, f script.ListFilter) ([]script.Script, error) {
	if l.err != nil {
		return nil, l.err
	}
	var out []script.Script
	for _, s := range l.all {
		if strings.Contains(s.Name, f.Search) || strings.Contains(s.DisplayName, f.Search) {
			out = append(out, s)
		}
	}
	return out, nil
}

func lookupResolver() *items {
	return &items{
		scripts: scriptGetter{byID[script.Script]{"s-1": {ID: "s-1", Name: "nightly-sync"}}},
		scriptList: scriptListing{all: []script.Script{
			{ID: "s-1", Name: "nightly-sync", OwnerEmail: "priya@example.com"},
			{ID: "s-2", Name: "nightly-sync-v2", OwnerEmail: "priya@example.com"},
			{ID: "s-3", Name: "shared", OwnerEmail: "sam@example.com"},
			{ID: "s-4", Name: "shared", OwnerEmail: "alex@example.com"},
		}},
	}
}

// TestLookupID_AutomationByIDReferenceOrName (#3002).
func TestLookupID_AutomationByIDReferenceOrName(t *testing.T) {
	it, ctx := lookupResolver(), context.Background()
	for item, want := range map[string]string{
		"s-1":             "s-1",
		"mcp:script:s-9":  "s-9",
		"nightly-sync":    "s-1",
		"nobody-has-this": "nobody-has-this",
	} {
		got, err := it.LookupID(ctx, project.Actor{}, project.KindAutomation, item)
		require.NoError(t, err, item)
		assert.Equal(t, want, got, item)
	}
	_, err := it.LookupID(ctx, project.Actor{}, project.KindAutomation, "shared")
	var r *project.RefusedError
	require.ErrorAs(t, err, &r)
	assert.Contains(t, r.Msg, "2 automations are named \"shared\", owned by alex@example.com, sam@example.com")

	it.scriptList = scriptListing{err: errors.New("db down")}
	_, err = it.LookupID(ctx, project.Actor{}, project.KindAutomation, "nightly")
	assert.ErrorContains(t, err, "db down")
	it.scriptList = nil
	got, err := it.LookupID(ctx, project.Actor{}, project.KindAutomation, "nightly")
	require.NoError(t, err)
	assert.Equal(t, "nightly", got)
}

// TestLookupID_FolderNeedsItsLibrary: a plain path is refused naming the
// accepted forms; every other kind's item is its id.
func TestLookupID_FolderNeedsItsLibrary(t *testing.T) {
	it, ctx := lookupResolver(), context.Background()
	_, err := it.LookupID(ctx, project.Actor{}, project.KindResourceFolder, "reports/2026")
	require.Error(t, err)
	for _, form := range []string{"global/", "persona/<name>/", "user/<id>/", "scope"} {
		assert.Contains(t, err.Error(), form)
	}
	for _, ok := range []string{"global/reports/2026", "persona/finance/reports", "user/u-1/x", "project/p-1/x"} {
		got, err := it.LookupID(ctx, project.Actor{}, project.KindResourceFolder, ok)
		require.NoError(t, err, ok)
		assert.Equal(t, ok, got)
	}
	got, err := it.LookupID(ctx, project.Actor{}, project.KindAsset, "a1")
	require.NoError(t, err)
	assert.Equal(t, "a1", got)
}
