//go:build integration

package worklog_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
)

// TestWhereABudgetStandsRealDB (#3738): in exact numbers, on an item, its epic and
// the project with what is below it, for a reader who may see the budget.
func TestWhereABudgetStandsRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Group("Planning", attribute.Attribute{Label: "Estimate", Type: attribute.TypeDuration}, attribute.Attribute{Label: "Ceiling", Type: attribute.TypeMoney, Visibility: attribute.Managers})
	connect(t, w, w.Time(), "hours", "planning.estimate")
	epic := w.Epic(logtest.Website, "Launch")
	item, bare := w.Item(logtest.Website, epic.Reference, "Build the page"), w.Item(logtest.Website, epic.Reference, "Write the text")
	below := w.Item(logtest.Shop, "", "Stock the shop")
	w.Set("work_item", item.ID, `{"planning":{"estimate":"10h","ceiling":"100 USD"}}`)
	w.Set("epic", epic.ID, `{"planning":{"estimate":"0m"}}`)
	w.Set("project", logtest.Website, `{"planning":{"estimate":"20h"}}`)
	for id, hours := range map[string]string{item.ID: "7h 59m", bare.ID: "1m", below.ID: "8h"} {
		w.Add(logtest.Dana, worklog.NewEntry{Log: "time", ID: id, Values: logtest.Values(`{"hours":"` + hours + `","rate":"80 USD"}`)})
	}
	stands := func(who project.Actor, kind string, ids ...string) map[string]*worklog.Standing {
		t.Helper()
		r := reads(t, w, who)
		l, err := r.Log("time")
		require.NoError(t, err)
		out, err := w.Logs.Standings(ctx, r, l, kind, ids)
		require.NoError(t, err)
		return out
	}
	got := stands(logtest.Mia, "work_item", item.ID, bare.ID)
	require.Len(t, got, 1, "an item without a budget stands nowhere")
	st := got[item.ID]
	assert.Equal(t, []bool{true, false}, []bool{st.Reached(79), st.Reached(80)}, "a minute short of it")
	assert.Equal(t, []any{80, "Estimate", item.ID}, []any{st.Budget.Percent, st.Budget.Label, st.Place.ID})
	assert.True(t, stands(logtest.Mia, "epic", epic.ID)[epic.ID].Reached(100), "all of nothing, once anything is recorded")
	st = stands(logtest.Mia, "project", logtest.Website)[logtest.Website]
	assert.Equal(t, []bool{true, false}, []bool{st.Reached(80), st.Reached(81)}, "with the project below")
	assert.Empty(t, stands(logtest.Olu, "work_item", item.ID))
	assert.Empty(t, stands(logtest.Mia, "epic", item.ID), "it is no epic")

	r := reads(t, w, logtest.Mia)
	l, err := r.Log("time")
	require.NoError(t, err)
	w.Stops.EachRead(t, "where budgets stand", func() error {
		_, one := w.Logs.Standings(ctx, r, l, "work_item", []string{item.ID})
		_, all := w.Logs.Standings(ctx, r, l, "project", []string{logtest.Website})
		return errors.Join(one, all)
	})

	connect(t, w, l, "rate", "planning.ceiling")
	assert.Empty(t, stands(logtest.Mia, "work_item", item.ID), "a budget for Leads")
	assert.Equal(t, "USD", stands(logtest.Dana, "work_item", item.ID)[item.ID].Currency)
	w.Define(logdef.Input{Label: "Travel", Fields: []logdef.Field{logtest.Field("Distance", attribute.TypeNumber)}})
	r = reads(t, w, logtest.Dana)
	l, err = r.Log("travel")
	require.NoError(t, err)
	none, err := w.Logs.Standings(ctx, r, l, "work_item", []string{item.ID})
	require.NoError(t, err)
	assert.Empty(t, none, "a logbook without a budget")
}

// TestAClosingThatStopsClosesNothingRealDB (#3737): whichever statement fails, the
// days and the project's history are as they were, and what a close covers is
// never told from half of it.
func TestAClosingThatStopsClosesNothingRealDB(t *testing.T) {
	w := logtest.New(t)
	w.Time()
	w.Add(logtest.Dana, hour("project", logtest.Website, "2027-01-15"))
	state := func() string {
		var out string
		require.NoError(t, w.DB.QueryRowContext(ctx, `SELECT jsonb_build_object('closed', (SELECT jsonb_agg(to_jsonb(c)) FROM project_log_closed c), 'events', (SELECT COUNT(*) FROM project_events))::text`).Scan(&out))
		return out
	}
	one := 1
	w.Stops.EachStatement(t, state, func() error {
		_, err := w.Logs.Close(ctx, logtest.Dana, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: &one})
		return err
	})
	_, err := w.Logs.Close(ctx, logtest.Dana, logtest.Website, "time", worklog.Close{UpTo: "2027-01-15", Expected: &one})
	require.NoError(t, err)
	w.Stops.EachRead(t, "what a close covers", func() error {
		_, closing := w.Logs.Closing(ctx, logtest.Dana, logtest.Website, "time", "2027-01-16")
		_, in := w.Logs.InProject(ctx, logtest.Mia, logtest.Website)
		return errors.Join(closing, in)
	})
	w.Stops.EachStatement(t, state, func() error {
		_, err := w.Logs.Open(ctx, logtest.Dana, logtest.Website, "time")
		return err
	})
}
