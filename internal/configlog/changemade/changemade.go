// Package changemade tells whoever asked for a write which entry of the Change
// log it left (#3447).
package changemade

import (
	"context"
	"strconv"
)

type madeKey struct{}

// Made is the entry of the Change Log that a write left.
type Made struct{ id int64 }

// Version is the entry's id, which is the version the thing has now. It is
// empty when nothing was recorded.
func (m *Made) Version() string {
	if m.id == 0 {
		return ""
	}
	return strconv.Itoa(int(m.id))
}

// Watch is ctx for a write whose caller wants to know the entry it made.
func Watch(ctx context.Context) (context.Context, *Made) {
	made := &Made{}
	return context.WithValue(ctx, madeKey{}, made), made
}

// Tell gives the entry a write made to whoever watches it.
func Tell(ctx context.Context, id int64) {
	if made, ok := ctx.Value(madeKey{}).(*Made); ok {
		made.id = id
	}
}
