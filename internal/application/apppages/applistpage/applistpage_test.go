package applistpage

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/application/applisting"
	"github.com/txn2/mcp-data-platform/internal/application/envfacts"
)

// The notes are the most serious first, and a failed migration is told also
// while the rest of the status is read or cannot be (#3366).
func TestNotesOf(t *testing.T) {
	failed := []envfacts.Failure{{Environment: "prod", Version: 54}}
	kinds := func(l applisting.Listed, f []envfacts.Failure) []string {
		r := Row{Notes: notesOf(l, f)}
		return r.noteKinds()
	}
	reading := applisting.Listed{CountsState: applisting.StateReading}
	assert.Equal(t, []string{noteReading}, kinds(reading, nil))
	assert.Equal(t, []string{noteFailed, noteReading}, kinds(reading, failed))
	assert.Equal(t, []string{noteFailed, noteUnknown}, kinds(applisting.Listed{}, failed))

	known := applisting.Listed{}
	known.Counts = applisting.Counts{Known: true}
	assert.Equal(t, []string{noteNothing}, kinds(known, nil))
	assert.Equal(t, []string{noteFailed}, kinds(known, failed), "it is not said that all is well")
	known.CurrentRelease = 3
	assert.Equal(t, []string{noteReleased}, kinds(known, nil))
	known.Counts.Problems, known.Counts.Unreleased = 1, 2
	assert.Equal(t, []string{noteFailed, noteProblems, noteUnreleased}, kinds(known, failed))
	assert.Equal(t, Note{Kind: noteFailed, Environment: "prod", Version: 54}, notesOf(known, failed)[0])
	r := Row{Notes: notesOf(reading, failed)}
	assert.True(t, r.needsAttention())
}
