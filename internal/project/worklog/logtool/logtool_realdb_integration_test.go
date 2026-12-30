//go:build integration

package logtool_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projecttool"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtool"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

type agent struct {
	t    *testing.T
	w    *logtest.World
	tool *projecttool.Tool
	who  project.Actor
}

func work(t *testing.T) *agent {
	t.Helper()
	w := logtest.New(t)
	a := &agent{t: t, w: w, who: logtest.Mia}
	a.tool = &projecttool.Tool{
		Service: w.Projects, Work: w.Work, Actor: func(context.Context) project.Actor { return a.who },
		Logs: &logtool.Tool{Entries: w.Logs, Reports: &logreport.Service{Entries: w.Logs}, Named: w.Work.KindOf, PortalBase: "https://platform.example.com/"},
	}
	return a
}

// call sends arguments as a client does, and answers what the tool says.
func (a *agent) call(refused bool, args string) string {
	a.t.Helper()
	var in projecttool.Input
	require.NoError(a.t, json.Unmarshal([]byte(args), &in))
	got, _, err := a.tool.Handle(mcpcontext.WithSource(context.Background(), mcpcontext.SourceMCP), in)
	require.NoError(a.t, err)
	said, ok := got.Content[0].(*mcp.TextContent)
	require.True(a.t, ok)
	require.Equal(a.t, refused, got.IsError, "%s: %s", args, said.Text)
	return said.Text
}

type said struct {
	Entry    entry
	Entries  []entry
	Existing []entry
	Notice   string
	Total    int
	Totals   []struct {
		Reference string
		Logged    []struct {
			Totals []struct {
				Text string
			}
		}
	}
}

type entry struct {
	ID      string
	Version int
	Day     string
	ByAgent bool `json:"by_agent"`
	On      struct{ URL string }
}

func (a *agent) said(args string) said {
	a.t.Helper()
	var out said
	require.NoError(a.t, json.Unmarshal([]byte(a.call(false, args)), &out))
	return out
}

// #3712: an assistant records entries, once however often it sends them.
func TestAnAssistantRecordsRealDB(t *testing.T) {
	a := work(t)
	a.w.Time()
	it := a.w.Item(logtest.Website, "", "Write the text")
	first := a.said(`{"command":"log_add","ref":"` + it.Reference + `","log":"time","values":{"hours":"1h 30m"}}`)
	require.Len(t, first.Entries, 1)
	assert.Equal(t, logtest.Today, first.Entries[0].Day)
	assert.True(t, first.Entries[0].ByAgent)
	assert.Contains(t, first.Entries[0].On.URL, "https://platform.example.com/portal/")
	require.Len(t, first.Totals, 1)
	assert.Equal(t, it.Reference, first.Totals[0].Reference)
	assert.Equal(t, "1h 30m", first.Totals[0].Logged[0].Totals[0].Text)

	// The values as a string of JSON are the same entry.
	same := a.said(`{"command":"log_add","ref":"` + it.Reference + `","log":"time","values":"{\"hours\":\"90m\"}"}`)
	assert.Empty(t, same.Entries)
	assert.Equal(t, first.Entries[0].ID, same.Existing[0].ID)
	assert.NotEmpty(t, same.Notice)
	more := a.said(`{"command":"log_add","log":"time","ref":"` + it.Reference + `","again":true,"day":"2027-01-19","entries":[{"values":{"hours":"1h"}},{"project":"` + logtest.Shop + `","values":{"hours":"2h"},"day":"2027-01-18","key":"row-7"}]}`)
	require.Len(t, more.Entries, 2)
	assert.Equal(t, []string{"2027-01-19", "2027-01-18"}, []string{more.Entries[0].Day, more.Entries[1].Day})
	assert.Len(t, more.Totals, 2)
	kept := a.said(`{"command":"log_add","log":"time","entries":"[{\"project\":\"` + logtest.Shop + `\",\"values\":{\"hours\":\"2h\"},\"key\":\"row-7\"}]"}`)
	assert.Empty(t, kept.Entries)
	assert.Len(t, kept.Existing, 1)

	assert.Contains(t, a.call(true, `{"command":"log_add","log":"time","entries":[{"ref":"`+it.Reference+`","values":{"hours":"1h"}},{"ref":"`+it.Reference+`","values":{"hours":"soon"}}]}`), "entry 2: ")
	assert.Contains(t, a.call(true, `{"command":"log_add","log":"time","entries":[{"ref":"`+it.Reference+`","values":{"hours":"1h"}},{"ref":"ZZZ-9","values":{"hours":"1h"}}]}`), "ZZZ-9")
	a.call(true, `{"command":"log_add","ref":"`+it.Reference+`","log":"time","person":"noor@example.com","values":{"hours":"1h"}}`)
	a.who = logtest.Olu
	a.call(true, `{"command":"log_add","ref":"`+it.Reference+`","log":"time","values":{"hours":"1h"}}`)
	a.call(true, `{"command":"log_add","project":"`+logtest.Website+`","log":"time","values":{"hours":"1h"}}`)
}

func TestAnAssistantReadsAndChangesRealDB(t *testing.T) {
	a := work(t)
	a.w.Time()
	it, other := a.w.Item(logtest.Website, "", "Write the text"), a.w.Item(logtest.Website, "", "Build the page")
	id := a.said(`{"command":"log_add","ref":"` + it.Reference + `","log":"time","values":{"hours":"1h"},"note":"Draft"}`).Entries[0].ID
	logs := a.call(false, `{"command":"logs"}`)
	assert.Contains(t, logs, `"key":"time"`)
	assert.NotContains(t, logs, "Rate", "a field for Leads only")
	assert.Contains(t, a.call(false, `{"command":"logs","ref":"`+it.Reference+`"}`), `"recordable":["time"]`)
	a.call(true, `{"command":"logs","ref":"ZZZ-9"}`)
	a.call(true, `{"command":"logs","project":"`+logtest.Harbor+`"}`)

	changed := a.said(`{"command":"log_update","entry":"` + id + `","values":{"hours":"2h"},"ref":"` + other.Reference + `","base_version":1}`)
	assert.Equal(t, 2, changed.Entry.Version)
	assert.Contains(t, a.call(true, `{"command":"log_update","entry":"`+id+`","note":"Late","base_version":1}`), "log_list")
	a.call(true, `{"command":"log_update","entry":"`+id+`","ref":"ZZZ-9","base_version":2}`)
	assert.Equal(t, 0, a.said(`{"command":"log_list","ref":"`+it.Reference+`"}`).Total)
	assert.Equal(t, 1, a.said(`{"command":"log_list","project":"`+logtest.Website+`","person":"me","from":"2027-01-01","to":"2027-01-31"}`).Total)
	a.call(true, `{"command":"log_list","ref":"ZZZ-9"}`)
	a.call(true, `{"command":"log_list","log":"nothing"}`)

	assert.Contains(t, a.call(false, `{"command":"report","log":"time"}`), `"2h"`)
	assert.Equal(t, 1, a.said(`{"command":"report","log":"time","rows":"work_item","row":"`+other.ID+`"}`).Total)
	assert.Contains(t, a.call(true, `{"command":"report","log":"time","row":"x","rows":"weather"}`), "no field by that name")
	a.w.Define(logdef.Input{Label: "Expenses", EveryProject: true, Fields: []logdef.Field{logtest.Field("Amount", attribute.TypeMoney)}})
	a.said(`{"command":"log_add","log":"expenses","project":"` + logtest.Website + `","entries":[{"values":{"amount":{"amount":1,"currency":"USD"}}},{"values":{"amount":"2 EUR"}}]}`)
	assert.Contains(t, a.call(true, `{"command":"report","log":"expenses"}`), "EUR, USD")

	a.who = logtest.Noor
	a.call(true, `{"command":"log_remove","entry":"`+id+`"}`)
	a.who = logtest.Mia
	assert.JSONEq(t, `{"ok":true}`, a.call(false, `{"command":"log_remove","entry":"`+id+`"}`))
	a.call(true, `{"command":"log_remove","entry":"`+id+`"}`)
}

func TestWhatIsNotReadIsRefusedWithoutRepeatingItRealDB(t *testing.T) {
	var in projecttool.Input
	for _, body := range []string{`{"values":"secret"}`, `{"values":["secret"]}`, `{"entries":"secret"}`, `{"entries":{"log":"secret"}}`} {
		err := json.Unmarshal([]byte(body), &in)
		require.Error(t, err, body)
		assert.NotContains(t, err.Error(), "secret")
	}
	require.NoError(t, json.Unmarshal([]byte(`{"values":"","entries":" "}`), &in))
	assert.Empty(t, in.Values)
	assert.Empty(t, in.Entries)
}
