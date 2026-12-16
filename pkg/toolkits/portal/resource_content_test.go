package portal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// fakeTexts serves a resource's versions as text.
type fakeTexts struct {
	versions map[int]string
	head     int
	headErr  error
	textErr  error
}

func (f *fakeTexts) Head(context.Context, *resource.Resource) (int, error) { return f.head, f.headErr }

func (f *fakeTexts) Text(_ context.Context, res *resource.Resource, version int, _ int64) (string, error) {
	if f.textErr != nil {
		return "", f.textErr
	}
	if version == 0 {
		version = f.head
	}
	body, ok := f.versions[version]
	if !ok {
		return "", fmt.Errorf("file %s: version %d is no longer kept", res.URI, version)
	}
	return body, nil
}

var flagsJSON = "{\n  \"beta\": false,\n  \"dark_mode\": true," + strings.Repeat("\n  \"pad\": 0,", 10) + "\n  \"far_away\": 1\n}\n"

// textFixture is a toolkit reading a resource's text, and the fakes behind it.
type textFixture struct {
	tk    *Toolkit
	w     *fakeResourceWriter
	texts *fakeTexts
	holds *fakeHolds
}

func resourceTextToolkit(t *testing.T) textFixture {
	t.Helper()
	tk, w, holds := lifecycleToolkit(t)
	w.existing = &resource.Resource{
		ID: "res1", Scope: resource.ScopeUser, ScopeID: "user1", Path: "config", Filename: "feature-flags.json",
		MIMEType: "application/json", URI: "mcp://user/user1/config/feature-flags.json", S3Key: "k",
	}
	texts := &fakeTexts{versions: map[int]string{1: "{}\n", 2: flagsJSON}, head: 2}
	tk.SetResourceTexts(texts)
	return textFixture{tk: tk, w: w, texts: texts, holds: holds}
}

func callAsset(t *testing.T, tk *Toolkit, in manageAssetInput) (out map[string]any, msg string, failed bool) {
	t.Helper()
	res, _, err := tk.handleManageAsset(refCtx(""), nil, in)
	require.NoError(t, err)
	if res.IsError {
		return nil, errTextOrBody(res), true
	}
	return decodeMap(t, res), "", false
}

func TestPatchResourceWritesTheNextVersion(t *testing.T) {
	fx := resourceTextToolkit(t)
	tk, w, holds := fx.tk, fx.w, fx.holds
	w.version = 3
	holds.holds = ResourceHolds{Sites: 1}
	out, msg, failed := callAsset(t, tk, manageAssetInput{
		Action: "patch", AssetID: "mcp:resource:res1", BaseVersion: 2,
		Edits: []textpatch.Edit{{Find: `"beta": false`, Replace: `"beta": true`}},
	})
	require.False(t, failed, msg)
	assert.Equal(t, strings.Replace(flagsJSON, `"beta": false`, `"beta": true`, 1), string(w.replacedContent),
		"only the anchored text changes")
	assert.Equal(t, "res1", w.gotID)
	assert.Equal(t, "application/json", w.replaced.MIMEType)
	assert.Equal(t, "1 edit via patch", w.replaced.ChangeSummary)
	assert.InDelta(t, 3, out["version"], 0)
	assert.Equal(t, "mcp:resource:res1", out["reference"])
	assert.Contains(t, out["message"], "version 3")
	assert.Contains(t, out["message"], "A site serves this folder")
	assert.NotContains(t, fmt.Sprint(out), "far_away", "the answer carries the diff's context, never the body")
}

func TestPatchResourceRefusals(t *testing.T) {
	fx := resourceTextToolkit(t)
	tk, w, texts := fx.tk, fx.w, fx.texts
	edit := []textpatch.Edit{{Find: `"beta": false`, Replace: `"beta": true`}}

	_, msg, failed := callAsset(t, tk, manageAssetInput{Action: "patch", AssetID: "mcp:resource:res1", BaseVersion: 1, Edits: edit})
	require.True(t, failed)
	assert.Contains(t, msg, textpatch.CodeStaleBase)
	assert.Nil(t, w.replacedContent, "a stale base writes nothing")

	out, msg, failed := callAsset(t, tk, manageAssetInput{Action: "patch", AssetID: "mcp:resource:res1", DryRun: true, Edits: edit})
	require.False(t, failed, msg)
	assert.Equal(t, true, out["dry_run"])
	assert.Nil(t, w.replacedContent, "a dry run writes nothing")

	_, msg, failed = callAsset(t, tk, manageAssetInput{
		Action: "patch", AssetID: "mcp:resource:res1",
		Edits: []textpatch.Edit{{Find: "no such anchor", Replace: "x"}},
	})
	require.True(t, failed)
	assert.NotContains(t, msg, "far_away", "a failed anchor never repeats the file")

	// A file the caller can read but not change.
	w.existing.Scope, w.existing.ScopeID = resource.ScopePersona, "finance"
	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "patch", AssetID: "mcp:resource:res1", Edits: edit})
	require.True(t, failed)
	assert.Contains(t, msg, "can read this file but not change it")
	assert.Nil(t, w.replacedContent)
	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "locate", AssetID: "mcp:resource:res1", Find: "beta"})
	assert.False(t, failed, msg)

	w.existing.Scope, w.existing.ScopeID = resource.ScopeUser, "user1"
	w.replaceErr = errors.New("you cannot replace the content")
	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "patch", AssetID: "mcp:resource:res1", Edits: edit})
	require.True(t, failed)
	assert.Contains(t, msg, "cannot replace")

	texts.textErr = errors.New("file mcp://user/user1/config/logo.png is not UTF-8 text")
	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "patch", AssetID: "mcp:resource:res1", Edits: edit})
	require.True(t, failed)
	assert.Contains(t, msg, textpatch.CodeNotText)
	assert.Contains(t, msg, "not UTF-8 text")

	texts.textErr = nil
	texts.versions[2] = "a\x00b"
	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "stats", AssetID: "mcp:resource:res1"})
	require.True(t, failed)
	assert.Contains(t, msg, "NUL")

	texts.headErr = errors.New("versions unreadable")
	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "stats", AssetID: "mcp:resource:res1"})
	require.True(t, failed)
	assert.Contains(t, msg, "versions unreadable")

	w.getErr = errors.New("no")
	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "stats", AssetID: "mcp:resource:res1"})
	require.True(t, failed)
	assert.Contains(t, msg, "no managed resource by that name that you can see")
}

func TestResourceReadVerbs(t *testing.T) {
	fx := resourceTextToolkit(t)
	tk, w := fx.tk, fx.w
	out, msg, failed := callAsset(t, tk, manageAssetInput{Action: "locate", AssetID: "mcp:resource:res1", Find: `"dark_mode"`})
	require.False(t, failed, msg)
	assert.Contains(t, fmt.Sprint(out["matches"]), "line:3")

	out, msg, failed = callAsset(t, tk, manageAssetInput{Action: "get_content", AssetID: "mcp:resource:res1", LineStart: 2, LineEnd: 2})
	require.False(t, failed, msg)
	assert.Contains(t, out["content"], `"beta": false`)
	assert.NotContains(t, out["content"], "dark_mode")
	assert.InDelta(t, 2, out["version"], 0)

	for _, action := range []string{"outline", "stats"} {
		out, msg, failed = callAsset(t, tk, manageAssetInput{Action: action, AssetID: "mcp:resource:res1"})
		require.False(t, failed, msg)
		assert.Equal(t, "res1", out["resource_id"])
	}

	// By its address.
	w.located = w.existing
	out, msg, failed = callAsset(t, tk, manageAssetInput{Action: "stats", AssetID: "mcp://user/user1/config/feature-flags.json"})
	require.False(t, failed, msg)
	assert.Equal(t, "res1", out["resource_id"])

	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "locate", AssetID: "mcp:resource:res1", Pattern: "("})
	assert.True(t, failed, msg)
}

func TestDiffResource(t *testing.T) {
	fx := resourceTextToolkit(t)
	tk, texts := fx.tk, fx.texts
	out, msg, failed := callAsset(t, tk, manageAssetInput{Action: "diff", AssetID: "mcp:resource:res1"})
	require.False(t, failed, msg)
	assert.InDelta(t, 1, out["from_version"], 0)
	assert.Contains(t, out["diff"], "+  \"beta\": false,")

	_, msg, failed = callAsset(t, tk, manageAssetInput{Action: "diff", AssetID: "mcp:resource:res1", ToVersion: 9})
	require.True(t, failed)
	assert.Contains(t, msg, "versions 1 to 2")

	delete(texts.versions, 1)
	_, _, failed = callAsset(t, tk, manageAssetInput{Action: "diff", AssetID: "mcp:resource:res1"})
	assert.True(t, failed, "a version no longer kept")
	texts.textErr = errors.New("gone")
	_, _, failed = callAsset(t, tk, manageAssetInput{Action: "diff", AssetID: "mcp:resource:res1"})
	assert.True(t, failed)
}

func TestResourceTargetRefusesWhatDoesNotApply(t *testing.T) {
	tk := resourceTextToolkit(t).tk
	for _, in := range []manageAssetInput{
		{Action: "update", AssetID: "mcp:resource:res1"},
		{Action: "patch", AssetID: "mcp:resource:res1", References: []string{"mcp:resource:x"}},
	} {
		_, msg, failed := callAsset(t, tk, in)
		assert.True(t, failed, in.Action)
		assert.NotEmpty(t, msg)
	}
	tk.resourceTexts = nil
	_, msg, failed := callAsset(t, tk, manageAssetInput{Action: "stats", AssetID: "mcp:resource:res1"})
	assert.True(t, failed)
	assert.Contains(t, msg, "not available")
}
