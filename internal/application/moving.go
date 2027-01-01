package application

import (
	"context"
	"errors"
)

// One move of an application at a time (#3584). A release, a promotion, a
// rollback, a change to where an environment's tables are and an import each
// read the application, change its schemas and then record what runs. All of
// it is done holding the application, and so is every migration
// manage_schema applies or takes back on a schema the application holds, so
// what was read is still true when it is recorded.

// ErrMoving refuses a move while another one of the application runs, on this
// replica or another. Nobody waits: a migration can run for minutes.
var ErrMoving = errors.New("another release, promotion, rollback or migration of this application is running, so nothing was changed; " +
	"try again when it has finished")

// ErrMoveLost stops a move whose hold on the application ended while it ran,
// which is the platform's database ending its session. Another move may have
// begun, so nothing more is changed and nothing is recorded.
var ErrMoveLost = errors.New("the platform's database ended the session this ran under, so it was stopped and not recorded; " +
	"make the move again: a migration that was applied already is not applied twice")

// MoveLock holds one application at a time for a move.
type MoveLock interface {
	// Hold takes the application for one move, failing with ErrMoving when
	// another holds it. held is ctx for the work of that move: a Hold of the
	// same application inside it is part of the same move. release gives the
	// application back.
	Hold(ctx context.Context, applicationID string) (held context.Context, release func(), err error)
	// StillHeld is nil while the move ctx belongs to holds its application, or
	// when it belongs to none, and ErrMoveLost once it does not. It is asked
	// before each migration and before a move is recorded.
	StillHeld(ctx context.Context) error
}

// Back is a rollback as its caller asks for it.
type Back struct {
	// To is the release to go back to, 0 for the one before the release that
	// runs.
	To int
	// Running is the release the environment ran when it was looked at, 0 for
	// a caller that does not say; Reverts the migrations that were shown to be
	// taken back, nil when they were not.
	Running int
	Reverts []int
}

// EnvPlaces is two environments of an application, one before the other, and the
// site that is released into both (#3707).
type EnvPlaces struct {
	ApplicationID, SiteID string
	// From and To are the environments' names, FromRelease and ToRelease the
	// releases of the application they run, 0 for none.
	From, To               string
	FromRelease, ToRelease int
}

// EnvLag is how far the application in one environment is behind the one before.
type EnvLag struct {
	// From and To are the releases the two environments run what is in: a
	// release made by a rollback is the one it restored.
	From, To int
	// Then is the application's newest release when the site's release was put
	// in To, 0 when there was none or no release was put there.
	Then int
	// Missing is the migrations of From's release that are not applied in To's
	// schema, in order.
	Missing []int
}
