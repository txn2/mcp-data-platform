package portalperm

import (
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// The portal pages a link opens, and what governs each (#2907): a
// notification's link must open a page its recipient can open. The sections
// are the portal UI's own (portalSectionOf and SECTION_VISIBLE in
// ui/src/lib/portalAccess.ts), and TestPageSectionsAreThePortals holds the
// two lists together.

// What governs a page beyond the areas.
const (
	// PageAdmin is a page only an administrator opens: everything under
	// /admin, and the knowledge review queue, whose records the admin API
	// serves.
	PageAdmin = "admin"
	// PageKnowledge is the Knowledge section, which knowledge pages, the
	// catalog, memory or search each open.
	PageKnowledge = "knowledge_section"
)

// pagePrefix is the path every portal page is served under.
const pagePrefix = "/portal"

// pageSections are the portal sections an area governs, in the UI's order,
// with the area that opens each.
var pageSections = []struct{ path, area string }{
	{"/resources", AreaResources},
	{"/apis", AreaAPIs},
	{"/scratch-tables", AreaScratchTables},
	{"/automations", AreaAutomations},
	{"/applications", AreaAutomations},
	{"/approvals", AreaAutomations},
	{"/sites", AreaSites},
	{"/prompts", AreaPrompts},
	{"/knowledge", PageKnowledge},
	{"/chat", AreaFeedback},
}

// PageArea is what governs the portal page link opens: "" when every
// signed-in person opens it, an area, PageKnowledge, or PageAdmin. link is a
// portal link (notification.PortalLink's form) or a path under /portal; a
// link to anything else is "", since the portal does not govern it.
func PageArea(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return PageAdmin // a link that cannot be read is opened by nobody else
	}
	route, ok := strings.CutPrefix(u.Path, pagePrefix)
	if !ok || (route != "" && !strings.HasPrefix(route, "/")) {
		return ""
	}
	if area, special := specialPage(route, u.Fragment); special {
		return area
	}
	for _, s := range pageSections {
		if route == s.path || strings.HasPrefix(route, s.path+"/") {
			return s.area
		}
	}
	return ""
}

// specialPage is what governs a page its section does not decide, and false
// for a page its section does.
func specialPage(route, fragment string) (area string, special bool) {
	switch {
	case route == "/admin" || strings.HasPrefix(route, "/admin/"):
		return PageAdmin, true
	case route == "/feedback" || route == "/feedback/":
		// The Inbox is every signed-in person's (#2907); a thread in it is
		// read through the Feedback area.
		if strings.HasPrefix(fragment, "thread-") {
			return AreaFeedback, true
		}
		return "", true
	case isDiscussions(route):
		return AreaFeedback, true
	case isOneApproval(route):
		// One request is open to the people it names (#2907).
		return "", true
	case route == "/knowledge" && fragment == "review":
		return PageAdmin, true
	}
	return "", false
}

// isDiscussions reports whether route is a project's Discussions or one of its
// topics, /projects/<id>/discussions (#3597).
func isDiscussions(route string) bool {
	segments := strings.Split(strings.TrimPrefix(route, "/"), "/")
	return len(segments) > 2 && segments[0] == "projects" && segments[2] == "discussions"
}

// isOneApproval reports whether route is one approval request's page,
// /approvals/<id>.
func isOneApproval(route string) bool {
	id, ok := strings.CutPrefix(route, "/approvals/")
	return ok && id != "" && !strings.Contains(id, "/")
}

// areaOpens says, for each area a page can be governed by, whether a person
// with the portal permissions a opens it.
var areaOpens = map[string]func(a persona.PortalAccess) bool{
	"":                func(persona.PortalAccess) bool { return true },
	AreaResources:     func(a persona.PortalAccess) bool { return reaches(a.Resources) },
	AreaAPIs:          func(a persona.PortalAccess) bool { return reaches(a.APIs) },
	AreaScratchTables: func(a persona.PortalAccess) bool { return reaches(a.ScratchTables) },
	AreaAutomations:   func(a persona.PortalAccess) bool { return persona.On(a.Automations) },
	AreaSites:         func(a persona.PortalAccess) bool { return persona.On(a.Sites) },
	AreaPrompts:       func(a persona.PortalAccess) bool { return persona.On(a.Prompts) },
	AreaFeedback:      func(a persona.PortalAccess) bool { return persona.On(a.Feedback) },
	PageKnowledge: func(a persona.PortalAccess) bool {
		return reaches(a.Knowledge) || reaches(a.Catalog) || persona.On(a.Memory) || persona.On(a.Search)
	},
}

// PageOpens reports whether a person with the portal permissions a, an
// administrator or not, opens the page link names. An administrator opens
// every page; PageAdmin, and an area this does not know, nobody else.
func PageOpens(a persona.PortalAccess, admin bool, link string) bool {
	if admin {
		return true
	}
	opens, ok := areaOpens[PageArea(link)]
	return ok && opens(a)
}

// reaches reports a leveled area set above none.
func reaches(level string) bool { return level != "" && level != persona.PortalNone }
