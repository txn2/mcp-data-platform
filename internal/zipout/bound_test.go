package zipout

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestFolderTooLarge: the refusal names the bound, the folder and its count.
func TestFolderTooLarge(t *testing.T) {
	got := FolderTooLarge("raw", MaxFolderFiles+1)
	assert.Contains(t, got, "up to 100,000 files")
	assert.Contains(t, got, "The folder raw contains 100001")
}
