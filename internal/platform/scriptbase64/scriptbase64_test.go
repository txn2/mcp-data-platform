package scriptbase64

import (
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptguard"
)

func eval(thread *starlark.Thread, expr string, env starlark.StringDict) (starlark.Value, error) {
	all := starlark.StringDict{Name: Module}
	maps.Copy(all, env)
	return starlark.EvalOptions(&syntax.FileOptions{}, thread, "t.star", expr, all) //nolint:wrapcheck // the test reads it
}

func TestBase64(t *testing.T) {
	for expr, want := range map[string]string{
		`base64.encode("hello")`:                            `"aGVsbG8="`,
		`base64.encode(b"\xfb\xff\xfe")`:                    `"+//+"`,
		`base64.encode(b"\xfb\xff\xfe", urlsafe=True)`:      `"-__-"`,
		`base64.encode("hello", pad=False)`:                 `"aGVsbG8"`,
		`base64.encode("hello", urlsafe=True, pad=False)`:   `"aGVsbG8"`,
		`base64.encode("")`:                                 `""`,
		`base64.decode("")`:                                 `b""`,
		`base64.decode("aGVsbG8=")`:                         `b"hello"`,
		`base64.decode("aGVsbG8")`:                          `b"hello"`,
		`base64.decode("aGVs\nbG8=\n")`:                     `b"hello"`,
		`base64.decode("+//+") == base64.decode("-__-")`:    `True`,
		`base64.decode(base64.encode(b"\x00\xff\x80\x0a"))`: `b"\x00\xff\x80\n"`,
	} {
		v, err := eval(&starlark.Thread{}, expr, nil)
		require.NoError(t, err, expr)
		assert.Equal(t, want, v.String(), expr)
	}
}

func TestBase64Refusals(t *testing.T) {
	for expr, want := range map[string]string{
		`base64.encode(1)`:             "data must be bytes or a string, not int",
		`base64.encode()`:              "missing argument for data",
		`base64.decode(b"aa")`:         "got bytes, want string",
		`base64.decode("top secret!")`: "not valid base64",
		`base64.decode("aGVsbG8===")`:  "not valid base64",
		`base64.decode("+_aa")`:        "mixes the standard alphabet",
	} {
		_, err := eval(&starlark.Thread{}, expr, nil)
		require.ErrorContains(t, err, want, expr)
		assert.NotContains(t, err.Error(), "top secret", "an error never repeats the text")
	}
}

func TestBase64IsCharged(t *testing.T) {
	big := starlark.StringDict{"big": starlark.Bytes(strings.Repeat("x", 1<<20))}
	thread := &starlark.Thread{}
	_, err := eval(thread, `base64.encode(big)`, big)
	require.NoError(t, err)
	assert.Greater(t, thread.Steps, uint64(1024), "steps in proportion to the data")

	for _, expr := range []string{`base64.encode(big)`, `base64.decode("x" + text)`} {
		thread = &starlark.Thread{}
		scriptguard.Attach(thread, scriptguard.NewMeter(1<<20))
		big["text"] = starlark.String(strings.Repeat("y", 1<<20))
		_, err = eval(thread, expr, big)
		require.ErrorIs(t, err, scriptguard.ErrMemoryBudget, expr)
	}
}
