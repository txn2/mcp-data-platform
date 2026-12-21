package storedfile

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type finder struct {
	file *File
	err  error
}

func (f finder) Find(context.Context, string, Want) (*File, error) { return f.file, f.err }

func fileOf(body string, size int64) (file *File, reads *int) {
	reads = new(int)
	return &File{
		Reference: "mcp:resource:a", Version: 2, Size: size,
		Bytes: func(context.Context) io.Reader {
			*reads++
			return strings.NewReader(body)
		},
	}, reads
}

// abcSHA256 is the SHA-256 of "abc" (FIPS 180-2, B.1).
const abcSHA256 = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"

func TestOpenComputesAHashThatWasNotRecorded(t *testing.T) {
	file, reads := fileOf("abc", 3)

	got, err := Open(t.Context(), finder{file: file}, "mcp:resource:a", Want{})

	require.NoError(t, err)
	assert.Equal(t, Pin{Reference: "mcp:resource:a", Version: 2, Size: 3, SHA256: abcSHA256}, got.Pin)
	require.NoError(t, got.Digest(t.Context()))
	assert.Equal(t, 1, *reads, "a hash is computed once")
}

func TestOpenReadsNothingWhenTheHashIsRecorded(t *testing.T) {
	file, reads := fileOf("abc", 3)
	file.SHA256 = abcSHA256

	_, err := Open(t.Context(), finder{file: file}, "mcp:resource:a", Want{})

	require.NoError(t, err)
	assert.Zero(t, *reads)
}

func TestOpenRefusesBytesTheRecordDoesNotDescribe(t *testing.T) {
	file, _ := fileOf("ab", 3)

	_, err := Open(t.Context(), finder{file: file}, "mcp:resource:a", Want{})

	assert.ErrorContains(t, err, "holds 2 bytes where its record says 3")
}

func TestOpenPassesOnWhatStoppedIt(t *testing.T) {
	_, err := Open(t.Context(), finder{err: ErrNotFound}, "mcp:resource:a", Want{})
	require.ErrorIs(t, err, ErrNotFound)

	broken := errors.New("store is down")
	file := &File{Reference: "mcp:resource:a", Size: 3, Bytes: func(context.Context) io.Reader {
		return io.MultiReader(strings.NewReader("a"), failing{broken})
	}}
	_, err = Open(t.Context(), finder{file: file}, "mcp:resource:a", Want{})
	assert.ErrorIs(t, err, broken)
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

func TestAGoneVersionIsToldApartFromAFileThatIsNotThere(t *testing.T) {
	var err error = &VersionGoneError{Reference: "mcp:asset:a", Version: 4}

	assert.ErrorIs(t, err, ErrVersionGone)
	assert.NotErrorIs(t, err, ErrNotFound)
	assert.EqualError(t, err, "version 4 of mcp:asset:a is no longer kept")
	assert.EqualError(t, &TooLargeError{Reference: "mcp:asset:a", Size: 9, Limit: 5}, "mcp:asset:a is 9 bytes, more than the 5 allowed")
}

func TestAVersionTheCallerIsNotServedReadsAsAFileThatIsNotThere(t *testing.T) {
	var err error = &VersionWithheldError{Reference: "mcp:asset:a", Version: 4, Served: 2}

	assert.ErrorIs(t, err, ErrNotFound)
	assert.NotErrorIs(t, err, ErrVersionGone)
	assert.EqualError(t, err, "you are served version 2 of mcp:asset:a, and cannot read version 4")
}
