package scriptsession

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestRefusal_IsReadByWhoeverAskedForTheCapture (#3070): the call a run was
// refused reaches the one who asked for it, and a run that may write leaves
// nothing.
func TestRefusal_IsReadByWhoeverAskedForTheCapture(t *testing.T) {
	ctx, r := WithRefusal(WithNoWrites(context.Background()))
	assert.Empty(t, r.Reason(), "nothing was refused yet")
	NoteRefusal(ctx, "api_invoke_endpoint POST")
	assert.Equal(t, "api_invoke_endpoint POST was refused: a page being captured writes nothing", r.Reason())

	NoteRefusal(WithNoWrites(context.Background()), "save_asset") // nobody asked
	ctx, r = WithRefusal(context.Background())
	NoteRefusal(ctx, "save_asset")
	assert.Empty(t, r.Reason())
}
