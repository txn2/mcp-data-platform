package regrecord

import (
	"context"
	"errors"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// FollowChoice is what a table does when its file changes: Follow moves it to
// the new version, Repair corrects a version that cannot be read. By said so,
// over the Revision they read.
type FollowChoice struct {
	Follow, Repair bool
	By             string
	Revision       int
}

// Claim is the conversion of Total bytes a registration waits on from now on.
// A person who asked for it is By, and their choice is recorded with it;
// without anybody the choice stays as it is and nothing counts as changed.
type Claim struct {
	FollowChoice
	Token string
	Total int64
}

// Based refuses a change that began from an earlier revision of r than the one
// it has, with a basedon.StaleError.
func (r *Registration) Based(ctx context.Context) error {
	return basedon.Check(ctx, strconv.Itoa(r.Revision), r.ChangedBy, r.ChangedAt)
}

// Changed is whether a write was refused because somebody else changed the
// registration first.
func Changed(err error) bool {
	_, ok := errors.AsType[*basedon.StaleError](err)
	return ok
}
