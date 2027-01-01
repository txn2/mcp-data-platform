//go:build integration

package worklog_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logview"
)

// spent is a budget in short: what there is, what is used and what is left, or
// how much it is over by.
func spent(b *logview.Budget) []string {
	if b == nil {
		return nil
	}
	out := []string{b.Budget.Text, b.Used.Text}
	if b.Over != nil {
		return append(out, "over "+b.Over.Text)
	}
	return append(out, "left "+b.Left.Text)
}

// connect compares a logbook's field with an attribute.
func connect(t *testing.T, w *logtest.World, l *logdef.Log, field, of string) {
	t.Helper()
	fields := make([]logdef.Field, 0, len(l.Fields))
	for _, f := range l.Fields {
		fields = append(fields, logdef.Field{Attribute: f})
	}
	_, err := w.Defs.Save(ctx, attribute.Who(logtest.Admin), l.Key, logdef.Input{
		Label: l.Label, On: l.On, EveryProject: l.EveryProject, Others: l.Others, Fields: fields, Budget: &logdef.Budget{Field: field, Attribute: of},
	}, false)
	require.NoError(t, err)
}

func onOne(t *testing.T, w *logtest.World, who project.Actor, kind, id string) *worklog.LoggedOn {
	t.Helper()
	on, err := w.Logs.Logged(ctx, who, kind, id)
	require.NoError(t, err)
	return on
}

func budgetOf(on *worklog.LoggedOn) *logview.Budget {
	for _, l := range on.Logs {
		if l.Budget != nil {
			return l.Budget
		}
	}
	return nil
}

// TestABudgetIsComparedWithWhatIsRecordedRealDB (#3713): on an item, its epic, a
// project and the one above it, with a value that was there before the logbook was.
func TestABudgetIsComparedWithWhatIsRecordedRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Group("Planning", attribute.Attribute{Label: "Estimate", Type: attribute.TypeDuration})
	one, two := w.Epic(logtest.Website, "Launch"), w.Epic(logtest.Website, "Later")
	item := w.Item(logtest.Website, one.Reference, "Build the page")
	plain := w.Item(logtest.Website, one.Reference, "Write the text")
	inShop := w.Item(logtest.Shop, "", "Stock the shop")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"8h"}}`)
	w.Set("epic", one.ID, `{"planning":{"estimate":"20h"}}`)
	w.Set("epic", two.ID, `{"planning":{"estimate":"1h"}}`)
	w.Set("project", logtest.Website, `{"planning":{"estimate":"40h"}}`)
	l := w.Time()
	hours := func(id, n string) {
		w.Add(logtest.Mia, worklog.NewEntry{Log: "time", ID: id, Values: logtest.Values(`{"hours":"` + n + `"}`)})
	}
	hours(item.ID, "5h 15m")
	hours(plain.ID, "45m")
	hours(inShop.ID, "2h")
	assert.Nil(t, budgetOf(onOne(t, w, logtest.Mia, "work_item", item.ID)))

	connect(t, w, l, "hours", "planning.estimate")
	b := budgetOf(onOne(t, w, logtest.Mia, "work_item", item.ID))
	assert.Equal(t, []string{"8h", "5h 15m", "left 2h 45m"}, spent(b))
	assert.Equal(t, []any{66, "work_item", "Estimate", "planning.estimate"}, []any{b.Percent, b.Of, b.Label, b.Attribute})
	epic := budgetOf(onOne(t, w, logtest.Mia, "epic", one.ID))
	assert.Equal(t, []string{"20h", "6h", "left 14h"}, spent(epic))
	assert.Equal(t, "8h", epic.GivenOut.Text)
	assert.Equal(t, []string{"40h", "8h", "left 32h"}, spent(budgetOf(onOne(t, w, logtest.Mia, "project", logtest.Website))))
	assert.Nil(t, budgetOf(onOne(t, w, logtest.Mia, "project", logtest.Shop)), "it holds none")
	below := onOne(t, w, logtest.Mia, "work_item", plain.ID)
	assert.Nil(t, budgetOf(below))
	assert.Equal(t, []string{"20h", "6h", "left 14h"}, spent(below.Above))

	// What is used goes with an item to another epic, and is over there.
	_, err := w.Work.UpdateItem(ctx, logtest.Dana, item.Reference, "", workitem.ItemChange{Epic: &two.Reference})
	require.NoError(t, err)
	assert.Equal(t, []string{"20h", "45m", "left 19h 15m"}, spent(budgetOf(onOne(t, w, logtest.Mia, "epic", one.ID))))
	over := budgetOf(onOne(t, w, logtest.Mia, "epic", two.ID))
	assert.Equal(t, []string{"1h", "5h 15m", "over 4h 15m"}, spent(over))
	assert.Equal(t, 525, over.Percent)

	each, err := w.Logs.LoggedEach(ctx, logtest.Mia, "epic", []string{one.ID, two.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{"1h", "5h 15m", "over 4h 15m"}, spent(each[two.ID][0].Budget))
	assert.Equal(t, "8h", each[two.ID][0].Budget.GivenOut.Text)
	assert.Nil(t, each[one.ID][0].Budget.GivenOut)
	fresh := w.Item(logtest.Website, one.Reference, "Not begun")
	w.Set("work_item", fresh.ID, `{"planning":{"estimate":"3h"}}`)
	each, err = w.Logs.LoggedEach(ctx, logtest.Mia, "work_item", []string{fresh.ID, item.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{"3h", "0m", "left 3h"}, spent(each[fresh.ID][0].Budget), "a budget nothing is recorded against")
	hours(fresh.ID, "9h")

	// Turned off for the item, or no longer in use, the attribute is no budget.
	_, err = w.DB.ExecContext(ctx, `UPDATE attributes SET retired = TRUE WHERE key = 'estimate'`)
	require.NoError(t, err)
	assert.Nil(t, budgetOf(onOne(t, w, logtest.Mia, "work_item", item.ID)))
}

// TestABudgetForLeadsIsNotToldRealDB (#3713): neither it nor what is used, left
// or over, for an attribute or a field that is for Leads only.
func TestABudgetForLeadsIsNotToldRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Group("Money", attribute.Attribute{Label: "Budget", Type: attribute.TypeMoney, Visibility: attribute.Managers}, attribute.Attribute{Label: "Allowance", Type: attribute.TypeMoney})
	l := w.Time()
	item := w.Item(logtest.Website, "", "Build the page")
	w.Set("work_item", item.ID, `{"money":{"budget":"100 USD","allowance":"50 USD"}}`)
	for _, v := range []string{`{"hours":"1h","rate":"80.50 USD"}`, `{"hours":"1h","rate":"30 USD"}`, `{"hours":"1h","rate":"5 EUR"}`} {
		w.Add(logtest.Dana, worklog.NewEntry{Log: "time", ID: item.ID, Values: logtest.Values(v)})
	}
	for of, want := range map[string][]string{"money.budget": {"100.00 USD", "110.50 USD", "over 10.50 USD"}, "money.allowance": {"50.00 USD", "110.50 USD", "over 60.50 USD"}} {
		connect(t, w, l, "rate", of)
		assert.Equal(t, want, spent(budgetOf(onOne(t, w, logtest.Dana, "work_item", item.ID))), "in its own currency alone")
		on := onOne(t, w, logtest.Mia, "work_item", item.ID)
		assert.Nil(t, budgetOf(on))
		assert.Equal(t, map[string]string{"Time": "Hours 3h"}, texts(on.Logs))
		each, err := w.Logs.LoggedEach(ctx, logtest.Vic, "work_item", []string{item.ID})
		require.NoError(t, err)
		assert.Equal(t, on.Logs, each[item.ID])
		logs, err := w.Logs.List(ctx, logtest.Mia)
		require.NoError(t, err)
		assert.Nil(t, logs[0].Budget)
	}
	assert.Equal(t, map[string]string{"Time": "Hours 3h, Rate 5.00 EUR, Rate 110.50 USD"}, texts(onOne(t, w, logtest.Dana, "work_item", item.ID).Logs))

	// Dana leads Website and not Harbor: a total of both has no field for Leads.
	w.Add(logtest.Olu, worklog.NewEntry{Log: "time", ID: logtest.Harbor, Values: logtest.Values(`{"hours":"1h","rate":"7 USD"}`)})
	_, err := w.Projects.SetMember(ctx, logtest.Olu, logtest.Harbor, project.MemberInput{Email: logtest.Dana.Email, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"Time": "Hours 4h"}, texts(search(t, w, logtest.Dana, worklog.Filter{}, worklog.Part{}).Totals))
	for _, e := range search(t, w, logtest.Dana, worklog.Filter{}, worklog.Part{Limit: 10}).Entries {
		if e.On.ID == logtest.Harbor {
			assert.Len(t, e.Values, 1)
			assert.False(t, e.CanChange)
		} else {
			assert.Len(t, e.Values, 2)
		}
	}
}

// TestABudgetLeavesOutAPartItsReaderDoesNotLeadRealDB: Dana leads Website and is a
// Viewer of the project below it. What Shop's entries hold in a field for Leads is
// not hers to read, and it is not in what a budget of Website has used either.
func TestABudgetLeavesOutAPartItsReaderDoesNotLeadRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Group("Money", attribute.Attribute{Label: "Budget", Type: attribute.TypeMoney})
	connect(t, w, w.Time(), "rate", "money.budget")
	w.Set("project", logtest.Website, `{"money":{"budget":"100 USD"}}`)
	for _, in := range []string{logtest.Website, logtest.Shop} {
		w.Add(logtest.Dana, worklog.NewEntry{Log: "time", ID: in, Values: logtest.Values(`{"hours":"1h","rate":"30 USD"}`)})
	}
	assert.Equal(t, []string{"100.00 USD", "60.00 USD", "left 40.00 USD"}, spent(budgetOf(onOne(t, w, logtest.Dana, "project", logtest.Website))))

	// Olu first: a project keeps a Lead.
	for _, in := range []project.MemberInput{{Email: logtest.Olu.Email, Role: project.RoleLead}, {Email: logtest.Dana.Email, Role: project.RoleViewer}} {
		_, err := w.Projects.SetMember(ctx, logtest.Admin, logtest.Shop, in, nil)
		require.NoError(t, err)
	}
	on := onOne(t, w, logtest.Dana, "project", logtest.Website)
	assert.Equal(t, map[string]string{"Time": "Hours 2h"}, texts(on.Logs))
	assert.Nil(t, budgetOf(on), "the 60.00 USD would say what Shop's entries hold")
	assert.Equal(t, []string{"100.00 USD", "60.00 USD", "left 40.00 USD"}, spent(budgetOf(onOne(t, w, logtest.Admin, "project", logtest.Website))))
}

// TestWhatAFilterKeepsRealDB: each narrows the entries and their totals alike.
func TestWhatAFilterKeepsRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	epic := w.Epic(logtest.Website, "Launch")
	item := w.Item(logtest.Website, epic.Reference, "Build the page")
	for _, n := range []worklog.NewEntry{{ID: item.ID, Day: "2027-01-01"}, {ID: epic.ID, Day: "2027-01-02"}, {ID: logtest.Website, Day: "2027-01-03"}, {ID: logtest.Shop, Day: "2027-01-04", Person: logtest.Noor.Email}} {
		n.Log, n.Values = "time", logtest.Values(`{"hours":"1h"}`)
		w.Add(logtest.Dana, n)
	}
	r, err := w.Logs.Read(ctx, logtest.Vic)
	require.NoError(t, err)
	at := func(kind, id string) *worklog.Place {
		p, err := w.Logs.Place(ctx, r, kind, id)
		require.NoError(t, err)
		return p
	}
	l, err := r.Log("time")
	require.NoError(t, err)
	for want, f := range map[int]worklog.Filter{
		4: {On: at("project", logtest.Website), Under: true, Log: l}, 1: {On: at("project", logtest.Website)}, 2: {On: at("epic", epic.ID), Under: true},
		3: {From: "2027-01-02"},
	} {
		page := search(t, w, logtest.Vic, f, worklog.Part{})
		assert.Equal(t, want, page.Total)
		assert.Len(t, page.Entries, want)
	}
	assert.Equal(t, 1, search(t, w, logtest.Vic, worklog.Filter{Person: logtest.Noor.Email, To: "2027-01-04"}, worklog.Part{}).Total)
	second := search(t, w, logtest.Vic, worklog.Filter{}, worklog.Part{Offset: 1, Limit: 2})
	assert.Equal(t, []string{"2027-01-03", "2027-01-02"}, []string{second.Entries[0].Day, second.Entries[1].Day})
	assert.Equal(t, 4, second.Total)
}
