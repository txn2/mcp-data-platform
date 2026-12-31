//go:build integration

package logreport_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
)

// TestAReportSaysWhatIsClosedRealDB (#3737): over the projects its reader opens,
// a close of a project above included.
func TestAReportSaysWhatIsClosedRealDB(t *testing.T) {
	w, s := planted(t)
	month := logreport.Asked{From: "2027-01-01", To: "2027-01-15"}
	assert.Equal(t, logreport.Closed{Period: logreport.ClosedNone}, read(t, s, logtest.Mia, month).Closed)
	shut := func(who project.Actor, in, day string) {
		held, err := w.Logs.Closing(ctx, who, in, "time", day)
		require.NoError(t, err)
		_, err = w.Logs.Close(ctx, who, in, "time", worklog.Close{UpTo: day, Expected: &held.Entries})
		require.NoError(t, err)
	}
	shut(logtest.Dana, logtest.Website, "2027-01-15")
	whole := logreport.Closed{Period: logreport.ClosedWhole, UpTo: "2027-01-15"}
	assert.Equal(t, whole, read(t, s, logtest.Mia, month).Closed)
	shop := month
	shop.Project = logtest.Shop
	assert.Equal(t, whole, read(t, s, logtest.Mia, shop).Closed, "the project above closed it")
	assert.Equal(t, logreport.Closed{Period: logreport.ClosedPart}, read(t, s, logtest.Admin, month).Closed, "Harbor is in this one, and is open")
	assert.Equal(t, logreport.Closed{Period: logreport.ClosedNone}, read(t, s, logtest.Olu, month).Closed, "nothing is said of a project its reader does not open")
	longer := logreport.Asked{From: "2027-01-01", To: "2027-01-31", Project: logtest.Website}
	assert.Equal(t, logreport.Closed{Period: logreport.ClosedPart, UpTo: "2027-01-15"}, read(t, s, logtest.Mia, longer).Closed)
}
