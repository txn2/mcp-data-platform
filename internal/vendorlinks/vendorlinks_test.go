package vendorlinks

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFor(t *testing.T) {
	t.Cleanup(func() { Set(nil) })
	assert.Nil(t, For(context.Background(), "stripe"), "no source lists nothing")
	Set(func(_ context.Context, catalog string) []Link {
		return []Link{{Title: catalog + " overview", Entry: true}}
	})
	assert.Equal(t, []Link{{Title: "stripe overview", Entry: true}}, For(context.Background(), "stripe"))
	Set(nil)
	assert.Nil(t, For(context.Background(), "stripe"), "a removed source lists nothing")
}
