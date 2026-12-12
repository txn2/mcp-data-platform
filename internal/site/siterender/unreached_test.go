package siterender

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func reactSite() map[string]string {
	return map[string]string{
		"_build.json":       `{"entries":["src/main.tsx"]}`,
		"index.html":        `<script type="module" src="/src/main.js"></script>`,
		"src/main.tsx":      "import { greet } from \"./greet\";\ndocument.body.textContent = greet(\"a\");\n",
		"src/greet.ts":      "export const greet = (n: string): string => `hi ${n}`;\n",
		"src/Unused.tsx":    "export function Unused() {\n  return <div>ok</div>;\n}\n",
		"src/legacy.js":     "export const x = 1;\n",
		"public/vendor.js":  "this is served as written {\n",
		"src/Card.test.tsx": "this is excluded {\n",
	}
}

func failuresOf(t *testing.T, err error) map[string]Failure {
	t.Helper()
	var re *RenderError
	require.ErrorAs(t, err, &re)
	out := map[string]Failure{}
	for _, f := range re.Failures {
		out[f.File] = f
	}
	return out
}

// A source file no entry imports is parsed at publish (#3008): a syntax error
// in it fails the publish naming the file and line, and once fixed it parses
// and is still never served. A .js file outside the folders entries are
// compiled from, and an excluded file, are not parsed.
func TestAPublishParsesEverySourceFileNoEntryReaches(t *testing.T) {
	files := reactSite()
	files["_build.json"] = `{"entries":["src/main.tsx"],"exclude":["**/*.test.tsx"]}`
	files["src/Unused.tsx"] = "export function Unused() {\n  return <div>ok</div>\n  const = ;\n}\n"
	_, err := Render(context.Background(), tree(files), Options{}, newCapture())
	require.Error(t, err)
	got := failuresOf(t, err)
	f, ok := got["src/Unused.tsx"]
	require.True(t, ok, "%v", got)
	assert.Equal(t, 3, f.Line)
	assert.Contains(t, f.Message, "no entry imports this file yet")
	assert.NotContains(t, got, "public/vendor.js", "a file the build does not compile is served as written")
	assert.NotContains(t, got, "src/Card.test.tsx", "an excluded file is left out")

	files["src/legacy.js"] = "export const x = ;\n"
	_, err = Render(context.Background(), tree(files), Options{}, newCapture())
	assert.Contains(t, failuresOf(t, err), "src/legacy.js", "a .js file in a folder entries compile from is source")

	files = reactSite()
	files["_build.json"] = `{"entries":["src/main.tsx"],"exclude":["**/*.test.tsx"]}`
	out := newCapture()
	_, err = Render(context.Background(), tree(files), Options{}, out)
	require.NoError(t, err)
	assert.NotContains(t, out.files, "src/Unused.tsx", "a parsed file is still never served")
	assert.NotContains(t, out.copies, "src/Unused.tsx")
}

// A content render of a release already published does not parse again, and
// a release with no build file has nothing to parse.
func TestUnreachedFilesAreParsedOnlyAtPublish(t *testing.T) {
	r := &run{ctx: context.Background(), opts: Options{Compiled: &Index{}}}
	r.checkUnreached(&Index{})
	assert.Empty(t, r.failures)
}
