package portal

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// TestVersionRead_TheOwnerReadsAnyKeptVersion holds #3161: every read-only
// content action reads the version asked for and says which it read.
func TestVersionRead_TheOwnerReadsAnyKeptVersion(t *testing.T) {
	f := publishedFixture(t)
	for version, want := range map[int]string{1: "Revenue grew 12%", 2: "Revenue grew 13%", 3: "Revenue grew 14%", 0: "Revenue grew 14%"} {
		got, result := f.call(t, manageAssetInput{Action: actionGetContent, Version: version})
		require.False(t, result.IsError, errorText(t, result))
		assert.Contains(t, got["content"], want)
		if version > 0 {
			assert.InDelta(t, version, got[fieldVersion], 0)
		}
	}

	got, result := f.call(t, manageAssetInput{Action: actionLocate, Version: 2, Find: "13%"})
	require.False(t, result.IsError, errorText(t, result))
	assert.InDelta(t, 2, got[fieldVersion], 0)
	assert.InDelta(t, 1, got[textpatch.FieldCount], 0)
	for _, action := range []string{actionOutline, actionStats} {
		got, result = f.call(t, manageAssetInput{Action: action, Version: 2})
		require.False(t, result.IsError, errorText(t, result))
		assert.InDelta(t, 2, got[fieldVersion], 0, action)
	}
}

// TestVersionRead_AVersionNotKeptNamesTheOnesThatAre: a pruned version and one
// that never existed are refused naming what the asset keeps.
func TestVersionRead_AVersionNotKeptNamesTheOnesThatAre(t *testing.T) {
	f := publishedFixture(t)
	vs, ok := f.tk.versionStore.(*inMemoryVersionStore)
	require.True(t, ok)
	vs.versions[f.assetID] = vs.versions[f.assetID][1:]
	for _, version := range []int{1, 9} {
		_, result := f.call(t, manageAssetInput{Action: actionGetContent, Version: version})
		require.True(t, result.IsError)
		assert.Contains(t, errorText(t, result), "it keeps versions 2 to 3")
	}
	_, result := f.call(t, manageAssetInput{Action: actionGetContent, Version: -1})
	require.True(t, result.IsError)
	assert.Contains(t, errorText(t, result), "not a version number")
}

// TestVersionRead_AReaderNeverReadsPastThePublishedVersion: the refusal is the
// same for an unpublished version and one that never existed, for each action,
// and holds nothing of what was saved since.
func TestVersionRead_AReaderNeverReadsPastThePublishedVersion(t *testing.T) {
	for _, history := range []bool{false, true} {
		f := publishedFixture(t)
		asViewer(f)
		f.tk.historyAllowed = func(string) bool { return history }
		for _, action := range []string{actionGetContent, actionLocate, actionOutline, actionStats} {
			_, missing := f.call(t, manageAssetInput{Action: action, Version: 9, Find: "Revenue"})
			require.True(t, missing.IsError)
			for _, version := range []int{2, 3} {
				_, result := f.call(t, manageAssetInput{Action: action, Version: version, Find: "Revenue"})
				require.True(t, result.IsError, "%s of version %d", action, version)
				assert.Contains(t, errorText(t, result), "you are served version 1")
				assert.Equal(t, errorText(t, missing), errorText(t, result))
			}
		}
		got, result := f.call(t, manageAssetInput{Action: actionGetContent, Version: 1})
		require.False(t, result.IsError, errorText(t, result))
		assert.Contains(t, got["content"], "Revenue grew 12%")
	}
}

// failingVersions reads no version.
type failingVersions struct{ portal.VersionStore }

func (failingVersions) GetByVersion(context.Context, string, int) (*portal.AssetVersion, error) {
	return nil, errors.New("connection reset")
}

// A store that fails is not a version the asset lacks.
func TestVersionRead_AFailedReadIsNotAMissingVersion(t *testing.T) {
	f := publishedFixture(t)
	f.tk.versionStore = failingVersions{f.tk.versionStore}
	_, result := f.call(t, manageAssetInput{Action: actionGetContent, Version: 2})
	require.True(t, result.IsError)
	assert.Contains(t, errorText(t, result), "failed to read version 2")
	assert.NotContains(t, errorText(t, result), "keeps")
}
