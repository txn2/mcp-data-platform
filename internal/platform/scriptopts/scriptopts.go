// Package scriptopts builds the options every execution of a managed script
// starts from (#3070): a queued run, a draft, an endpoint's request and a
// tool-call handler. Each supplies what is its own, and Compose refuses to
// build one that left out what the engine would otherwise read as a default:
// the application environment it runs in, and, for an execution that refuses
// or reports writes, the classifier that decides which calls write.
//
// No other package builds scriptrun.Options for an execution. A test replays a
// recording and reaches no upstream, so internal/platform/scripttest builds
// its own; TestOptionsAreComposedHere holds every other package to this one.
package scriptopts

import (
	"errors"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptscan"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Environment is the application environment an execution runs in. The zero
// value states none, which Compose refuses: an execution outside an
// application says so with In("", nil).
type Environment struct {
	stated    bool
	name      string
	variables map[string]string
}

// In is the environment name with its variables; "" is a script no
// application holds.
func In(name string, variables map[string]string) Environment {
	return Environment{stated: true, name: name, variables: variables}
}

// Execution is what one execution supplies.
type Execution struct {
	Source, Name, RunID string
	// FireTime is the time the script reads as run.fire_time.
	FireTime time.Time
	// Params are the bound parameters and State the saved state it reads.
	Params, State map[string]any
	// Caller issues the execution's platform calls.
	Caller       scriptrun.Caller
	Destinations []script.Destination
	// Environment is required; see In.
	Environment Environment
	// Writes is what the execution does about a call that persists. Anything
	// but WritesMade needs Classifier, built by livewrite.Classifier.
	Writes     scriptrun.WriteBarrier
	Classifier *toolwrite.Classifier
	// Scanner answers platform.scan (#3032); nil is a deployment with no file
	// scanner set.
	Scanner scriptscan.Scanner
}

// The omissions Compose refuses.
var (
	errNoEnvironment = errors.New("the platform did not say which application environment the script runs in")
	errNoClassifier  = errors.New("the platform has no classifier to tell the script's reads from its writes")
)

// Compose is limits with e applied: the options an execution runs with, which
// its caller adds its own writer, libraries and reporters to.
func Compose(limits scriptrun.Options, e Execution) (scriptrun.Options, error) {
	if !e.Environment.stated {
		return scriptrun.Options{}, errNoEnvironment
	}
	if e.Writes != scriptrun.WritesMade && e.Classifier == nil {
		return scriptrun.Options{}, errNoClassifier
	}
	opts := limits
	opts.Source, opts.Name, opts.RunID = e.Source, e.Name, e.RunID
	opts.FireTime = e.FireTime.UTC()
	opts.Params, opts.State = e.Params, e.State
	opts.Caller, opts.Destinations = e.Caller, e.Destinations
	opts.Environment, opts.Variables = e.Environment.name, e.Environment.variables
	opts.Writes, opts.Scanner = e.Writes, e.Scanner
	if e.Classifier != nil {
		opts.Classifier = *e.Classifier
	}
	return opts, nil
}
