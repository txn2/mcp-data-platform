package libscope

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// ErrNoProject refuses a project library whose project does not exist.
var ErrNoProject = errors.New("manage_project list gives each project's id")

var (
	projectsMu sync.RWMutex
	projects   func(ctx context.Context, id string) (bool, error)
)

// InstallProjects sets how a project's id is looked up before a file is filed
// in its Resources folder. The platform installs it from its project store;
// until it does, no project is looked up. nil removes it.
func InstallProjects(exists func(ctx context.Context, id string) (bool, error)) {
	projectsMu.Lock()
	defer projectsMu.Unlock()
	projects = exists
}

// CheckExists refuses a project library whose project does not exist (#3567).
// It is asked after the write permission, which only a platform administrator
// holds for such an id: everyone else is refused before it, in the words a
// project they cannot see is refused in.
func CheckExists(ctx context.Context, scope, scopeID string) error {
	projectsMu.RLock()
	exists := projects
	projectsMu.RUnlock()
	if scope != Project || exists == nil {
		return nil
	}
	found, err := exists(ctx, scopeID)
	if err != nil {
		return fmt.Errorf("could not look up project %q: %w", scopeID, err)
	}
	if !found {
		return fmt.Errorf("there is no project %q: %w", scopeID, ErrNoProject)
	}
	return nil
}
