package notifyrender

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// TestRun_EveryCauseHasItsOwnWords is #2876: a refused run read "The script
// raised this failure". Every cause internal/runstate declares says something
// of its own, and one it does not is named as it is.
func TestRun_EveryCauseHasItsOwnWords(t *testing.T) {
	declared := declaredStrings(t, "../../runstate/runstate.go", "Cause")
	assert.GreaterOrEqual(t, len(declared), 8, "the parse of internal/runstate is wrong")
	seen := map[string]string{}
	for _, cause := range declared {
		got := failure(notification.Payload{Cause: cause}).why
		assert.NotContains(t, got, "recorded as", "cause %q has no words of its own", cause)
		assert.Empty(t, seen[got], "causes %q and %q read the same", cause, seen[got])
		seen[got] = cause
	}
	assert.Equal(t, "the recorded reason is “newer”.", failure(notification.Payload{Cause: "newer"}).why)
	refused := failure(notification.Payload{Cause: "refused", Repeats: 5, Message: "Failure:\nthe script was superseded by \"x\""})
	assert.Equal(t, "it was replaced by another automation after this run was scheduled.", refused.why)
}

// What started a run is said as it is known: a row from before the time was
// kept says only by what.
func TestRun_WhatStartedIt(t *testing.T) {
	for trigger, want := range map[string]string{
		"schedule": "It started on its schedule.",
		"event":    "It started because an event arrived.",
		"approval": "It started after its plan was approved.",
		"":         "It started automatically.",
	} {
		l := compose(notification.Notification{Payload: notification.Payload{Kind: notification.KindScriptRun, ItemTitle: "x", Trigger: trigger}}, facts{})
		assert.Equal(t, want, l.Paras[0].String(), trigger)
	}
}

// The error a letter shows is its last lines, never what the run printed.
func TestErrorLines(t *testing.T) {
	assert.Equal(t, `KeyError: "store_id"`, errorLines(trace, 1))
	assert.Len(t, strings.Split(errorLines(trace, 3), "\n"), 3)
	assert.Empty(t, errorLines("Last output:\nreading", 1))
	assert.Empty(t, errorLines("", 1))
}

func TestSizesAndNumbers(t *testing.T) {
	for bytes, want := range map[int]string{1: "1 byte", 1023: "1,023 bytes", 2048: "2 KB", 1536: "1.5 KB", 420_000: "410 KB", 8_300_000: "7.9 MB"} {
		assert.Equal(t, want, size(bytes))
	}
	assert.Equal(t, "1,234,567", number(1234567))
}
