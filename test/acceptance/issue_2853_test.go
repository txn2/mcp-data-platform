//go:build integration

package acceptance

import (
	"context"
	"testing"
	"time"
)

// Acceptance for #2853: a bulk import of files no tile is owed for leaves the
// thumbnail worker's due set in seconds, so the claims every replica makes
// stop re-reading them and the database the Resources page reads from is not
// held by the worker. Before, the worker took a thousand of them out of the
// due set per pass and each claim re-read the rest: on the dev stack's
// 100,000-file library each replica's claim took 8 to 19 seconds, pass after
// pass, for minutes (the E2E Nightly's #2837 criterion caught the page
// starved of CPU).
//
// Nothing is shown for this in the portal: it is the worker's own pace. What a
// person sees is the page staying responsive, which #2837's browser criterion
// measures on the same library.
//
// Wire forms: GET /api/v1/resources/facets with query parameters scope and
// parent as strings, the only forms a query string admits; the library is
// written straight into the dev stack's database by issue2837Seed, and the
// due set is read from it.

// issue2853DrainBound is how long the worker may take to clear the due set of
// the seeded library. Clearing it is about a hundred statements of a thousand
// rows; the bound leaves room for a loaded CI runner and is far below the
// minutes the old pace took.
const issue2853DrainBound = 90 * time.Second

// TestIssue2853_ABulkImportOfFilesNoTileIsOwedForLeavesTheDueSetInSeconds:
// 100,000 files of a type nothing draws, written at once, are out of the due
// set within the bound, and a level of the library answers within a second.
func TestIssue2853_ABulkImportOfFilesNoTileIsOwedForLeavesTheDueSetInSeconds(t *testing.T) {
	c := connect(t)
	top := issue2837Seed(t)
	db := platformDB2539(t)
	start := time.Now()
	deadline := start.Add(issue2853DrainBound)
	due := -1
	for {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		err := db.QueryRowContext(ctx, `
			SELECT count(*) FROM resources
			 WHERE scope = 'global' AND path LIKE $1 || '/%' AND thumbnail_due_at IS NOT NULL`, top).Scan(&due)
		cancel()
		if err != nil {
			t.Fatalf("reading the due set: %v", err)
		}
		if due == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	t.Logf("the due set of 100,000 files was %d rows after %s", due, time.Since(start).Round(time.Second))
	if due != 0 {
		t.Fatalf("%d of the 100,000 files are still due a tile after %s", due, issue2853DrainBound)
	}

	_, took := issue2837Level(t, c, top+"/"+issue2837Day)
	if took > time.Second {
		t.Errorf("the day holding 5,000 folders took %s after the import, want under a second", took)
	}
}
