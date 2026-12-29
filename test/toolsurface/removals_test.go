package toolsurface

import (
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func toolWith(name, schema string) *mcp.Tool {
	return &mcp.Tool{Name: name, InputSchema: jsonValue(schema)}
}

// jsonValue is a schema as a client receives it.
type jsonValue string

func (v jsonValue) MarshalJSON() ([]byte, error) { return []byte(v), nil }

func toolsOf(t *testing.T, tools ...*mcp.Tool) Surface {
	t.Helper()
	s, err := OfTools(tools)
	require.NoError(t, err)
	return s
}

// Each thing a release can take from a tool's callers is named, and what it
// adds is not.
func TestToolRemovals(t *testing.T) {
	const was = `{"type":"object","required":["name"],"properties":{
		"name":{"type":"string"},"action":{"enum":["list","get","delete"]},"extra":true,
		"blocks":{"type":"array","items":{"type":"object","required":["old"],"properties":{"old":{"type":"string"},"mode":{"enum":["a","b"]}}}}}}`
	for name, tc := range map[string]struct {
		is   string
		want []string
	}{
		"nothing": {was, nil},
		"additions only": {`{"type":"object","required":["name"],"properties":{
			"name":{"type":"string"},"action":{"enum":["list","get","delete","copy"]},"extra":{},"new":{"type":"string"},
			"filter":{"type":"object","required":["field"],"properties":{"field":{"type":"string"}}},
			"blocks":{"type":"array","items":{"type":"object","required":["old"],"properties":{"old":{},"mode":{"enum":["a","b","c"]}}}}}}`, nil},
		"a parameter": {`{"properties":{"name":{},"extra":{},"blocks":{"items":{"properties":{"old":{},"mode":{}}}}}}`, []string{"tool-parameter t action"}},
		"an object is named once, not with its fields": {`{"properties":{"name":{},"extra":{},"action":{}}}`, []string{"tool-parameter t blocks"}},
		"a verb, and a value inside an array": {
			`{"properties":{"name":{},"extra":{},"action":{"enum":["list","get"]},
			"blocks":{"items":{"properties":{"old":{},"mode":{"enum":["b"]}}}}}}`,
			[]string{"tool-value t action=delete", "tool-value t blocks[].mode=a"},
		},
		"newly required, one that was there and one that was not": {
			`{"required":["name","extra","fresh"],"properties":{
			"name":{},"extra":{},"fresh":{},"action":{},"blocks":{"items":{"required":["mode"],"properties":{"old":{},"mode":{}}}}}}`,
			[]string{"tool-required t blocks[].mode", "tool-required t extra", "tool-required t fresh"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, ToolRemovals(toolsOf(t, toolWith("t", was)), toolsOf(t, toolWith("t", tc.is))))
		})
	}
	prev := toolsOf(t, toolWith("t", was), toolWith("gone", `{}`), toolWith("upstream__tool", `{}`))
	assert.Equal(t, []string{"tool gone"}, ToolRemovals(prev, toolsOf(t, toolWith("t", was))), "a gateway tool is the upstream's")
}

// A type that contains itself is read once, and a union's branches are all read.
func TestToolRemovals_ReferencesAndUnions(t *testing.T) {
	prev := toolsOf(t, toolWith("t", `{"properties":{"node":{"$ref":"#/$defs/Node"}},
		"$defs":{"Node":{"properties":{"id":{},"children":{"items":{"$ref":"#/$defs/Node"}}}}}}`))
	next := toolsOf(t, toolWith("t", `{"properties":{"node":{"anyOf":[{"type":"null"},{"properties":{"children":{}}}]}}}`))
	assert.Equal(t, []string{"tool-parameter t node.id"}, ToolRemovals(prev, next))
}

func TestRouteRemovals(t *testing.T) {
	read := func(doc string) Surface {
		s, err := OfSwagger([]byte(doc))
		require.NoError(t, err)
		return s
	}
	prev := read(`{"paths":{
		"/a/{id}":{"get":{"parameters":[{"name":"id","in":"path","required":true},{"name":"q","in":"query"},{"name":"sort","in":"query","enum":["up","down"]}]},
			"delete":{}},
		"/b":{"post":{"parameters":[{"in":"body","name":"body","schema":{"$ref":"#/definitions/In"}}]}}},
		"definitions":{"In":{"properties":{"title":{},"tags":{"items":{"type":"string"}}}}}}`)
	assert.Empty(t, RouteRemovals(prev, prev))

	next := read(`{"paths":{
		"/a/{asset}":{"get":{"parameters":[{"name":"asset","in":"path","required":true},{"name":"q","in":"query","required":true},{"name":"sort","in":"query","enum":["up"]}]}},
		"/b":{"post":{"parameters":[{"in":"body","name":"body","schema":{"$ref":"#/definitions/In"}}]}}},
		"definitions":{"In":{"required":["owner"],"properties":{"title":{},"owner":{}}}}}`)
	assert.Equal(t, []string{
		"route DELETE /a/{}",
		"route-parameter POST /b body.tags",
		"route-required GET /a/{} query.q",
		"route-required POST /b body.owner",
		"route-value GET /a/{} query.sort=down",
	}, RouteRemovals(prev, next), "a path parameter's own name is no caller's")

	_, err := OfSwagger([]byte(`{}`))
	require.Error(t, err, "a file that names no route compares nothing")
	_, err = OfSwagger([]byte(`<html>`))
	require.Error(t, err)
}

func TestParseListAndUnlisted(t *testing.T) {
	list, err := ParseList(`# history
v1.193.0 | tool older | replaced long ago
v1.195.0 | tool old | new
v1.195.0 | tool-value t action=x | action=y
v1.195.0 | route GET /a | GET /b
`)
	require.NoError(t, err)
	require.Len(t, list, 4)

	assert.Empty(t, Unlisted([]string{"tool old", "tool-value t action=x"}, list, "v1.194.0", ToolKinds, nil))
	assert.Equal(t, []string{
		"listed as removed, and still there: tool-value t action=x",
		"removed since v1.194.0 and not listed: tool other",
	}, Unlisted([]string{"tool old", "tool other"}, list, "v1.194.0", ToolKinds, nil))
	assert.Equal(t, []string{"removed since v1.195.0 and not listed: tool old"},
		Unlisted([]string{"tool old"}, list, "v1.195.0", ToolKinds, nil), "a past release's line excuses nothing now")
	assert.Empty(t, Unlisted(nil, list, "v1.196.0-rc1", ToolKinds, nil), "a candidate comes after the releases before it")
	assert.Empty(t, Unlisted([]string{"route GET /a"}, list, "v1.194.0", SourceKinds, nil))

	for _, bad := range []string{"v1.2.3 | tool x", "v1.2 | tool x | y", "1.2.3 | tool x | y", "v1.2.x | tool x | y", "v1.2.3 | gadget x | y", "v1.2.3 | tool x |"} {
		_, err := ParseList(bad)
		require.Error(t, err, bad)
	}
}

// An upgrade that skips releases meets lines for what they added and took away
// again: the release it starts from never had it, and the new one does not take it.
func TestUnlisted_AcrossReleases(t *testing.T) {
	list, err := ParseList(`v1.196.0 | tool brief | new
v1.196.0 | tool-value t action=doing | todo
v1.196.0 | tool-parameter t extra | none
v1.196.0 | tool-required t name | was guessed
v1.196.0 | tool-value t tags[]=x | y
`)
	require.NoError(t, err)
	is := toolsOf(t, toolWith("t", `{"required":["name"],"properties":{"name":{},"action":{"enum":["todo"]},"tags":{"items":{"enum":["y"]}}}}`))
	assert.Empty(t, Unlisted(nil, list, "v1.194.0", ToolKinds, is.StillTakes))

	is = toolsOf(t, toolWith("brief", `{}`), toolWith("t", `{"properties":{"name":{},"extra":{},"action":{"enum":["doing"]},"tags":{"items":{}}}}`))
	assert.Len(t, Unlisted(nil, list, "v1.194.0", ToolKinds, is.StillTakes), len(list), "each of them is still taken")
}

// The checked-in list is read by a release, so it has to parse on every change.
func TestTheRemovedSurfaceListParses(t *testing.T) {
	text, err := os.ReadFile("removed-surface.txt")
	require.NoError(t, err)
	_, err = ParseList(string(text))
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(string(text), "\n"))
}
