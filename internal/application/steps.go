package application

import "context"

// Step is where a long operation on an application is: what it does now, and
// how many of how many it has done when it counts them (#3370, #3375).
type Step struct {
	Name string
	Done int
	Of   int
}

// The steps of a release, a promotion, a rollback and an import, as the pages
// name them.
const (
	StepChecking   = "checking"   // the sites, the automations and the file
	StepCreating   = "creating"   // the application an import makes
	StepParts      = "parts"      // the automations an import writes
	StepMigrations = "migrations" // applying or reverting
	StepSwitching  = "switching"  // to the versions the release holds
	StepReleasing  = "releasing"  // an import's first release
	StepTesting    = "testing"    // a preparation's checks and recorded runs
	StepSaving     = "saving"     // the versions a preparation saves
)

type stepKey struct{}

// WithSteps is ctx with fn told each step an operation enters.
func WithSteps(ctx context.Context, fn func(Step)) context.Context {
	return context.WithValue(ctx, stepKey{}, fn)
}

// Enter tells who follows the operation on ctx that it entered a step; done
// and of are 0 for a step that does not count.
func Enter(ctx context.Context, name string, done, of int) {
	if fn, ok := ctx.Value(stepKey{}).(func(Step)); ok {
		fn(Step{Name: name, Done: done, Of: of})
	}
}
