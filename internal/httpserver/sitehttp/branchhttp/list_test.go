package branchhttp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
)

func TestBranchList(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	branch := func(name, owner, status string, day int) site.BranchSummary {
		return site.BranchSummary{Name: name, OwnerEmail: owner, Status: status, CreatedAt: at.AddDate(0, 0, day)}
	}
	all := []site.BranchSummary{
		branch("winter", "aa@example.com", site.BranchOpen, 3), branch("search", "zz@example.com", site.BranchReleased, 2),
		branch("map", "aa@example.com", site.BranchClosed, 1),
	}
	names := map[string]string{"aa@example.com": "Zoe Hall", "zz@example.com": "Alex Rivera"}
	page := func(req listquery.Request) ([]string, listquery.Counts) {
		req.Page, req.PerPage = 1, 50
		got, counts := branchList(names).Of(all, req)
		out := make([]string, 0, len(got))
		for _, b := range got {
			out = append(out, b.Name)
		}
		return out, counts
	}
	got, counts := page(listquery.Request{})
	assert.Equal(t, []string{"winter", "search", "map"}, got, "the newest first")
	assert.ElementsMatch(t, []listquery.Value{{Value: "open", Count: 1}, {Value: "ended", Count: 2}, {Value: "released", Count: 1}, {Value: "closed", Count: 1}}, counts.Filters["state"])
	got, _ = page(listquery.Request{Filters: map[string][]string{"state": {ended}}})
	assert.Equal(t, []string{"search", "map"}, got)
	got, _ = page(listquery.Request{Sort: "owner"})
	assert.Equal(t, []string{"search", "winter", "map"}, got, "by the name that is shown, not the address")
	got, _ = page(listquery.Request{Query: "zoe"})
	assert.Equal(t, []string{"winter", "map"}, got)
	got, _ = page(listquery.Request{Sort: "name"})
	assert.Equal(t, []string{"map", "search", "winter"}, got)
	got, _ = page(listquery.Request{Sort: "started"})
	assert.Equal(t, []string{"map", "search", "winter"}, got)
}
