package portalperm

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func TestRefusedNamesTheAreaAPersonaLacks(t *testing.T) {
	off := false
	lacking := persona.PortalAccess{
		Assets: persona.PortalShared, Knowledge: persona.PortalRead, Catalog: persona.PortalNone, APIs: persona.PortalNone,
		Feedback: &off, Prompts: &off, Automations: &off, Sites: &off, Search: &off, Memory: &off, Download: &off,
	}
	full := persona.FullPortalAccess()
	cases := []struct {
		method, path, want string
	}{
		{http.MethodGet, "/api/v1/portal/knowledge-pages", ""},
		{http.MethodPost, "/api/v1/portal/knowledge-pages", AreaKnowledge},
		{http.MethodPut, "/api/v1/portal/knowledge-pages/p1", AreaKnowledge},
		{http.MethodGet, "/api/v1/portal/catalog/datasets", AreaCatalog},
		{http.MethodGet, "/api/v1/apis", AreaAPIs},
		{http.MethodGet, "/api/v1/apis/billing/operations", AreaAPIs},
		{http.MethodGet, "/api/v1/portal/threads", AreaFeedback},
		{http.MethodGet, "/api/v1/portal/feedback/activity", AreaFeedback},
		{http.MethodGet, "/api/v1/portal/projects/prj_1/topics/list", AreaFeedback},
		{http.MethodPost, "/api/v1/portal/projects/prj_1/topics", AreaFeedback},
		{http.MethodDelete, "/api/v1/portal/projects/prj_1/topics/th1", AreaFeedback},
		{http.MethodGet, "/api/v1/portal/projects/prj_1/header", ""},
		{http.MethodGet, "/api/v1/portal/activity/overview", ""},
		{http.MethodGet, "/api/v1/portal/assets/a1/signoff", AreaFeedback},
		{http.MethodGet, "/api/v1/portal/prompts", AreaPrompts},
		{http.MethodGet, "/api/v1/portal/shared-prompts", AreaPrompts},
		{http.MethodGet, "/api/v1/portal/scripts", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/applications", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/application-list", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/application-jobs", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/application-name-available", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/schedules/list", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/handler-scripts", AreaAutomations},
		{http.MethodDelete, "/api/v1/portal/handlers/h1", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/endpoints/name-available", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/application-databases", AreaAutomations},
		// The queue and filing a request are Automations'; one request is
		// open to the people it names, whatever their areas (#2907), and the
		// approval service refuses everyone else.
		{http.MethodGet, "/api/v1/portal/approvals", AreaAutomations},
		{http.MethodPost, "/api/v1/portal/approvals", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/approvals/apr_1", ""},
		{http.MethodGet, "/api/v1/portal/approvals/apr_1/calls", ""},
		{http.MethodPost, "/api/v1/portal/approvals/apr_1/decide", ""},
		{http.MethodGet, "/api/v1/portal/approvals/apr_1/page", ""},
		{http.MethodGet, "/api/v1/portal/approvals/apr_1/plan/2", ""},
		{http.MethodPost, "/api/v1/portal/approvals/apr_1/approve", ""},
		{http.MethodPost, "/api/v1/portal/approvals/apr_1/decline", ""},
		{http.MethodPost, "/api/v1/portal/approvals/apr_1/withdraw", ""},
		{http.MethodGet, "/api/v1/portal/approvals/apr_1/approve", AreaAutomations},
		{http.MethodPost, "/api/v1/portal/approvals/apr_1/page", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/approvals/apr_1/plan", AreaAutomations},
		{http.MethodPost, "/api/v1/portal/approvals/apr_1/approve/again", AreaAutomations},
		{http.MethodPost, "/api/v1/portal/approvals/apr_1", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/approvals/apr_1/decide", AreaAutomations},
		{http.MethodPost, "/api/v1/portal/approvals/apr_1/calls", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/approvals//calls", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/approvals/apr_1/other", AreaAutomations},
		{http.MethodGet, "/api/v1/portal/waiting", ""},
		// #3710: whose a request is, which its own rule decides.
		{http.MethodPost, "/api/v1/portal/waiting/approval/apr_1/holder", ""},
		{http.MethodDelete, "/api/v1/portal/waiting/access_request/ar_1/holder", ""},
		{http.MethodGet, "/api/v1/portal/sites", AreaSites},
		{http.MethodPost, "/api/v1/portal/sites", AreaSites},
		{http.MethodGet, "/api/v1/portal/sites/marketing/releases", AreaSites},
		{http.MethodPut, "/api/v1/portal/sites/marketing/access/a@b.example", AreaSites},
		{http.MethodGet, "/api/v1/portal/search", AreaSearch},
		{http.MethodGet, "/api/v1/portal/memory/records", AreaMemory},
		{http.MethodGet, "/api/v1/portal/knowledge/insights", AreaMemory},
		{http.MethodPost, "/api/v1/portal/assets", AreaAssets},
		{http.MethodPost, "/api/v1/portal/collections", AreaAssets},
		{http.MethodPost, "/api/v1/portal/assets/a1/copy", AreaAssets},
		// What a person at the shared level still does: read and work on
		// what is shared with them, and everything outside an area.
		{http.MethodGet, "/api/v1/portal/assets/a1", ""},
		{http.MethodGet, "/api/v1/portal/assets/a1/content", ""},
		{http.MethodPut, "/api/v1/portal/assets/a1", ""},
		{http.MethodGet, "/api/v1/portal/shared-with-me", ""},
		{http.MethodGet, "/api/v1/portal/me", ""},
		{http.MethodGet, "/api/v1/portal/notifications", ""},
		{http.MethodGet, "/portal/view/abc", ""},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, Refused(lacking, c.method, c.path), "%s %s", c.method, c.path)
		assert.Empty(t, Refused(full, c.method, c.path), "full access refused %s %s", c.method, c.path)
	}
}

func TestReadLevelsReadAndWriteLevelsWrite(t *testing.T) {
	read := persona.PortalAccess{Knowledge: persona.PortalRead, Catalog: persona.PortalRead}
	assert.Empty(t, Refused(read, http.MethodGet, "/api/v1/portal/catalog/datasets"))
	assert.Equal(t, AreaCatalog, Refused(read, http.MethodPost, "/api/v1/portal/catalog/datasets/x/aspects"))
	none := persona.PortalAccess{Knowledge: persona.PortalNone}
	assert.Equal(t, AreaKnowledge, Refused(none, http.MethodGet, "/api/v1/portal/knowledge-pages"))
}

// A person of an external persona reaches no directory, keys or channels.
func TestRefusedWithholdsTheDirectoryFromAnExternalPersona(t *testing.T) {
	external := persona.PortalAccess{External: true}
	for _, path := range []string{"/api/v1/portal/users", "/api/v1/portal/mention-candidates", "/api/v1/portal/api-keys", "/api/v1/portal/channels"} {
		assert.Equal(t, AreaExternal, Refused(external, http.MethodGet, path), path)
		assert.Empty(t, Refused(persona.FullPortalAccess(), http.MethodGet, path), path)
	}
}

// A person of an external persona reaches only the routes named for them
// (#2290): what is shared with them, feedback on it and their own settings.
// Every other segment is refused, one no list names included.
func TestRefusedHoldsAnExternalPersonaToItsRoutes(t *testing.T) {
	ext := (&persona.Persona{Name: "client-a", External: true}).PortalPermissions(nil)
	for _, path := range []string{
		"/api/v1/portal/me", "/api/v1/portal/assets/a1", "/api/v1/portal/collections/c1", "/api/v1/portal/shared-with-me",
		"/api/v1/portal/shared-collections", "/api/v1/portal/threads", "/api/v1/portal/worklist", "/api/v1/portal/feedback",
		"/api/v1/portal/notification-prefs", "/api/v1/portal/notifications",
		"/api/v1/portal/recents", "/api/v1/portal/favorites", "/api/v1/portal/shared-sites", "/api/v1/portal/shared-items",
		"/api/v1/portal/resources/list", "/api/v1/portal/resources/r1/ended-share", "/api/v1/portal/resources/r1/access-request",
		// #2505: the views shared with their persona or address.
		"/api/v1/portal/views", "/api/v1/portal/views/v1/run",
		// #2907: what is waiting on them, each source applying their areas.
		"/api/v1/portal/waiting",
		// #3710: refused by the route itself, as a request that does not exist.
		"/api/v1/portal/waiting/approval/apr_1/holder",
		// #3598: their notifications by time.
		"/api/v1/portal/my-timeline/lines",
	} {
		assert.Empty(t, Refused(ext, http.MethodGet, path), path)
	}
	// #3306: they take back their own request, and answer none.
	assert.Empty(t, Refused(ext, http.MethodDelete, "/api/v1/portal/access-requests/ar_1"))
	assert.Equal(t, AreaExternal, Refused(ext, http.MethodPost, "/api/v1/portal/access-requests/ar_1/approve"))
	assert.Equal(t, AreaExternal, Refused(ext, http.MethodPost, "/api/v1/portal/access-requests/portal"))
	assert.Equal(t, AreaExternal, Refused(ext, http.MethodDelete, "/api/v1/portal/access-requests/ar_1/approve"))
	// #2724: Home records an open and stars an item for them too.
	assert.Empty(t, Refused(ext, http.MethodPost, "/api/v1/portal/recents"))
	assert.Empty(t, Refused(ext, http.MethodPut, "/api/v1/portal/favorites/asset/a1"))
	for _, path := range []string{"/api/v1/portal/trash", "/api/v1/portal/unused", "/api/v1/portal/duplicates"} {
		assert.Equal(t, AreaExternal, Refused(ext, http.MethodGet, path), "an external person owns nothing to clean up: %s", path)
	}
	for _, path := range []string{
		"/api/v1/portal/calls", "/api/v1/portal/sessions", "/api/v1/portal/events/e1", "/api/v1/portal/activity/overview",
		"/api/v1/portal/access-requests", "/api/v1/portal/share-personas", "/api/v1/portal/resources/r1/producers",
		"/api/v1/portal/approvals/apr_1", "/api/v1/portal/approvals/apr_1/calls",
		"/api/v1/portal/calendar", "/api/v1/portal/a-route-added-later",
	} {
		assert.Equal(t, AreaExternal, Refused(ext, http.MethodGet, path), path)
		assert.NotEqual(t, AreaExternal, Refused(persona.FullPortalAccess(), http.MethodGet, path), path)
	}
}

// The scratch-table routes sit outside /api/v1/portal/ and were refused
// nothing (#2257): listing needs the list level, registering the register
// level, and a resource's tables a Resources level above none.
func TestRefusedHoldsTheScratchTableRoutes(t *testing.T) {
	none := persona.PortalAccess{ScratchTables: persona.PortalNone, Resources: persona.PortalOwn}
	list := persona.PortalAccess{ScratchTables: persona.PortalList, Resources: persona.PortalOwn}
	noResources := persona.PortalAccess{ScratchTables: persona.PortalRegister, Resources: persona.PortalNone}
	cases := []struct {
		access             persona.PortalAccess
		method, path, want string
	}{
		{none, http.MethodGet, "/api/v1/tables", AreaScratchTables},
		{none, http.MethodGet, "/api/v1/tables/reg1", AreaScratchTables},
		{none, http.MethodGet, "/api/v1/table-connections", AreaScratchTables},
		{none, http.MethodGet, "/api/v1/resources/r1/tables", AreaScratchTables},
		{none, http.MethodPost, "/api/v1/portal/assets/a1/tables", AreaScratchTables},
		{list, http.MethodGet, "/api/v1/tables", ""},
		{list, http.MethodGet, "/api/v1/resources/r1/tables", ""},
		{list, http.MethodPost, "/api/v1/resources/r1/tables", AreaScratchTables},
		{list, http.MethodDelete, "/api/v1/portal/assets/a1/tables/reg1", AreaScratchTables},
		{noResources, http.MethodPost, "/api/v1/resources/r1/tables", AreaResources},
		{noResources, http.MethodPost, "/api/v1/portal/assets/a1/tables", ""},
		// Not a table route: the resources API decides these itself.
		{none, http.MethodGet, "/api/v1/resources/r1", ""},
		{none, http.MethodGet, "/api/v1/resources/tables", ""},
		{none, http.MethodGet, "/api/v1/tablesx", ""},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, Refused(c.access, c.method, c.path), "%s %s", c.method, c.path)
	}
	ext := (&persona.Persona{Name: "vendors", External: true}).PortalPermissions(nil)
	assert.Equal(t, AreaScratchTables, Refused(ext, http.MethodGet, "/api/v1/tables"), "External takes scratch tables away")
	assert.Empty(t, Refused(persona.FullPortalAccess(), http.MethodPost, "/api/v1/resources/r1/tables"))
}

// #2735: the permissions the gate admitted a request with answer whether the
// caller reaches another area; a context the gate did not admit reaches none.
func TestAdmits(t *testing.T) {
	ctx := context.Background()
	assert.False(t, Admits(ctx, http.MethodGet, "/api/v1/portal/applications"), "no permissions on the context admit nothing")
	full := WithAccess(ctx, persona.FullPortalAccess())
	assert.True(t, Admits(full, http.MethodGet, "/api/v1/portal/applications"))
	off := false
	noAutomations := WithAccess(ctx, persona.PortalAccess{Automations: &off})
	assert.False(t, Admits(noAutomations, http.MethodGet, "/api/v1/portal/applications"),
		"applications are opened in the Automations area")
}

// TestReadsThreads: a persona reads feedback threads with the Feedback area,
// and an administrator always does (#2907).
func TestReadsThreads(t *testing.T) {
	off := false
	without := persona.FullPortalAccess()
	without.Feedback = &off
	if !ReadsThreads(persona.FullPortalAccess(), false) {
		t.Error("full access reads threads")
	}
	if ReadsThreads(without, false) {
		t.Error("a persona without Feedback reads no thread")
	}
	if !ReadsThreads(without, true) {
		t.Error("an administrator reads threads")
	}
}
