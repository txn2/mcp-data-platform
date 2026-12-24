package workref

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReferenceForms(t *testing.T) {
	assert.Equal(t, "WEB-42", New("WEB", 42))
	assert.Equal(t, "WORK-1", New("", 1))
	assert.Equal(t, "WEB-0", New("WEB", 0))

	for _, tc := range []struct {
		in   string
		key  string
		n    int
		isOK bool
	}{
		{"WEB-42", "WEB", 42, true},
		{"cpo-14", "CPO", 14, true},
		{"A-B-3", "A-B", 3, true},
		{"kp_123", "", 0, false},
		{"WEB-", "", 0, false},
		{"-4", "", 0, false},
		{"WEB-4x", "", 0, false},
		{"WEB-99999999999", "", 0, false},
	} {
		key, n, ok := Split(tc.in)
		assert.Equal(t, tc.isOK, ok, tc.in)
		if tc.isOK {
			assert.Equal(t, tc.key, key, tc.in)
			assert.Equal(t, tc.n, n, tc.in)
		}
	}
}

func TestKeys(t *testing.T) {
	for k, want := range map[string]bool{"WEB": true, "W2": true, "": false, "2W": false, "web": false, "ABCDEFGHIJK": false, "WE-B": false} {
		assert.Equal(t, want, ValidKey(k), k)
	}
}

// TestQuotedRepeatsOnlyAReference: what is not in a reference's form may be
// anything, so an answer does not repeat it.
func TestQuotedRepeatsOnlyAReference(t *testing.T) {
	assert.Equal(t, `"WEB-42"`, Quoted("WEB-42"))
	assert.Equal(t, `"kp_1a2b"`, Quoted("kp_1a2b"))
	for _, other := range []string{"", "a b", "ghp_x;drop", "<b>", strings.Repeat("a", maxRefLen+1)} {
		assert.Equal(t, "(not a reference)", Quoted(other))
	}
}
