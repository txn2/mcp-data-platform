package apiresponse

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestCount(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		most int64
		size int64
		sum  string
	}{
		"under the most": {"\x89PNG", 10, 4, digest("\x89PNG")},
		"exactly it":     {"\x89PNG", 4, 4, digest("\x89PNG")},
		"past it":        {"\x89PNG1", 4, 4, ""},
		"empty":          {"", 4, 0, digest("")},
	} {
		t.Run(name, func(t *testing.T) {
			size, sum, err := Count(iotest.OneByteReader(strings.NewReader(tc.body)), tc.most)
			require.NoError(t, err)
			assert.Equal(t, tc.size, size)
			assert.Equal(t, tc.sum, sum)
		})
	}
}

// A body that breaks off has no digest, wherever it breaks.
func TestCount_ABrokenBody(t *testing.T) {
	broken := errors.New("reset")
	for _, most := range []int64{10, 4} {
		_, sum, err := Count(io.MultiReader(strings.NewReader("abcd"), iotest.ErrReader(broken)), most)
		require.ErrorIs(t, err, broken)
		assert.Empty(t, sum)
	}
}
