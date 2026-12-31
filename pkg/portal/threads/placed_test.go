package threads

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const text = "1. Open it\n\n![door](mcp:resource:aa-1)\n\n2. Shut it\n\n![door](mcp:resource:bb2) ![door](mcp:resource:aa-1)\n\n![map](https://example.com/m.png)"

func TestIDsAreThePicturesOfTheProjectOnce(t *testing.T) {
	assert.Equal(t, []string{"aa-1", "bb2"}, PlacedFiles(text))
	assert.Empty(t, PlacedFiles("[a link](mcp:resource:aa-1) and ![two\nlines](mcp:resource:cc) and mcp:resource:dd"))
}

func TestRenamedChangesOnlyThePicturesThatMoved(t *testing.T) {
	assert.Equal(t,
		"1. Open it\n\n![door](mcp:resource:new)\n\n2. Shut it\n\n![door](mcp:resource:bb2) ![door](mcp:resource:new)\n\n![map](https://example.com/m.png)",
		WithFilesMoved(text, map[string]string{"aa-1": "new"}))
	assert.Equal(t, text, WithFilesMoved(text, nil))
}

func TestNamedSaysAPictureByItsName(t *testing.T) {
	assert.Equal(t, "See door, then ![map](https://example.com/m.png)", WithFileNames("See ![door](mcp:resource:aa-1), then ![map](https://example.com/m.png)"))
}

func TestWithoutKeepsTheWordsAndPicturesFromElsewhere(t *testing.T) {
	assert.Equal(t, "1. Open it\n\n2. Shut it\n\n![map](https://example.com/m.png)", WithoutFiles(text))
	assert.Empty(t, WithoutFiles("![door](mcp:resource:aa-1)"))
	assert.Equal(t, "no\n\n\n\npictures", WithoutFiles("no\n\n\n\npictures"), "a text without any is left as it is")
}
