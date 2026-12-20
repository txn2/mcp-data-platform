package resourcetext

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

	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// finder finds one file by id or address.
type finder struct {
	res    *resource.Resource
	getErr error
}

func (f *finder) Get(_ context.Context, id string, _ resource.Claims) (*resource.Resource, error) {
	if f.getErr != nil || f.res == nil || (id != f.res.ID && id != f.res.URI) {
		return nil, errors.New("not found")
	}
	return f.res, nil
}

func (f *finder) Locate(_ context.Context, addr toolkit.ResourceAddress, _ resource.Claims) (*resource.Resource, string, error) {
	if f.res == nil || addr.Filename != f.res.Filename {
		return nil, "", nil
	}
	return f.res, f.res.URI, nil
}

// texts serves a file's versions as text.
type texts struct {
	versions map[int]string
	head     int
	headErr  error
	textErr  error
}

func (f *texts) Head(context.Context, *resource.Resource) (int, error) { return f.head, f.headErr }

func (f *texts) Text(_ context.Context, res *resource.Resource, version int, _ int64) (string, error) {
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

var flags = "{\n  \"beta\": false,\n  \"dark_mode\": true," + strings.Repeat("\n  \"pad\": 0,", 10) + "\n  \"far_away\": 1\n}\n"

// fixture is a service over one JSON file the caller owns, and what it wrote.
type fixture struct {
	svc      Service
	find     *finder
	texts    *texts
	written  []string
	failNext bool
}

func newFixture() *fixture {
	f := &fixture{
		find: &finder{res: &resource.Resource{
			ID: "res1", Scope: resource.ScopeUser, ScopeID: "user1", UploaderSub: "user1", Path: "config",
			Filename: "feature-flags.json", MIMEType: "application/json", URI: "mcp://user/user1/config/feature-flags.json",
		}},
		texts: &texts{versions: map[int]string{1: "{}\n", 2: flags}, head: 2},
	}
	f.svc = Service{
		Lookup:  resourcebatch.Lookup{Finder: f.find, ParseRef: func(r string) (string, error) { return strings.TrimPrefix(r, "mcp:resource:"), nil }},
		Texts:   f.texts,
		Limit:   1 << 20,
		Options: func(s textpatch.Syntax) textpatch.Options { return textpatch.Options{Syntax: s} },
		Revise: func(_ context.Context, _ *resource.Resource, body, _ string) (Revision, *mcp.CallToolResult) {
			if f.failNext {
				return Revision{}, toolkit.ErrorResult("you cannot replace the content")
			}
			f.written = append(f.written, body)
			return Revision{Version: 3, TableChanges: []string{"t on c now reads version 3."}, Note: " A site serves this folder."}, nil
		},
	}
	return f
}

var owner = resource.Claims{Sub: "user1"}

// call answers req as claims, decoded, or the refusal's text.
func (f *fixture) call(t *testing.T, claims resource.Claims, req Request) (out map[string]any, refusal string) {
	t.Helper()
	res := f.svc.Handle(context.Background(), claims, req)
	content, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok, "the answer is text")
	if res.IsError {
		return nil, content.Text
	}
	require.NoError(t, json.Unmarshal([]byte(content.Text), &out))
	return out, ""
}

var raise = []textpatch.Edit{{Find: `"beta": false`, Replace: `"beta": true`}}

func TestNames(t *testing.T) {
	for _, ref := range []string{"mcp:resource:abc", " mcp://user/u1/config/a.json", "mcp://global/a.csv"} {
		assert.True(t, Names(ref), ref)
	}
	for _, ref := range []string{"", "a1b2", "mcp:asset:a1", "mcp:site:docs/prod", "mcp://user/u1/"} {
		assert.False(t, Names(ref), ref)
	}
}

func TestPatchWritesTheNextVersion(t *testing.T) {
	f := newFixture()
	out, refusal := f.call(t, owner, Request{Action: ActionPatch, AssetID: "mcp:resource:res1", BaseVersion: 2, Edits: raise, ChangeSummary: "1 edit via patch"})
	require.Empty(t, refusal)
	assert.Equal(t, []string{strings.Replace(flags, `"beta": false`, `"beta": true`, 1)}, f.written, "only the anchored text changes")
	assert.InDelta(t, 3, out["version"], 0)
	assert.Equal(t, "mcp:resource:res1", out["reference"])
	assert.Equal(t, "1 edit via patch", out["change_summary"])
	assert.Equal(t, "Patched; recorded as version 3, restorable from the file's version history. The id, uri and filename are unchanged. "+
		"t on c now reads version 3. A site serves this folder.", out["message"])
	assert.NotContains(t, fmt.Sprint(out), "far_away", "the answer carries the diff's context, never the body")
}

func TestPatchRefusals(t *testing.T) {
	f := newFixture()
	_, refusal := f.call(t, owner, Request{Action: ActionPatch, AssetID: "mcp:resource:res1", BaseVersion: 1, Edits: raise})
	assert.Contains(t, refusal, textpatch.CodeStaleBase)

	out, refusal := f.call(t, owner, Request{Action: ActionPatch, AssetID: "mcp:resource:res1", DryRun: true, Edits: raise})
	require.Empty(t, refusal)
	assert.Equal(t, true, out["dry_run"])

	_, refusal = f.call(t, owner, Request{Action: ActionPatch, AssetID: "mcp:resource:res1", Edits: []textpatch.Edit{{Find: "no such anchor", Replace: "x"}}})
	assert.Contains(t, refusal, "no such anchor")
	assert.NotContains(t, refusal, "far_away", "a failed anchor never repeats the file")

	reader := resource.Claims{Sub: "someone-else"}
	_, refusal = f.call(t, reader, Request{Action: ActionPatch, AssetID: "mcp:resource:res1", Edits: raise})
	assert.Contains(t, refusal, "can read this file but not change it")
	_, refusal = f.call(t, reader, Request{Action: ActionLocate, AssetID: "mcp:resource:res1", Find: "beta"})
	assert.Empty(t, refusal, "reading needs no write right")

	f.failNext = true
	_, refusal = f.call(t, owner, Request{Action: ActionPatch, AssetID: "mcp:resource:res1", Edits: raise})
	assert.Contains(t, refusal, "cannot replace")
	assert.Empty(t, f.written, "nothing refused was written")
}

func TestUnreadableFiles(t *testing.T) {
	f := newFixture()
	f.texts.textErr = errors.New("file mcp://user/user1/config/logo.png is not UTF-8 text")
	_, refusal := f.call(t, owner, Request{Action: ActionPatch, AssetID: "mcp:resource:res1", Edits: raise})
	assert.Contains(t, refusal, textpatch.CodeNotText)
	assert.Contains(t, refusal, "not UTF-8 text")

	f.texts.textErr = nil
	f.texts.versions[2] = "a\x00b"
	_, refusal = f.call(t, owner, Request{Action: ActionStats, AssetID: "mcp:resource:res1"})
	assert.Contains(t, refusal, "NUL")

	f.texts.headErr = errors.New("versions unreadable")
	_, refusal = f.call(t, owner, Request{Action: ActionStats, AssetID: "mcp:resource:res1"})
	assert.Contains(t, refusal, "versions unreadable")

	f.find.getErr = errors.New("no")
	_, refusal = f.call(t, owner, Request{Action: ActionStats, AssetID: "mcp:resource:res1"})
	assert.Contains(t, refusal, resourcebatch.NotVisible)
}

func TestReads(t *testing.T) {
	f := newFixture()
	out, refusal := f.call(t, owner, Request{Action: ActionLocate, AssetID: "mcp:resource:res1", Find: `"dark_mode"`})
	require.Empty(t, refusal)
	assert.Contains(t, fmt.Sprint(out["matches"]), "line:3")

	out, refusal = f.call(t, owner, Request{Action: ActionGetContent, AssetID: "mcp:resource:res1", LineStart: 2, LineEnd: 2})
	require.Empty(t, refusal)
	assert.Contains(t, out["content"], `"beta": false`)
	assert.NotContains(t, out["content"], "dark_mode")
	assert.InDelta(t, 2, out["version"], 0)

	for _, action := range []string{ActionOutline, ActionStats} {
		out, refusal = f.call(t, owner, Request{Action: action, AssetID: "mcp://user/user1/config/feature-flags.json"})
		require.Empty(t, refusal)
		assert.Equal(t, "res1", out["resource_id"], "by its address")
	}

	_, refusal = f.call(t, owner, Request{Action: ActionLocate, AssetID: "mcp:resource:res1", Pattern: "("})
	assert.NotEmpty(t, refusal)
	_, refusal = f.call(t, owner, Request{Action: "update", AssetID: "mcp:resource:res1"})
	assert.Contains(t, refusal, "manage_resource does the rest")
}

func TestDiff(t *testing.T) {
	f := newFixture()
	out, refusal := f.call(t, owner, Request{Action: ActionDiff, AssetID: "mcp:resource:res1"})
	require.Empty(t, refusal)
	assert.InDelta(t, 1, out["from_version"], 0)
	assert.Contains(t, out["diff"], "+  \"beta\": false,")

	_, refusal = f.call(t, owner, Request{Action: ActionDiff, AssetID: "mcp:resource:res1", ToVersion: 9})
	assert.Contains(t, refusal, "versions 1 to 2")

	delete(f.texts.versions, 1)
	_, refusal = f.call(t, owner, Request{Action: ActionDiff, AssetID: "mcp:resource:res1"})
	assert.Contains(t, refusal, "no longer kept")
	f.texts.textErr = errors.New("gone")
	_, refusal = f.call(t, owner, Request{Action: ActionDiff, AssetID: "mcp:resource:res1"})
	assert.NotEmpty(t, refusal)
}
