package runstate

import "strings"

// The triggers and the status of the runs a webhook source's events (#2332), a
// file's new versions (#2439) and a project's events (#3740) enqueue, kept here
// rather than beside pkg/script's own so its public surface does not carry them.
const (
	// TriggerEvent marks a run enqueued for one event the script's webhook
	// source stored. It executes as a scheduled run does, under the script's
	// saved author roles, with the event as run.event.
	TriggerEvent = "event"
	// TriggerData marks a run enqueued for one new version of a file one of
	// the script's data event handlers watches (#2439). It executes as an
	// event run does, with the version as run.data.
	TriggerData = "data"
	// TriggerProject marks a run enqueued for what happened in a project one of
	// the script's project handlers runs for (#3740). It executes as an event
	// run does, with what happened as run.project_event.
	TriggerProject = "project"
	// StatusSkippedBacklog is terminal, and never executed: an event arrived
	// for a script already holding as many pending event runs as the
	// deployment allows. The event is stored in its source, and the run says
	// it was not run and why.
	StatusSkippedBacklog = "skipped_backlog"
)

// eventKeySep joins an event id and the environment its run executes in.
// An environment's name never holds it (application.envNameRE).
const eventKeySep = "@"

// EventKey is the event id an event run is kept under (#3255): the event's
// own id for a handler in the last environment or in no application, and the
// id followed by "@<environment>" for a handler in another, so one event
// starts at most one run per handler and a redelivery starts none. An event
// id is the sender's to choose, so the last environment's key of one that
// holds "@" gains a trailing "@": "x@dev" sent to the last environment's
// handler is never the dev handler's key for event "x", and cannot keep that
// run from starting.
func EventKey(eventID, environment string) string {
	switch {
	case environment != "":
		return eventID + eventKeySep + environment
	case strings.Contains(eventID, eventKeySep):
		return eventID + eventKeySep
	}
	return eventID
}

// EventIDOf is the event id a run kept under key by EventKey was started for.
// A key kept before #3255 is the event's id as it came.
func EventIDOf(key, environment string) string {
	if environment != "" {
		return strings.TrimSuffix(key, eventKeySep+environment)
	}
	if id, ok := strings.CutSuffix(key, eventKeySep); ok && strings.Contains(id, eventKeySep) {
		return id
	}
	return key
}
