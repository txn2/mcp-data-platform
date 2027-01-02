// Package portalperm decides which portal area a request belongs to and
// whether a persona's portal permissions admit it (#2225).
//
// A persona's Portal block (persona.PortalAccess) sets one level per area. The
// navigation hides what a persona lacks, and this is the half that makes the
// setting hold for a client that never reads the navigation: every route of an
// area answers 403 when the level does not allow the request. The route table
// is here, apart from the gate that applies it, so the table can be read and
// tested as one list.
package portalperm

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// The areas a refusal names, in the words the persona editor uses.
const (
	AreaAssets      = "assets"
	AreaKnowledge   = "knowledge"
	AreaCatalog     = "catalog"
	AreaAPIs        = "apis"
	AreaFeedback    = "feedback"
	AreaPrompts     = "prompts"
	AreaAutomations = "automations"
	AreaSites       = "sites"
	AreaSearch      = "search"
	AreaMemory      = "memory"
	// AreaResources is managed resources: refused here only on the table
	// routes over a resource, which sit outside the resources API's own
	// level check (#2257).
	AreaResources = "resources"
	// AreaScratchTables is the scratch-table routes (#2257).
	AreaScratchTables = "scratch_tables"
	// AreaExternal names what an external persona's people never reach.
	AreaExternal = "external"
)

const (
	portalPrefix = "/api/v1/portal/"
	apisPrefix   = "/api/v1/apis"
	// The scratch-table routes outside /api/v1/portal/ (#2257): the
	// cross-source listing, the connection picker, and a resource's tables.
	tablesPrefix    = "/api/v1/tables"
	tableConnsPath  = "/api/v1/table-connections"
	resourcesPrefix = "/api/v1/resources/"
	tablesSegment   = "tables"
)

// externalAllowed are the only first segments a person of an external
// persona reaches (#2290): who they are, what is shared with them (the site
// environments too, #2718), feedback on it, their own notification settings
// and history, and their own recents and favorites, which list only what they
// can open (#2724), and the views shared with their persona or address,
// which run over what they can open (#2505), and what is waiting on them,
// whose every source applies their areas (#2907), and taking back what they
// did themselves (#3307), and the one list of what is shared with them, which
// leaves out prompts for them (#3661), and their notifications by time (#3598),
// with no planned work, since they are on no project's team. Every other portal
// route, one added later included, is refused them.
var externalAllowed = map[string]bool{
	"me": true, "assets": true, "collections": true, "shared-with-me": true, "shared-collections": true,
	"shared-sites": true, "threads": true, "worklist": true, "feedback": true, "notification-prefs": true,
	"notifications": true, "recents": true, "favorites": true, "views": true, "waiting": true,
	"undo": true, "shared-items": true, "my-timeline": true,
}

// externalFiles are the routes of Resources a person of an external persona
// reaches (#3349, #3351): their own files and those shared with them, held to
// what the resources API lets them open, and asking for one again.
func externalFiles(segments []string) bool {
	rest, ok := strings.CutPrefix(strings.Join(segments, "/"), "resources/")
	if !ok {
		return false
	}
	_, ofOne, one := strings.Cut(rest, "/")
	if !one {
		return slices.Contains([]string{"list", "libraries", "folders", "bulk"}, rest)
	}
	return slices.Contains([]string{"place", "who-can-open", "ended-share", "opened", "uses", "access-request", "access-requests"}, ofOne)
}

// takesBack reports a person taking back their own request for access
// (#3306), which the route holds to who made it. Answering one, and the list
// of those that wait, stay refused.
func takesBack(method string, segments []string) bool {
	return method == http.MethodDelete && len(segments) == 2 && segments[0] == "access-requests"
}

// segmentAreas maps the first path segment after /api/v1/portal/ to the
// switch that governs it. A segment absent here and from the leveled areas
// below belongs to no area: the caller's own profile, keys, sessions and
// notification settings, which every persona keeps.
var segmentAreas = map[string]struct {
	area string
	on   func(persona.PortalAccess) *bool
}{
	"threads":            {AreaFeedback, func(a persona.PortalAccess) *bool { return a.Feedback }},
	"worklist":           {AreaFeedback, func(a persona.PortalAccess) *bool { return a.Feedback }},
	"chats":              {AreaFeedback, func(a persona.PortalAccess) *bool { return a.Feedback }}, // #3602
	"feedback":           {AreaFeedback, func(a persona.PortalAccess) *bool { return a.Feedback }},
	"prompts":            {AreaPrompts, func(a persona.PortalAccess) *bool { return a.Prompts }},
	"prompt-collections": {AreaPrompts, func(a persona.PortalAccess) *bool { return a.Prompts }},
	"shared-prompts":     {AreaPrompts, func(a persona.PortalAccess) *bool { return a.Prompts }},
	"scripts":            {AreaAutomations, automations},
	// What starts an automation, its schedules and the address it answers at.
	"handlers":         {AreaAutomations, automations},
	"handler-scripts":  {AreaAutomations, automations},
	"schedules":        {AreaAutomations, automations},
	"endpoints":        {AreaAutomations, automations},
	"applications":     {AreaAutomations, automations},
	"application-list": {AreaAutomations, automations},
	"application-jobs": {AreaAutomations, automations},
	// Whether a new application can have a name.
	"application-name-available": {AreaAutomations, automations},
	// The databases a new application chooses from (#2491) and the queue a
	// form's public use is approved through (#2494) are Automations'.
	"application-databases": {AreaAutomations, automations},
	"approvals":             {AreaAutomations, automations},
	"application-addresses": {AreaAutomations, automations},
	// The templates an API catalog's vendor publishes (#2880).
	"vendor-templates": {AreaAutomations, automations},
	"sites":            {AreaSites, func(a persona.PortalAccess) *bool { return a.Sites }},
	"search":           {AreaSearch, func(a persona.PortalAccess) *bool { return a.Search }},
	"memory":           {AreaMemory, func(a persona.PortalAccess) *bool { return a.Memory }},
	"knowledge":        {AreaMemory, func(a persona.PortalAccess) *bool { return a.Memory }},
}

func automations(a persona.PortalAccess) *bool { return a.Automations }

// Refused returns the area a request belongs to when the permissions do not
// admit it, and "" when they do or the request belongs to no area.
func Refused(a persona.PortalAccess, method, path string) string {
	if strings.HasPrefix(path, apisPrefix) {
		return refuseBelow(a.APIs, persona.PortalBrowse, AreaAPIs)
	}
	if area, ok := refusedTables(a, method, path); ok {
		return area
	}
	rest, ok := strings.CutPrefix(path, portalPrefix)
	if !ok {
		return ""
	}
	segments := strings.Split(rest, "/")
	write := isWrite(method)
	if a.External && !externalAllowed[segments[0]] && !externalFiles(segments) && !takesBack(method, segments) {
		return AreaExternal
	}
	switch segments[0] {
	case "assets", "collections":
		return refusedItem(a, method, segments)
	case "knowledge-pages":
		return refuseBelow(a.Knowledge, readOrWrite(write), AreaKnowledge)
	case "catalog":
		return refuseBelow(a.Catalog, readOrWrite(write), AreaCatalog)
	case "approvals":
		if oneRequest(method, segments) {
			return ""
		}
	}
	if s, ok := segmentAreas[governing(segments)]; ok && !persona.On(s.on(a)) {
		return s.area
	}
	return ""
}

// governing is the segment that says which area a route belongs to: the first,
// but for the topics of a project, which are read by who reads threads (#3597).
func governing(segments []string) string {
	if len(segments) > 2 && segments[0] == "projects" && segments[2] == "topics" {
		return "threads"
	}
	return segments[0]
}

// oneRequest reports a route over one approval request: reading it, its page,
// the calls of its plan and its requester's recent calls, and deciding it or
// taking it back. A request that names a
// person is theirs to open and decide whatever their portal areas (#2907);
// the approval service still refuses everyone it does not let read or
// decide the request, and the queue stays the Automations area's.
func oneRequest(method string, segments []string) bool {
	if len(segments) < 2 || segments[1] == "" {
		return false
	}
	below := segments[2:]
	if len(below) == 0 {
		return method == http.MethodGet
	}
	switch below[0] {
	case "calls", "page":
		return len(below) == 1 && method == http.MethodGet
	case "plan":
		return len(below) == 2 && method == http.MethodGet
	case "decide", "approve", "decline", "withdraw":
		return len(below) == 1 && method == http.MethodPost
	}
	return false
}

// refusedTables decides the scratch-table routes, reporting ok when path is
// one: listing needs the list level and registering or unregistering the
// register level, and a resource's tables need a Resources level above none
// as well, since registering publishes the file's rows (#2257).
func refusedTables(a persona.PortalAccess, method, path string) (area string, ok bool) {
	write := isWrite(method)
	scratch := func() string {
		if write {
			return refuseBelow(a.ScratchTables, persona.PortalRegister, AreaScratchTables)
		}
		return refuseBelow(a.ScratchTables, persona.PortalList, AreaScratchTables)
	}
	if path == tableConnsPath || path == tablesPrefix || strings.HasPrefix(path, tablesPrefix+"/") {
		return scratch(), true
	}
	if rest, found := strings.CutPrefix(path, resourcesPrefix); found && hasTablesSegment(rest) {
		if a.Resources == persona.PortalNone {
			return AreaResources, true
		}
		return scratch(), true
	}
	if rest, found := strings.CutPrefix(path, portalPrefix+"assets/"); found && hasTablesSegment(rest) {
		return scratch(), true
	}
	return "", false
}

// hasTablesSegment reports whether the path after a collection names an
// item's tables: {id}/tables or {id}/tables/{regID}.
func hasTablesSegment(rest string) bool {
	segments := strings.Split(rest, "/")
	return len(segments) >= 2 && segments[1] == tablesSegment
}

// refusedItem is the assets area: creating an asset or collection, or copying
// one, needs the own level; sign-off is feedback. Every other route of an item
// is decided by the item's own sharing, which a person at the shared level
// reads through. A PDF is not decided here: its routes are mounted apart from
// the portal's and check PDF export themselves (internal/httpserver/pdfhttp).
func refusedItem(a persona.PortalAccess, method string, segments []string) string {
	last := segments[len(segments)-1]
	creates := method == http.MethodPost && (len(segments) == 1 || last == "copy")
	switch {
	case creates:
		return refuseBelow(a.Assets, persona.PortalOwn, AreaAssets)
	case last == "signoff" && !persona.On(a.Feedback):
		return AreaFeedback
	}
	return ""
}

func refuseBelow(level, want, area string) string {
	if persona.AtLeast(level, want) {
		return ""
	}
	return area
}

func readOrWrite(write bool) string {
	if write {
		return persona.PortalWrite
	}
	return persona.PortalRead
}

func isWrite(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// ThreadsRoute is the route every feedback thread is read through.
const ThreadsRoute = "/api/v1/portal/threads"

// ReadsThreads reports whether a person with these permissions reads feedback
// threads (#2907): the Feedback area, which an administrator always has. A
// person who reads none is told about none.
func ReadsThreads(a persona.PortalAccess, admin bool) bool {
	return admin || Refused(a, http.MethodGet, ThreadsRoute) == ""
}

// ShowsChats reports whether the portal shows chats to the caller the gate admitted on
// ctx (#3602): what has to ask it for General, which everyone else is in (#3611).
func ShowsChats(ctx context.Context) bool {
	return Admits(ctx, http.MethodGet, portalPrefix+"chats")
}

// accessKey carries the caller's resolved portal permissions on a request's
// context.
type accessKey struct{}

// WithAccess puts the caller's resolved portal permissions on ctx: the access
// gate does, after admitting the request, so a handler can ask whether the
// caller reaches another area before naming something in it (#2735).
func WithAccess(ctx context.Context, a persona.PortalAccess) context.Context {
	return context.WithValue(ctx, accessKey{}, a)
}

// Admits reports whether the permissions on ctx admit a request of method to
// path. A context the gate did not admit admits nothing.
func Admits(ctx context.Context, method, path string) bool {
	a, ok := ctx.Value(accessKey{}).(persona.PortalAccess)
	return ok && Refused(a, method, path) == ""
}
