package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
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

func callText(t *testing.T, tk *Toolkit, in manageResourceInput) (out map[string]any, msg string, failed bool) {
	t.Helper()
	res, _, err := tk.handleManageResource(refCtx(""), nil, in)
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
	out, msg, failed := callText(t, tk, manageResourceInput{
		Action: "patch", Reference: "mcp:resource:res1", BaseVersion: 2,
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

	_, msg, failed := callText(t, tk, manageResourceInput{Action: "patch", Reference: "mcp:resource:res1", BaseVersion: 1, Edits: edit})
	require.True(t, failed)
	assert.Contains(t, msg, textpatch.CodeStaleBase)
	assert.Nil(t, w.replacedContent, "a stale base writes nothing")

	out, msg, failed := callText(t, tk, manageResourceInput{Action: "patch", Reference: "mcp:resource:res1", DryRun: true, Edits: edit})
	require.False(t, failed, msg)
	assert.Equal(t, true, out["dry_run"])
	assert.Nil(t, w.replacedContent, "a dry run writes nothing")

	_, msg, failed = callText(t, tk, manageResourceInput{
		Action: "patch", Reference: "mcp:resource:res1",
		Edits: []textpatch.Edit{{Find: "no such anchor", Replace: "x"}},
	})
	require.True(t, failed)
	assert.NotContains(t, msg, "far_away", "a failed anchor never repeats the file")

	// A file the caller can read but not change.
	w.existing.Scope, w.existing.ScopeID = resource.ScopePersona, "finance"
	_, msg, failed = callText(t, tk, manageResourceInput{Action: "patch", Reference: "mcp:resource:res1", Edits: edit})
	require.True(t, failed)
	assert.Contains(t, msg, "can read this file but not change it")
	assert.Nil(t, w.replacedContent)
	_, msg, failed = callText(t, tk, manageResourceInput{Action: "locate", Reference: "mcp:resource:res1", Find: "beta"})
	assert.False(t, failed, msg)

	w.existing.Scope, w.existing.ScopeID = resource.ScopeUser, "user1"
	w.replaceErr = errors.New("you cannot replace the content")
	_, msg, failed = callText(t, tk, manageResourceInput{Action: "patch", Reference: "mcp:resource:res1", Edits: edit})
	require.True(t, failed)
	assert.Contains(t, msg, "cannot replace")

	texts.textErr = errors.New("file mcp://user/user1/config/logo.png is not UTF-8 text")
	_, msg, failed = callText(t, tk, manageResourceInput{Action: "patch", Reference: "mcp:resource:res1", Edits: edit})
	require.True(t, failed)
	assert.Contains(t, msg, textpatch.CodeNotText)
	assert.Contains(t, msg, "not UTF-8 text")

	texts.textErr = nil
	texts.versions[2] = "a\x00b"
	_, msg, failed = callText(t, tk, manageResourceInput{Action: "stats", Reference: "mcp:resource:res1"})
	require.True(t, failed)
	assert.Contains(t, msg, "NUL")

	texts.headErr = errors.New("versions unreadable")
	_, msg, failed = callText(t, tk, manageResourceInput{Action: "stats", Reference: "mcp:resource:res1"})
	require.True(t, failed)
	assert.Contains(t, msg, "versions unreadable")

	w.getErr = errors.New("no")
	_, msg, failed = callText(t, tk, manageResourceInput{Action: "stats", Reference: "mcp:resource:res1"})
	require.True(t, failed)
	assert.Contains(t, msg, "no managed resource by that name that you can see")
}

func TestResourceReadVerbs(t *testing.T) {
	fx := resourceTextToolkit(t)
	tk, w := fx.tk, fx.w
	out, msg, failed := callText(t, tk, manageResourceInput{Action: "locate", Reference: "mcp:resource:res1", Find: `"dark_mode"`})
	require.False(t, failed, msg)
	assert.Contains(t, fmt.Sprint(out["matches"]), "line:3")

	out, msg, failed = callText(t, tk, manageResourceInput{Action: "get_content", Reference: "mcp:resource:res1", LineStart: 2, LineEnd: 2})
	require.False(t, failed, msg)
	assert.Contains(t, out["content"], `"beta": false`)
	assert.NotContains(t, out["content"], "dark_mode")
	assert.InDelta(t, 2, out["version"], 0)

	for _, action := range []string{"outline", "stats"} {
		out, msg, failed = callText(t, tk, manageResourceInput{Action: action, Reference: "mcp:resource:res1"})
		require.False(t, failed, msg)
		assert.Equal(t, "res1", out["resource_id"])
	}

	// By its address.
	w.located = w.existing
	out, msg, failed = callText(t, tk, manageResourceInput{Action: "stats", Reference: "mcp://user/user1/config/feature-flags.json"})
	require.False(t, failed, msg)
	assert.Equal(t, "res1", out["resource_id"])

	_, msg, failed = callText(t, tk, manageResourceInput{Action: "locate", Reference: "mcp:resource:res1", Pattern: "("})
	assert.True(t, failed, msg)
}

func TestDiffResource(t *testing.T) {
	fx := resourceTextToolkit(t)
	tk, texts := fx.tk, fx.texts
	out, msg, failed := callText(t, tk, manageResourceInput{Action: "diff", Reference: "mcp:resource:res1"})
	require.False(t, failed, msg)
	assert.InDelta(t, 1, out["from_version"], 0)
	assert.Contains(t, out["diff"], "+  \"beta\": false,")

	_, msg, failed = callText(t, tk, manageResourceInput{Action: "diff", Reference: "mcp:resource:res1", ToVersion: 9})
	require.True(t, failed)
	assert.Contains(t, msg, "versions 1 to 2")

	delete(texts.versions, 1)
	_, _, failed = callText(t, tk, manageResourceInput{Action: "diff", Reference: "mcp:resource:res1"})
	assert.True(t, failed, "a version no longer kept")
	texts.textErr = errors.New("gone")
	_, _, failed = callText(t, tk, manageResourceInput{Action: "diff", Reference: "mcp:resource:res1"})
	assert.True(t, failed)
}

func TestResourceTextRefusals(t *testing.T) {
	fx := resourceTextToolkit(t)
	tk := fx.tk
	_, msg, failed := callText(t, tk, manageResourceInput{Action: "stats"})
	assert.True(t, failed)
	assert.Contains(t, msg, "reference is required for stats")

	raw := json.RawMessage(`{"action":"patch","reference":"mcp:resource:res1","edits":[{"find":"\"beta\": false","replace":"x"}],"permanent":true}`)
	var in manageResourceInput
	require.NoError(t, json.Unmarshal(raw, &in))
	res, _, err := tk.handleManageResource(refCtx(""), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: raw}}, in)
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Contains(t, errTextOrBody(res), "patch does not take permanent")
	assert.Nil(t, fx.w.replacedContent)

	tk.resourceTexts = nil
	_, msg, failed = callText(t, tk, manageResourceInput{Action: "stats", Reference: "mcp:resource:res1"})
	assert.True(t, failed)
	assert.Contains(t, msg, "not available")
}

// TestManageAsset_ActsOnAssetsOnly holds #3692: a site's file and a file of the
// resource library are refused, naming the call to make.
func TestManageAsset_ActsOnAssetsOnly(t *testing.T) {
	fx := resourceTextToolkit(t)
	for id, want := range map[string]string{
		"mcp:site:shop/dev/index.html":               "manage_site command=patch with site=shop, environment=dev, path=index.html",
		"mcp:resource:res1":                          "manage_resource action=patch with reference=mcp:resource:res1",
		"mcp://user/user1/config/feature-flags.json": "manage_resource action=patch",
	} {
		res, _, err := fx.tk.handleManageAsset(refCtx(""), nil, manageAssetInput{Action: actionPatch, AssetID: id, Edits: []textpatch.Edit{{Find: "beta", Replace: "x"}}})
		require.NoError(t, err)
		assert.True(t, res.IsError)
		assert.Contains(t, errTextOrBody(res), want)
		assert.Nil(t, fx.w.replacedContent)
	}
}
