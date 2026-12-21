package scriptfile

import (
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/lib/json"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// evalFile runs src with f and g bound to files of the given content, and
// answers its global out.
func evalFile(t *testing.T, src, contentType, name string, body []byte) (starlark.Value, error) {
	t.Helper()
	read := func(b []byte) starlark.Value {
		v, err := Of(map[string]any{
			"uri": "mcp://user/jane/data/" + name, "content_type": contentType, "sha256": "abc",
			"content": base64.StdEncoding.EncodeToString(b),
		})
		require.NoError(t, err)
		return v
	}
	globals, err := starlark.ExecFileOptions(&syntax.FileOptions{}, &starlark.Thread{}, "file.star", src, starlark.StringDict{
		"f": read(body), "same": read(body), "other": read([]byte("other")), "json": json.Module,
	})
	if err != nil {
		return nil, fmt.Errorf("running %q: %w", src, err)
	}
	return globals["out"], nil
}

// TestFile_Text is #3225: the content of a UTF-8 file as a string, without a
// byte order mark at its head, which its bytes keep.
func TestFile_Text(t *testing.T) {
	const settings = `{"town": "Zürich"}`
	for name, body := range map[string]string{"plain": settings, "marked": "\ufeff" + settings} {
		t.Run(name, func(t *testing.T) {
			out, err := evalFile(t, `out = (json.decode(f.text)["town"], len(f.bytes), type(f.text), type(f.bytes), f.size)`, "application/json", "settings.json", []byte(body))
			require.NoError(t, err)
			n := starlark.MakeInt(len(body))
			assert.Equal(t, starlark.Tuple{starlark.String("Zürich"), n, starlark.String("string"), starlark.String("bytes"), n}, out)
		})
	}
	out, err := evalFile(t, `out = f.text`, "text/plain", "marked-inside.txt", []byte("a\ufeffb"))
	require.NoError(t, err)
	assert.Equal(t, starlark.String("a\ufeffb"), out, "a mark anywhere else is part of the text")
	out, err = evalFile(t, `out = f.text`, "text/plain", "empty.txt", nil)
	require.NoError(t, err)
	assert.Equal(t, starlark.String(""), out)
}

// A file that is not UTF-8 has its bytes and no text, and says which it is.
func TestFile_TextOfAFileThatIsNotUTF8(t *testing.T) {
	photo := []byte{0x89, 'P', 'N', 'G', 0xff}
	_, err := evalFile(t, `out = f.text`, "image/png", "photo.png", photo)
	require.ErrorContains(t, err, "photo.png (image/png) is not UTF-8 text, so it has no .text: read its content as .bytes")
	out, err := evalFile(t, `out = len(f.bytes)`, "image/png", "photo.png", photo)
	require.NoError(t, err)
	assert.Equal(t, starlark.MakeInt(5), out)
}

// A file reads as the struct it was: its fields listed, printed and compared.
func TestFile_ReadsAsAStruct(t *testing.T) {
	for src, want := range map[string]string{
		`out = ",".join(dir(f))`:                                       `"bytes,content_type,filename,sha256,size,text,uri"`,
		`out = (type(f), bool(f), hasattr(f, "txt"))`:                  `("resource", True, False)`,
		`out = (f == same, f != same, f == other, f != other, f == 1)`: `(True, False, False, True, False)`,
		`out = str(f)`: `"struct(bytes = b\"hi\", content_type = \"text/plain\", filename = \"a.txt\", sha256 = \"abc\", size = 2, uri = \"mcp://user/jane/data/a.txt\")"`,
	} {
		out, err := evalFile(t, src, "text/plain", "a.txt", []byte("hi"))
		require.NoError(t, err, src)
		assert.Equal(t, want, out.String(), src)
	}
	for src, want := range map[string]string{
		`out = f.txt`:     "resource has no .txt field or method (did you mean .text?)",
		`out = {f: 1}`:    "unhashable type: resource",
		`out = f < other`: "resource < resource is not implemented",
	} {
		_, err := evalFile(t, src, "text/plain", "a.txt", []byte("hi"))
		require.ErrorContains(t, err, want, src)
	}
}

// The fields a file holds are what the run's memory meter counts.
func TestFile_Held(t *testing.T) {
	f, err := Of(map[string]any{"content": base64.StdEncoding.EncodeToString([]byte("hi"))})
	require.NoError(t, err)
	f.Freeze()
	assert.Equal(t, starlark.Bytes("hi"), f.Held()["bytes"])
	assert.NotContains(t, f.Held(), "text")
}
