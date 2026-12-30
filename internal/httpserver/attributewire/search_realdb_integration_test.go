//go:build integration

package attributewire

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/work"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// everyWork lets the Lead manage everything and nobody else read any of it.
type everyWork struct{}

func (everyWork) Levels(_ context.Context, who attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	for _, id := range ids {
		if who.Email == lead || who.Admin {
			out[id] = attribute.Manage
		}
	}
	return out, nil
}

func (everyWork) Every(context.Context, string) ([]string, error) { return nil, nil }

// TestSearchOfWorkByAttributeRealDB (#3711): a filter finds the work items that
// hold the value, for an assistant and in the portal; a person's words find them
// in the portal and an assistant's plain search leaves work out.
func TestSearchOfWorkByAttributeRealDB(t *testing.T) {
	db := testdb.New(t)
	store := projectstore.New(db)
	svc := &project.Service{Repo: store, Items: opens{}}
	svc.Attributes = &attribute.Service{Repo: attrstore.New(db), Access: everyWork{}}
	who := attribute.Who{Admin: true}
	_, err := svc.Attributes.SaveGroup(t.Context(), who, attribute.Group{Label: "Planning", Kinds: []string{"work_item"}, EveryWorkItem: true}, true)
	require.NoError(t, err)
	_, err = svc.Attributes.SaveConfirmed(t.Context(), who, "planning", attribute.Attribute{Label: "Ticket", Type: attribute.TypeText}, nil)
	require.NoError(t, err)
	require.NoError(t, store.Insert(t.Context(), &project.Project{ID: "prj_1", Name: "Website", Status: project.StatusActive}, project.Member{Email: lead, Role: project.RoleLead, AddedBy: lead}))
	items := &workitem.Service{DB: db, Projects: svc, Now: time.Now, Attributes: &workattr.Service{Attributes: svc.Attributes}}
	it, err := items.CreateItem(t.Context(), project.Actor{Email: lead}, workitem.ItemInput{Project: "prj_1", Title: "Order the tills", Attributes: json.RawMessage(`{"planning":{"ticket":"KESTREL-9"}}`)})
	require.NoError(t, err)

	s := NewSearch(&work.Finder{Projects: svc, Attributes: svc.Attributes, DB: db}, actorFrom, "https://platform.example.com")
	inPortal := func(email string) context.Context {
		return portal.ContextWithUser(context.Background(), &portal.User{Email: email})
	}
	for name, ctx := range map[string]context.Context{"https://platform.example.com": as(lead), "": inPortal(lead)} {
		got, err := s.ByFilter(ctx, knowledge.AttributeFilter{Filter: json.RawMessage(`{"planning.ticket":"KESTREL-9"}`)})
		require.NoError(t, err)
		require.Len(t, got, 1, name)
		assert.Equal(t, []string{"work_item", it.ID, "Order the tills", name + "/portal/projects/prj_1/work/" + it.Reference}, []string{got[0].Kind, got[0].ID, got[0].Name, got[0].URL})
	}
	got, err := s.ByWords(inPortal(lead), "kestrel-9", 10)
	require.NoError(t, err)
	assert.Len(t, got, 1)
	got, err = s.ByWords(as(lead), "kestrel-9", 10)
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = s.ByWords(inPortal(member), "kestrel-9", 10)
	require.NoError(t, err)
	assert.Empty(t, got, "a project not opened")
}
