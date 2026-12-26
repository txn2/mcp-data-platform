package connsave

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAFileStoreNeedsAPlaceAndWholeKeys(t *testing.T) {
	assert.ErrorContains(t, fileStore("s3", map[string]any{"bucket_prefix": "x"}), "Say where the files are")
	assert.ErrorContains(t, fileStore("s3", map[string]any{"region": "us-east-1", "access_key_id": "id"}), "belong together")
	assert.NoError(t, fileStore("s3", map[string]any{"region": "us-east-1"}))
	assert.NoError(t, fileStore("s3", map[string]any{"endpoint": "https://s.example.com", "access_key_id": "id", "secret_access_key": "k"}))
	assert.NoError(t, fileStore("trino", nil))
}
