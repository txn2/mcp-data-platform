package attributetest

import (
	"context"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/attribute"
)

// Admin defines the groups of a test.
var Admin = attribute.Who{Email: "admin@example.com", Admin: true}

// Service is attributes in memory under access, with the groups Client
// project (added to projects, sites and assets) and Project details (on every
// project).
func Service(tb testing.TB, access attribute.Access) (*attribute.Service, *Memory) {
	tb.Helper()
	m := &Memory{}
	s := &attribute.Service{Repo: m, Access: access}
	Define(tb, s)
	return s, m
}

// Define adds the test's groups to s.
func Define(tb testing.TB, s *attribute.Service) {
	tb.Helper()
	group := func(g attribute.Group, attributes ...attribute.Attribute) {
		tb.Helper()
		saved, err := s.SaveGroup(context.Background(), Admin, g, true)
		if err != nil {
			tb.Fatalf("group %s: %v", g.Label, err)
		}
		for _, a := range attributes {
			if _, err := s.SaveAttribute(context.Background(), Admin, saved.Key, a, true); err != nil {
				tb.Fatalf("attribute %s: %v", a.Label, err)
			}
		}
	}
	group(attribute.Group{Label: "Client project", Description: "Work done for a client", Kinds: []string{"project", "site", "asset"}},
		attribute.Attribute{Label: "Billing code", Type: attribute.TypeText, Required: true, ShowInLists: true},
		attribute.Attribute{Label: "Email", Type: attribute.TypeEmail, Multiple: true},
		attribute.Attribute{Label: "Phone numbers", Type: attribute.TypePhone, Multiple: true},
		attribute.Attribute{Label: "Start", Type: attribute.TypeDate},
		attribute.Attribute{Label: "Service level", Type: attribute.TypeChoice, Options: []attribute.Option{
			{Label: "Standard"}, {Label: "Priority", Aliases: []string{"Prio"}},
		}},
		attribute.Attribute{Label: "Rate", Type: attribute.TypeMoney, Visibility: attribute.Managers, ShowInLists: true},
		attribute.Attribute{Label: "Warehouse", Type: attribute.TypeConnection},
		attribute.Attribute{Label: "Sponsor", Type: attribute.TypePerson},
	)
	group(attribute.Group{Label: "Project details", Kinds: []string{"project"}, EveryProject: true},
		attribute.Attribute{Label: "Goal", Type: attribute.TypeLongText},
		attribute.Attribute{Label: "Seats", Type: attribute.TypeWhole, Unit: "people"},
		attribute.Attribute{Label: "Distance", Type: attribute.TypeNumber, Unit: "km"},
		attribute.Attribute{Label: "Public", Type: attribute.TypeYesNo},
		attribute.Attribute{Label: "Contract", Type: attribute.TypeLink},
	)
}
