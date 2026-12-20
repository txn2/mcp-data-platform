package attributetest

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrtool"
)

// OnTools gives the tools of a test attributes: the group Client deliverable
// on the kinds named, with a Billing code and a managers-only Rate, and the
// group Project details, which is on projects only. Everyone manages every
// item.
func OnTools(tb testing.TB, kinds ...string) {
	tb.Helper()
	s := &attribute.Service{Repo: &Memory{}, Access: everyone{}}
	group := func(label string, kinds []string, attributes ...attribute.Attribute) {
		tb.Helper()
		g, err := s.SaveGroup(context.Background(), Admin, attribute.Group{Label: label, Kinds: kinds}, true)
		if err != nil {
			tb.Fatalf("group %s: %v", label, err)
		}
		for _, a := range attributes {
			if _, err := s.SaveAttribute(context.Background(), Admin, g.Key, a, true); err != nil {
				tb.Fatalf("attribute %s: %v", a.Label, err)
			}
		}
	}
	group("Client deliverable", kinds,
		attribute.Attribute{Label: "Billing code", Type: attribute.TypeText},
		attribute.Attribute{Label: "Rate", Type: attribute.TypeMoney, Visibility: attribute.Managers})
	group("Project details", []string{attribute.KindProject}, attribute.Attribute{Label: "Goal", Type: attribute.TypeText})
	attrtool.Install(onTools{s})
	tb.Cleanup(func() { attrtool.Install(nil) })
}

// everyone manages every item.
type everyone struct{}

// Levels is Manage on each.
func (everyone) Levels(_ context.Context, _ attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	for _, id := range ids {
		out[id] = attribute.Manage
	}
	return out, nil
}

// Every names none.
func (everyone) Every(context.Context, string) ([]string, error) { return nil, nil }

// onTools is the attributes every tool reads and sets, for one caller.
type onTools struct{ service *attribute.Service }

// Of is an item's groups as the administrator sees them.
func (o onTools) Of(ctx context.Context, kind, id string) ([]attribute.GroupView, error) {
	card, err := o.service.Of(ctx, Admin, kind, id)
	if err != nil {
		return nil, err
	}
	return card.Groups, nil
}

// Plan checks a change the administrator makes.
func (o onTools) Plan(ctx context.Context, kind, id string, in attribute.Edit) (attrtool.Write, error) {
	p, err := o.service.Plan(ctx, Admin, kind, id, in)
	if err != nil {
		return nil, err
	}
	return p.Write, nil
}
