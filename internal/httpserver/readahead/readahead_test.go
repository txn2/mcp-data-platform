package readahead

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStart_NothingWithoutADatabase(*testing.T) {
	Start(context.Background(), nil)()
}

// The start is not held up, one page that cannot be read does not keep the next
// from being read, and stopping waits for what is being read.
func TestStart_ReadsBesideTheStart(t *testing.T) {
	begun := make(chan struct{})
	ended := false
	stop := inOrder(t.Context(), []func(context.Context) error{
		func(context.Context) error { return errors.New("no database") },
		func(ctx context.Context) error {
			close(begun)
			<-ctx.Done()
			ended = true
			return ctx.Err()
		},
		func(context.Context) error {
			t.Error("nothing more is read once the platform stops")
			return nil
		},
	})
	select {
	case <-begun:
	case <-time.After(10 * time.Second):
		t.Fatal("the second page was not read")
	}
	stop()
	assert.True(t, ended)
}
