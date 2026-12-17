package appenv

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// SavedMessage is script.SavedMessage for a save of sc, told what the
// application holding it runs (#3105): a saved version of an application part
// runs in an environment only once a release pins it there, so the answer
// names the version each environment runs. A script no application holds, an
// application with no environments and environments that cannot be read are
// answered as script.SavedMessage.
func SavedMessage(ctx context.Context, l Lister, sc *script.Script) string {
	here, elsewhere, ok := savedRuns(ctx, l, sc)
	if !ok {
		return script.SavedMessage(sc)
	}
	if err := script.RefuseRun(sc); err != nil {
		return script.SavedMessage(sc)
	}
	switch {
	case len(elsewhere) == 0:
		return fmt.Sprintf("Saved, and version %d is what runs now in %s: it presents the roles you held when you saved it, "+
			"and any schedule fires it.", sc.Version, joinAnd(here))
	case len(here) == 0:
		return fmt.Sprintf("Saved as version %d, which is not running: an application part runs in an environment once a release "+
			"holds it there. Now %s. Release the application and promote it to run this version.", sc.Version, joinAnd(elsewhere))
	}
	return fmt.Sprintf("Saved as version %d, which runs now in %s. Elsewhere it runs once a release holds it: %s.",
		sc.Version, joinAnd(here), joinAnd(elsewhere))
}

// savedRuns splits the environments of the application holding sc, first to
// last, into those that run sc.Version and an account of what each other one
// runs. ok is false when there is nothing to split.
func savedRuns(ctx context.Context, l Lister, sc *script.Script) (here, elsewhere []string, ok bool) {
	if l == nil || sc == nil {
		return nil, nil, false
	}
	envs, err := l.EnvironmentsOf(ctx, sc.ID)
	if err != nil || len(envs) == 0 {
		return nil, nil, false
	}
	for i := range envs {
		if account, runs := envs[i].account(sc); runs {
			here = append(here, envs[i].Environment)
		} else {
			elsewhere = append(elsewhere, account)
		}
	}
	return here, elsewhere, true
}

// account says what an environment runs of sc: runs is true when it runs
// sc.Version, and otherwise account says what it runs instead.
func (e *Script) account(sc *script.Script) (account string, runs bool) {
	v, err := e.runVersion(sc)
	switch {
	case err == nil && v == sc.Version:
		return "", true
	case err != nil || v == 0:
		return e.Environment + " runs none of its versions", false
	default:
		return fmt.Sprintf("%s runs version %d", e.Environment, v), false
	}
}

// joinAnd lists items as a sentence does: "a", "a and b", "a, b and c".
func joinAnd(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
