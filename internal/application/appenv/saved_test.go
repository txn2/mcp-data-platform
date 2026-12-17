package appenv

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestSavedMessage is #3105: a saved version of an application part runs
// only where a release holds it, so the answer names what each environment
// runs; a script no application holds is answered as script.SavedMessage.
func TestSavedMessage(t *testing.T) {
	ctx := context.Background()
	part := &script.Script{ID: "s1", Name: "nightly-sync", Enabled: true, Status: script.StatusActive, Version: 4, ReleasedVersion: 3}
	held := lister{envs: []Script{
		{OK: true, Environment: "dev", Version: 3},
		{OK: true, Environment: "stage"},
		{OK: true, Environment: "prod", Version: 3, Last: true},
	}}
	assert.Equal(t, "Saved as version 4, which is not running: an application part runs in an environment once a release holds it there. "+
		"Now dev runs version 3, stage runs none of its versions and prod runs version 3. "+
		"Release the application and promote it to run this version.", SavedMessage(ctx, held, part))

	mixed := lister{envs: []Script{{OK: true, Environment: "dev", Version: 4}, {OK: true, Environment: "prod", Version: 3, Last: true}}}
	assert.Equal(t, "Saved as version 4, which runs now in dev. Elsewhere it runs once a release holds it: prod runs version 3.",
		SavedMessage(ctx, mixed, part))

	everywhere := lister{envs: []Script{{OK: true, Environment: "dev", Version: 4}, {OK: true, Environment: "prod", Version: 4, Last: true}}}
	released := *part
	released.ReleasedVersion = 4
	assert.Contains(t, SavedMessage(ctx, everywhere, &released), "version 4 is what runs now in dev and prod")

	assert.Equal(t, script.SavedMessage(part), SavedMessage(ctx, nil, part))
	assert.Equal(t, script.SavedMessage(part), SavedMessage(ctx, lister{}, part), "a script no application holds")
	assert.Equal(t, script.SavedMessage(part), SavedMessage(ctx, lister{err: errors.New("down")}, part))

	disabled := &script.Script{ID: "s1", Name: "nightly-sync", Status: script.StatusActive, Version: 4}
	assert.Contains(t, SavedMessage(ctx, held, disabled), "Nothing executes this script")
}

func TestJoinAnd(t *testing.T) {
	assert.Empty(t, joinAnd(nil))
	assert.Equal(t, "a", joinAnd([]string{"a"}))
	assert.Equal(t, "a, b and c", joinAnd([]string{"a", "b", "c"}))
}
