package accessreq

import (
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// sectionNames are the sections a person can ask for (#3434), by the area a
// refusal names, with the name the navigation has.
var sectionNames = map[string]string{
	portalperm.AreaAssets: "Assets", portalperm.AreaResources: "Resources", portalperm.AreaKnowledge: "Knowledge", portalperm.AreaCatalog: "Catalog", portalperm.AreaAPIs: "APIs",
	portalperm.AreaScratchTables: "Scratch tables", portalperm.AreaFeedback: "Feedback", portalperm.AreaPrompts: "Prompts", portalperm.AreaAutomations: "Automations",
	portalperm.AreaSites: "Sites", portalperm.AreaSearch: "Search", portalperm.AreaMemory: "Memory",
}

// hasSection reports whether a person's portal access includes a section.
func hasSection(a persona.PortalAccess, section string) bool {
	levels := map[string]string{
		portalperm.AreaAssets: a.Assets, portalperm.AreaResources: a.Resources, portalperm.AreaKnowledge: a.Knowledge, portalperm.AreaCatalog: a.Catalog, portalperm.AreaAPIs: a.APIs,
		portalperm.AreaScratchTables: a.ScratchTables,
	}
	if level, ok := levels[section]; ok {
		return level != "" && level != persona.PortalNone
	}
	switches := map[string]*bool{
		portalperm.AreaFeedback: a.Feedback, portalperm.AreaPrompts: a.Prompts, portalperm.AreaAutomations: a.Automations, portalperm.AreaSites: a.Sites,
		portalperm.AreaSearch: a.Search, portalperm.AreaMemory: a.Memory,
	}
	on, ok := switches[section]
	return ok && persona.On(on)
}

// Section is a part of the portal a persona opens.
type Section struct {
	Key  string `json:"key" example:"scratch_tables"`
	Name string `json:"name" example:"Scratch tables"`
}

// Sections are those a portal access includes, by name.
func Sections(a persona.PortalAccess) []Section {
	out := []Section{}
	for key, name := range sectionNames {
		if hasSection(a, key) {
			out = append(out, Section{Key: key, Name: name})
		}
	}
	slices.SortFunc(out, func(x, y Section) int { return strings.Compare(x.Name, y.Name) })
	return out
}
