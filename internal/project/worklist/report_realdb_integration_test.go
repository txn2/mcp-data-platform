//go:build integration

package worklist

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// planned gives every work item an area and a cost, and answers where a report
// reads them.
func (w *world) planned() (area, cost *Held) {
	w.t.Helper()
	attrs, admin := &attribute.Service{Repo: attrstore.New(w.db), Access: everyone{}}, attribute.Who{Admin: true}
	w.work.Attributes = &workattr.Service{Attributes: attrs}
	_, err := attrs.SaveGroup(w.t.Context(), admin, attribute.Group{Label: "Planning", Kinds: []string{"work_item"}, EveryWorkItem: true}, true)
	require.NoError(w.t, err)
	id := func(label, typ string) *Held {
		_, err := attrs.SaveConfirmed(w.t.Context(), admin, "planning", attribute.Attribute{Label: label, Type: typ}, nil)
		require.NoError(w.t, err)
		h := &Held{Everywhere: true}
		require.NoError(w.t, w.db.QueryRowContext(w.t.Context(), `SELECT id FROM attributes WHERE label = $1`, label).Scan(&h.ID))
		return h
	}
	return id("Area", attribute.TypeText), id("Cost", attribute.TypeMoney)
}

func (w *world) report(who project.Actor, of Reporting) *Reported {
	w.t.Helper()
	of.Zone = "America/Los_Angeles"
	r, err := w.lists.Report(w.t.Context(), who, of)
	require.NoError(w.t, err)
	return r
}

// sums is a report's cells in short, in one order.
func (w *world) sums(r *Reported, c Counting) []string {
	w.t.Helper()
	out := []string{}
	require.NoError(w.t, r.Sums(w.t.Context(), c, func(s Sum) { out = append(out, fmt.Sprintf("%s/%s %d %s", s.Row, s.Column, s.Count, s.Added)) }))
	slices.Sort(out)
	return out
}

// TestReportCountsRealDB (#3739): the items the list has, by each of what they can
// be counted by, from the projects the reader opens and no others.
func TestReportCountsRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	every := w.report(priya, Reporting{States: StatesAny})
	assert.ElementsMatch(t, []string{"prj_h", "prj_p"}, every.Projects())
	assert.Equal(t, "America/Los_Angeles", every.Zone().String())
	assert.Equal(t, []string{"prj_h/ 5 0", "prj_p/ 1 0"}, w.sums(every, Counting{Row: By{Key: ByProject}}))
	assert.Equal(t, []string{"prj_h/ 5 0"}, w.sums(w.report(sam, Reporting{States: StatesAny}), Counting{Row: By{Key: ByProject}}), "Payroll is Priya's alone")
	in := w.report(priya, Reporting{States: StatesOpen, Project: "prj_h"})
	assert.Equal(t, []string{"prj_h"}, in.Projects())
	assert.Equal(t, []string{"/backlog 1 0", "priya@example.com/blocked 1 0", "sam@example.com/todo 1 0"}, w.sums(in, Counting{Row: By{Key: ByPerson}, Column: By{Key: ByState}}))
	assert.Equal(t, []string{"Shop/ 3 0"}, w.sums(in, Counting{Row: By{Of: map[string]string{"prj_h": "Shop", "prj_p": "Office"}}}), "what their projects hold")

	items, total, err := in.Page(t.Context(), Counting{Row: By{Key: ByState}}, At{Row: ptr("todo")}, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []any{1, "Order the tills"}, []any{total, items[0].Title})
	items, total, err = in.Page(t.Context(), Counting{}, At{}, 1, 1)
	require.NoError(t, err)
	assert.Equal(t, []int{3, 1}, []int{total, len(items)})
	ids, err := in.IDs(t.Context(), Counting{})
	require.NoError(t, err)
	assert.Len(t, ids, 3)
	assert.Equal(t, ids[1], items[0].ID, "in the order of the list")

	_, err = w.lists.Report(t.Context(), sam, Reporting{States: StatesAny, Project: "prj_p", Zone: "UTC"})
	require.ErrorIs(t, err, project.ErrNotFound)
	for _, of := range []Reporting{{States: "done", Zone: "UTC"}, {States: StatesOpen, Zone: "UTC", From: "soon"}, {States: StatesClosed, Zone: "UTC", From: "soon"}} {
		_, err = w.lists.Report(t.Context(), sam, of)
		var refused *listquery.RefusedError
		require.ErrorAs(t, err, &refused, "%+v", of)
	}
}

func ptr[T any](v T) *T { return &v }

// TestReportDaysRealDB (#3739): the days are the day an item was created on, or for
// closed ones closed on, where the reader is; and so are the weeks and months.
func TestReportDaysRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	// 07:30 UTC is still the day before in Los Angeles.
	for title, at := range map[string]string{"Order the tills": "2026-12-01T07:30:00Z", "Test the tills": "2026-12-07T09:00:00Z", "Print the signs": "2026-12-31T20:00:00Z"} {
		_, err := w.db.ExecContext(t.Context(), `UPDATE portal_knowledge_pages SET created_at = $2 WHERE title = $1`, title, at)
		require.NoError(t, err)
	}
	of := func(from, to string) []string {
		return w.sums(w.report(priya, Reporting{States: StatesOpen, Project: "prj_h", From: from, To: to}), Counting{Row: By{Key: ByCreatedMonth}, Column: By{Key: ByCreatedWeek}})
	}
	assert.Equal(t, []string{"2026-11/2026-11-30 1 0", "2026-12/2026-12-07 1 0", "2026-12/2026-12-28 1 0"}, of("", ""))
	assert.Equal(t, []string{"2026-12/2026-12-07 1 0", "2026-12/2026-12-28 1 0"}, of("2026-12-01", ""))
	assert.Equal(t, []string{"2026-11/2026-11-30 1 0"}, of("", "2026-11-30"))
	assert.Equal(t, []string{"2026-12/2026-12-07 1 0"}, of("2026-12-01", "2026-12-30"))
	empty := w.report(priya, Reporting{States: StatesOpen, Project: "prj_h", From: "2020-01-01", To: "2020-01-31"})
	assert.Empty(t, w.sums(empty, Counting{}))
	for id, want := range map[string]bool{"prj_h": true, "prj_none": false} {
		any, err := empty.AnyIn(t.Context(), []string{id})
		require.NoError(t, err)
		assert.Equal(t, want, any, "whatever the days are: %s", id)
	}

	closed := func(from string) []string {
		return w.sums(w.report(priya, Reporting{States: StatesClosed, Project: "prj_h", From: from}), Counting{Row: By{Key: ByEpic}})
	}
	require.Len(t, closed("2026-01-01"), 1, "both are in the project's ongoing work")
	assert.Empty(t, closed("2099-01-01"))
	months := w.sums(w.report(priya, Reporting{States: StatesClosed, Project: "prj_h"}), Counting{Row: By{Key: ByClosedMonth}, Column: By{Key: ByClosedWeek}})
	require.NotEmpty(t, months)
	assert.NotContains(t, months, "/ 2 0", "an item that is closed has the day it was")
}

// TestReportAddsUpRealDB (#3739): an amount in one currency, by what the items hold,
// and a value only where the project has its group.
func TestReportAddsUpRealDB(t *testing.T) {
	w := newWorld(t)
	area, cost := w.planned()
	add := func(title, values string) {
		w.add(workitem.ItemInput{Title: title, State: "todo", Attributes: json.RawMessage(values)})
	}
	add("Tills", `{"planning":{"area":"Shop","cost":"1200.50 USD"}}`)
	add("Signs", `{"planning":{"area":"Shop","cost":"99.50 USD"}}`)
	add("Van", `{"planning":{"area":"Yard","cost":"80 EUR"}}`)
	add("Paint", `{}`)
	r := w.report(sam, Reporting{States: StatesOpen})
	dollars := Counting{Row: By{Held: area}, Sum: cost, Currency: "USD"}
	assert.Equal(t, []string{"/ 1 0", "Shop/ 2 130000"}, w.sums(r, dollars), "in cents, as an amount is stored: one without an amount counts, one in euros does not")
	dollars.Currency = "EUR"
	assert.Equal(t, []string{"/ 1 0", "Yard/ 1 8000"}, w.sums(r, dollars))
	found, err := r.Currencies(t.Context(), cost)
	require.NoError(t, err)
	assert.Equal(t, []string{"EUR", "USD"}, found)
	items, total, err := r.Page(t.Context(), Counting{Row: By{Held: area}, Column: By{Key: ByState}, Sum: cost, Currency: "USD"}, At{Row: ptr("Shop"), Column: ptr("todo")}, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 2}, []int{total, len(items)})

	elsewhere := &Held{ID: area.ID, On: []string{"prj_p"}}
	assert.Equal(t, []string{"/ 4 0"}, w.sums(r, Counting{Row: By{Held: elsewhere}}), "a value of a group the project has not says nothing")
	here := &Held{ID: area.ID, On: []string{"prj_h"}}
	assert.Equal(t, []string{"/ 1 0", "Shop/ 2 0", "Yard/ 1 0"}, w.sums(r, Counting{Row: By{Held: here}}))
}

// TestReportSaysWhenTheDatabaseStopsRealDB: no part of a report is taken for
// nothing to report.
func TestReportSaysWhenTheDatabaseStopsRealDB(t *testing.T) {
	w := newWorld(t)
	w.fill()
	r := w.report(priya, Reporting{States: StatesAny})
	down, stops := testdb.Stopping(t, w.dsn)
	r.s = &Service{DB: down, Work: w.work, Now: w.lists.Now}
	held := &Held{ID: "a1", Everywhere: true}
	for name, read := range map[string]func() error{
		"sums":       func() error { return r.Sums(t.Context(), Counting{Row: By{Held: held}, Sum: held}, func(Sum) {}) },
		"any":        func() error { _, err := r.AnyIn(t.Context(), []string{"prj_h"}); return err },
		"currencies": func() error { _, err := r.Currencies(t.Context(), held); return err },
		"page":       func() error { _, _, err := r.Page(t.Context(), Counting{}, At{}, 0, 10); return err },
		"ids":        func() error { _, err := r.IDs(t.Context(), Counting{}); return err },
	} {
		stops.EachRead(t, name, read)
	}
}
