package sitefolder

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// tree holds each path's text; one ending .png is an image.
func tree(bodies map[string]string) Tree {
	out := Tree{Text: func(_ context.Context, name string) (string, string, error) {
		if bodies[name] == "fails" {
			return "", "", errors.New("down")
		}
		return bodies[name], "application/json", nil
	}}
	for name, body := range bodies {
		ctype := "application/json"
		if strings.HasSuffix(name, ".png") {
			ctype = "image/png"
		}
		out.Files = append(out.Files, site.File{Path: name, ContentType: ctype, Size: int64(len(body))})
	}
	return out
}

func records(n, size int) map[string]string {
	out := map[string]string{}
	for i := range n {
		out[fmt.Sprintf("p/%04d.json", i)] = strings.Repeat("\"", size)
	}
	return out
}

func TestRead_FollowedByOffsetReturnsEveryFileOnce(t *testing.T) {
	for _, c := range []struct{ files, size, limit int }{{200, 40, ProgramBytes}, {500, 90, 8 << 10}, {MaxFiles + 5, 3, ProgramBytes}} {
		all := records(c.files, c.size)
		tr, got, calls := tree(all), map[string]string{}, 0
		var last string
		for offset := 0; ; calls++ {
			res, err := Read(context.Background(), tr, Request{Offset: offset, Limit: c.limit})
			require.NoError(t, err)
			assert.Equal(t, c.files, res.Total)
			size := 0
			for _, f := range res.Files {
				require.Greater(t, f.Path, last, "in path order, none repeated")
				last, got[f.Path] = f.Path, f.Content
				size += encoded(f)
			}
			assert.LessOrEqual(t, size, c.limit)
			if !res.More {
				break
			}
			require.Greater(t, res.Next, offset)
			offset = res.Next
		}
		assert.Equal(t, all, got)
		assert.Equal(t, c.size == 40, calls == 0, "200 small files are one answer")
	}
}

func TestRead_SkipsWhatItCannotReturnWhole(t *testing.T) {
	limit := 1 << 10
	res, err := Read(context.Background(), tree(map[string]string{
		"a.json": "{}", "b.png": "x", "big.json": strings.Repeat("a", 2<<10), "quotes.json": strings.Repeat("\"", 900), "z.json": "{}",
	}), Request{Limit: limit})
	require.NoError(t, err)
	assert.Equal(t, []File{{"a.json", "application/json", "{}"}, {"z.json", "application/json", "{}"}}, res.Files)
	require.Len(t, res.Skipped, 3)
	assert.Equal(t, Skipped{Path: "b.png", Size: 1, Reason: notText}, res.Skipped[0])
	assert.Equal(t, "big.json", res.Skipped[1].Path)
	assert.Equal(t, "quotes.json", res.Skipped[2].Path, "too large once encoded")
	assert.Contains(t, res.Skipped[2].Reason, "1024 bytes")
	assert.False(t, res.More)
}

func TestRead_MatchAndNoFiles(t *testing.T) {
	tr := tree(map[string]string{"a.json": "{}", "b.md": "b"})
	res, err := Read(context.Background(), tr, Request{Limit: 1 << 20, Match: func(p string) bool { return strings.HasSuffix(p, ".json") }})
	require.NoError(t, err)
	assert.Equal(t, 1, res.Total)
	require.Len(t, res.Files, 1)

	res, err = Read(context.Background(), Tree{}, Request{Limit: 1 << 20, Offset: 9})
	require.NoError(t, err)
	assert.Equal(t, &Result{Files: []File{}, Skipped: []Skipped{}}, res)
}

func TestRead_AFileThatCannotBeReadFailsTheAnswer(t *testing.T) {
	_, err := Read(context.Background(), tree(map[string]string{"a.json": "fails"}), Request{Limit: 1 << 20})
	require.ErrorContains(t, err, "reading a.json: down")
}

func TestLimit(t *testing.T) {
	assert.Equal(t, ProgramBytes, Limit(0))
	assert.Equal(t, 28<<10, Limit(32<<10))
	assert.Equal(t, minBytes, Limit(1))
	assert.Equal(t, ProgramBytes, Limit(1<<30))
}
