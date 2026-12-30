//go:build integration

package workitem_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

var (
	ctx   = context.Background()
	admin = attribute.Who{Email: "admin@example.com", Admin: true}
	lead  = project.Actor{Email: "lead@example.com"}
	mia   = project.Actor{Email: "mia@example.com"}
)

// levels gives the Lead of the one project everything and its Member what a
// Member has.
type levels struct{}

func (levels) Levels(_ context.Context, who attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	level := map[string]attribute.Level{admin.Email: attribute.Manage, lead.Email: attribute.Manage, mia.Email: attribute.Write}[who.Email]
	out := map[string]attribute.Level{}
	for _, id := range ids {
		out[id] = level
	}
	return out, nil
}

func (levels) Every(context.Context, string) ([]string, error) { return []string{"prj_1"}, nil }

func values(s string) json.RawMessage { return json.RawMessage(s) }

// texts is the values of an item by attribute.
func texts(groups []attribute.GroupView) map[string]string {
	out := map[string]string{}
	for _, g := range groups {
		for _, a := range g.Attributes {
			for _, v := range a.Values {
				out[a.Key] = v.Text
			}
		}
	}
	return out
}

// TestAttributesOfEpicsAndItemsRealDB (#3711): the values are written with the
// item in one transaction, are part of its version, and narrow each list.
func TestAttributesOfEpicsAndItemsRealDB(t *testing.T) {
	db := testdb.New(t)
	store := projectstore.New(db)
	svc := &project.Service{Repo: store}
	attrs := &attribute.Service{Repo: attrstore.New(db), Access: levels{}}
	w := &workitem.Service{DB: db, Projects: svc, Now: time.Now, Team: func(context.Context, string, string) bool { return true }, Attributes: &workattr.Service{Attributes: attrs}}
	require.NoError(t, store.Insert(ctx, &project.Project{ID: "prj_1", Name: "Website", Status: project.StatusActive}, project.Member{Email: lead.Email, Role: project.RoleLead, AddedBy: lead.Email}))
	_, err := svc.SetMember(ctx, lead, "prj_1", project.MemberInput{Email: mia.Email, Role: project.RoleMember}, nil)
	require.NoError(t, err)
	_, err = attrs.SaveGroup(ctx, admin, attribute.Group{Label: "Planning", Kinds: []string{"epic", "work_item"}, EveryEpic: true, EveryWorkItem: true}, true)
	require.NoError(t, err)
	for _, a := range []attribute.Attribute{
		{Label: "Priority", Type: attribute.TypeText, ShowInLists: true}, {Label: "Margin", Type: attribute.TypeText, Visibility: attribute.Managers},
	} {
		_, err := attrs.SaveConfirmed(ctx, admin, "planning", a, nil)
		require.NoError(t, err)
	}

	_, err = w.CreateEpic(ctx, mia, workitem.EpicInput{Project: "prj_1", Title: "Bad", Attributes: values(`{"planning":{"nothing":"x"}}`)})
	require.Error(t, err)
	e, err := w.CreateEpic(ctx, lead, workitem.EpicInput{Project: "prj_1", Title: "Launch", Attributes: values(`{"planning":{"priority":"High","margin":"thin"}}`)})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"priority": "High", "margin": "thin"}, texts(e.Groups))
	_, err = w.UpdateEpic(ctx, mia, e.Reference, "", workitem.EpicChange{Attributes: values(`{"planning":{"margin":"wide"}}`)})
	require.Error(t, err, "for Leads only")
	e, err = w.UpdateEpic(ctx, mia, e.Reference, "", workitem.EpicChange{BaseVersion: e.Version, Attributes: values(`{"planning":{"priority":"Low"}}`)})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"priority": "Low"}, texts(e.Groups))
	assert.Equal(t, 2, e.Version)

	_, err = w.CreateItem(ctx, mia, workitem.ItemInput{Project: "prj_1", Title: "Bad", Attributes: values(`{"planning":{"nothing":"x"}}`)})
	require.Error(t, err)
	it, err := w.CreateItem(ctx, mia, workitem.ItemInput{Project: "prj_1", Title: "One", State: "todo", Attributes: values(`{"planning":{"priority":"High"}}`)})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"priority": "High"}, texts(it.Groups))
	_, err = w.CreateItem(ctx, mia, workitem.ItemInput{Project: "prj_1", Title: "Two", State: "todo"})
	require.NoError(t, err)
	_, err = w.UpdateItem(ctx, mia, it.Reference, "", workitem.ItemChange{Attributes: values(`{"planning":{"priority":["a","b"]}}`)})
	require.Error(t, err)
	it, err = w.UpdateItem(ctx, lead, it.Reference, "", workitem.ItemChange{BaseVersion: 1, Attributes: values(`{"planning":{"margin":"thin"}}`)})
	require.NoError(t, err)
	assert.Equal(t, 2, it.Version)
	_, err = w.UpdateItem(ctx, mia, it.Reference, "", workitem.ItemChange{BaseVersion: 1, Attributes: values(`{"planning":{"priority":"Low"}}`)})
	var stale *workitem.ConflictError
	require.ErrorAs(t, err, &stale)
	assert.Contains(t, stale.Msg, "changed its attributes")
	same, err := w.UpdateItem(ctx, mia, it.Reference, "", workitem.ItemChange{Attributes: values(`{"planning":{"priority":"High"}}`)})
	require.NoError(t, err)
	assert.Equal(t, 2, same.Version, "the value it holds is no change")

	// Whoever does not read the attribute is not told that it changed.
	_, whole, err := w.Get(ctx, lead, it.Reference, "")
	require.NoError(t, err)
	require.Len(t, whole.History, 2)
	assert.Equal(t, workitem.Change{Action: "attribute_changed", Actor: lead.Email, To: "Margin", At: whole.History[1].At}, whole.History[1])
	_, whole, err = w.Get(ctx, mia, it.Reference, "")
	require.NoError(t, err)
	assert.Len(t, whole.History, 1)

	high := workattr.Filter{JSON: values(`{"planning.priority":"High"}`)}
	unknown := workattr.Filter{Address: []string{"planning.nothing:set:"}}
	list, err := w.List(ctx, mia, workitem.ItemFilter{Attributes: high})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, map[string]string{"priority": "High"}, texts(list[0].Groups))
	_, err = w.List(ctx, mia, workitem.ItemFilter{Attributes: unknown})
	require.Error(t, err)
	b, err := w.BoardOf(ctx, mia, "prj_1", workitem.ItemFilter{Attributes: high})
	require.NoError(t, err)
	assert.Equal(t, []int{1, 1}, []int{len(b.Items), b.Hidden})
	assert.Len(t, b.Items[0].Shown, 1)
	epics, err := w.EpicsOf(ctx, mia, workitem.EpicList{Project: "prj_1", Attributes: workattr.Filter{JSON: values(`{"planning.priority":"Low"}`)}})
	require.NoError(t, err)
	require.Len(t, epics, 1)
	assert.Equal(t, "Launch", epics[0].Title)
	_, err = w.EpicsOf(ctx, mia, workitem.EpicList{Project: "prj_1", Attributes: unknown})
	require.Error(t, err)

	writing, err := w.Writing(ctx, mia)
	require.NoError(t, err)
	held, err := writing.Found(ctx, "prj_1", high)
	require.NoError(t, err)
	assert.Len(t, held, 1)
	_, err = writing.Found(ctx, "", unknown)
	require.Error(t, err)

	// The attributes that cannot be read fail the answer that would leave them
	// out.
	w.Attributes = &workattr.Service{Attributes: &attribute.Service{Repo: down{attrs.Repo}, Access: levels{}}}
	for name, ask := range map[string]func() error{
		"list":  func() error { _, err := w.List(ctx, mia, workitem.ItemFilter{}); return err },
		"board": func() error { _, err := w.BoardOf(ctx, mia, "prj_1", workitem.ItemFilter{}); return err },
		"epics": func() error { _, err := w.Epics(ctx, mia, "prj_1", false); return err },
		"item":  func() error { _, _, err := w.Get(ctx, mia, it.Reference, ""); return err },
		"epic":  func() error { _, _, err := w.Get(ctx, mia, e.Reference, ""); return err },
	} {
		require.ErrorIs(t, ask(), errDown, name)
	}
}

var errDown = errors.New("db down")

// down is attributes whose groups cannot be read.
type down struct{ attribute.Repo }

func (down) Groups(context.Context) ([]attribute.Group, error) { return nil, errDown }
