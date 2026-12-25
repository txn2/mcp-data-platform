package catalogscanapi

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogscan"
)

// Every heading of the list sorts it, and a word is found in what a part that
// could not be read says.
func TestScanRowsInEveryOrder(t *testing.T) {
	at := func(hour int) *time.Time {
		d := time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC)
		return &d
	}
	rows := []ScanRow{
		{Connection: "Alpha", ConnectionKind: "trino", Result: resultComplete, Found: 9, Removed: 0, TookSeconds: 3, FinishedAt: at(9)},
		{Connection: "beta", ConnectionKind: "graphql", Result: resultFailed, Found: 0, Removed: 0, TookSeconds: 9, FinishedAt: at(7), Error: "refused"},
		{Connection: "gamma", ConnectionKind: "api", Result: resultPartly, Found: 4, Removed: 2, TookSeconds: 1, FinishedAt: at(8), Unread: []catalogscan.Unread{{Path: "hive.pay", Error: "access denied"}}},
	}
	names := func(req listquery.Request) []string {
		req.Page, req.PerPage = 1, 50
		items, _ := scanRows.Of(rows, req)
		out := make([]string, 0, len(items))
		for _, r := range items {
			out = append(out, r.Connection)
		}
		return out
	}
	for sort, want := range map[string][]string{
		"":         {"beta", "gamma", "Alpha"},
		"result":   {"beta", "gamma", "Alpha"},
		"name":     {"Alpha", "beta", "gamma"},
		"kind":     {"gamma", "beta", "Alpha"},
		"found":    {"beta", "gamma", "Alpha"},
		"took":     {"gamma", "Alpha", "beta"},
		"finished": {"beta", "gamma", "Alpha"},
	} {
		assert.Equal(t, want, names(listquery.Request{Sort: sort}), "by %q", sort)
	}
	assert.Equal(t, "gamma", names(listquery.Request{Sort: "removed", Desc: true})[0])
	assert.Equal(t, []string{"gamma"}, names(listquery.Request{Query: "denied"}))
	assert.Equal(t, []string{"gamma"}, names(listquery.Request{Filters: map[string][]string{"removed": {"yes"}}}))
	assert.Equal(t, []string{"beta"}, names(listquery.Request{Filters: map[string][]string{"result": {resultFailed}}}))
	assert.Equal(t, []string{"Alpha"}, names(listquery.Request{Filters: map[string][]string{"kind": {"trino"}}}))
}

func TestProgressOfAScan(t *testing.T) {
	rows := []ScanRow{{Scanning: "reading"}, {}, {Scanning: "waiting"}}
	assert.Equal(t, &Progress{Everything: true, Finished: 1, Total: 3}, progressOf(rows, catalogscan.State{Everything: true}))
	assert.Equal(t, &Progress{Total: 2}, progressOf(rows, catalogscan.State{}), "single ones are counted among themselves")
	assert.Nil(t, progressOf(rows[1:2], catalogscan.State{Everything: true}))
}
