package apps

import (
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tiles are the tiles in this directory. query-results is mounted by an
// operator, so it is one file that stands alone, as the built-in one is.
var tiles = []string{"platform-info/index.html", "query-results/index.html"}

func read(t *testing.T, name string) string {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS(".."), path.Join("apps", name))
	require.NoError(t, err)
	return string(raw)
}

// between is the text of from up to to, both in it once.
func between(t *testing.T, text, from, to string) string {
	t.Helper()
	require.Equal(t, 1, strings.Count(text, from), from)
	_, after, _ := strings.Cut(text, from)
	inside, _, found := strings.Cut(after, to)
	require.True(t, found, to)
	return inside
}

// TestTilesShareTheirFrame holds the copies of what every tile does the same
// way together: its colors and parts, and how it talks to the program.
func TestTilesShareTheirFrame(t *testing.T) {
	first := read(t, tiles[0])
	for _, mark := range [][2]string{{"/* shared-css:", "/* end shared-css */"}, {"/* shared-js:", "/* end shared-js */"}} {
		want := between(t, first, mark[0], mark[1])
		for _, tile := range tiles[1:] {
			assert.Equal(t, want, between(t, read(t, tile), mark[0], mark[1]), "%s, %s", tile, mark[0])
		}
	}
}

var declaration = regexp.MustCompile(`(?m)^\s*--([a-z0-9-]+):\s*([^;]+);`)

// TestTileColorsMatchThePortal holds the tiles to ui/src/theme.css.
func TestTileColorsMatchThePortal(t *testing.T) {
	theme, tile := read(t, "../ui/src/theme.css"), read(t, tiles[0])
	// The first rule of the theme that has the colors, for either look.
	colors := func(selector string) map[string]string {
		for _, block := range strings.Split(theme, "\n  "+selector+" {\n")[1:] {
			block, _, _ = strings.Cut(block, "\n  }")
			if strings.Contains(block, "--background:") {
				out := map[string]string{}
				for _, m := range declaration.FindAllStringSubmatch(block, -1) {
					out[m[1]] = m[2]
				}
				return out
			}
		}
		require.Fail(t, "theme.css has no colors", selector)
		return nil
	}
	for selector, head := range map[string]string{":root": "        :root {\n            color-scheme: light;", ".dark": "        :root[data-theme=\"dark\"] {"} {
		want := colors(selector)
		got := declaration.FindAllStringSubmatch(between(t, tile, head, "\n        }"), -1)
		require.NotEmpty(t, got)
		for _, m := range got {
			assert.Equal(t, want[m[1]], m[2], "--%s of %s", m[1], selector)
		}
	}
}

// TestTilesLoadNothing: a program shows a tile in a frame that reaches no other
// host, and a tile that needs one would be empty there.
func TestTilesLoadNothing(t *testing.T) {
	loads := regexp.MustCompile(`(?i)<script[^>]*\ssrc=|<link[^>]*\shref=|@import|url\(["']?https?:|fetch\(|XMLHttpRequest`)
	for _, tile := range tiles {
		assert.Empty(t, loads.FindAllString(read(t, tile), -1), tile)
	}
}
