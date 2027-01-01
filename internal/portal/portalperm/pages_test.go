package portalperm

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// TestPageSectionsAreThePortals holds the server's table of governed pages to
// the portal UI's (#2907): the sections portalSectionOf names and
// SECTION_VISIBLE rules over are pageSections', in the same order.
func TestPageSectionsAreThePortals(t *testing.T) {
	src, err := os.ReadFile("../../../ui/src/lib/portalAccess.ts")
	require.NoError(t, err)
	text := string(src)

	loop := regexp.MustCompile(`for \(const section of \[([^\]]*)\]\)`).FindStringSubmatch(text)
	require.Len(t, loop, 2, "portalSectionOf's section list not found")
	ui := quoted(loop[1])

	ours := make([]string, 0, len(pageSections))
	for _, s := range pageSections {
		ours = append(ours, s.path)
	}
	assert.Equal(t, ui, ours, "portalSectionOf lists the sections pageSections governs, in order")

	block := regexp.MustCompile(`(?s)const SECTION_VISIBLE[^{]*\{(.*?)\n\};`).FindStringSubmatch(text)
	require.Len(t, block, 2, "SECTION_VISIBLE not found")
	keys := regexp.MustCompile(`(?m)^\s*"(/[a-z-]+)":`).FindAllStringSubmatch(block[1], -1)
	visible := make([]string, 0, len(keys))
	for _, k := range keys {
		visible = append(visible, k[1])
	}
	sort.Strings(visible)
	sorted := append([]string(nil), ours...)
	sort.Strings(sorted)
	assert.Equal(t, sorted, visible, "SECTION_VISIBLE rules over the same sections")

	assert.Contains(t, text, `/^\/approvals\/[^/]+$/`, "the UI opens one approval request to the people it names, as PageArea does")
}

func quoted(list string) []string {
	matches := regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(list, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

func TestPageArea(t *testing.T) {
	for link, want := range map[string]string{
		"https://p.example.com/portal/assets/a1":             "",
		"https://p.example.com/portal/collections/c1":        "",
		"https://p.example.com/portal/view/tok":              "",
		"https://p.example.com/portal/feedback":              "",
		"https://p.example.com/portal/feedback#waiting":      "",
		"https://p.example.com/portal/feedback#thread-th1":   AreaFeedback,
		"https://p.example.com/portal/chat":                  AreaFeedback,
		"https://p.example.com/portal/chat/cht_1#message-m1": AreaFeedback,
		"https://p.example.com/portal/approvals/apr_1":       "",
		"https://p.example.com/portal/approvals":             AreaAutomations,
		"https://p.example.com/portal/approvals?request=a1":  AreaAutomations,
		"https://p.example.com/portal/approvals/apr_1/calls": AreaAutomations,
		"https://p.example.com/portal/approvals/":            AreaAutomations,
		"https://p.example.com/portal/automations/s1/runs/r": AreaAutomations,
		"https://p.example.com/portal/applications/app1":     AreaAutomations,
		"https://p.example.com/portal/resources/r1":          AreaResources,
		"https://p.example.com/portal/apis":                  AreaAPIs,
		"https://p.example.com/portal/scratch-tables":        AreaScratchTables,
		"https://p.example.com/portal/sites/s1":              AreaSites,
		"https://p.example.com/portal/prompts/p1":            AreaPrompts,
		"https://p.example.com/portal/knowledge/pages/k1":    PageKnowledge,
		"https://p.example.com/portal/knowledge#review":      PageAdmin,
		"https://p.example.com/portal/admin/storage":         PageAdmin,
		"https://p.example.com/portal/admin":                 PageAdmin,
		"/portal/feedback#thread-th1":                        AreaFeedback,
		"/portal/projects/prj_1/discussions/th1":             AreaFeedback,
		"/portal/projects/prj_1/discussions":                 AreaFeedback,
		"/portal/projects/prj_1/work/WEB-12":                 "",
		"/portal/projects/prj_1":                             "",
		"/portal":                                            "",
		"/portalx/admin":                                     "",
		"https://elsewhere.example.com/page":                 "",
		"%zz":                                                PageAdmin,
	} {
		assert.Equal(t, want, PageArea(link), link)
	}
}

func TestPageOpens(t *testing.T) {
	off := false
	none := persona.PortalAccess{
		Assets: persona.PortalShared, Resources: persona.PortalNone, Knowledge: persona.PortalNone, Catalog: persona.PortalNone,
		APIs: persona.PortalNone, ScratchTables: persona.PortalNone,
		Feedback: &off, Prompts: &off, Automations: &off, Sites: &off, Search: &off, Memory: &off,
	}
	full := persona.FullPortalAccess()
	links := []string{
		"/portal/resources/r1", "/portal/apis", "/portal/scratch-tables", "/portal/automations", "/portal/sites",
		"/portal/prompts", "/portal/feedback#thread-t", "/portal/projects/p/discussions/t", "/portal/knowledge/pages/k", "/portal/admin/x",
	}
	for _, link := range links {
		assert.False(t, PageOpens(none, false, link), "no areas: %s", link)
		assert.True(t, PageOpens(none, true, link), "an administrator: %s", link)
	}
	for _, link := range links[:len(links)-1] {
		assert.True(t, PageOpens(full, false, link), "every area: %s", link)
	}
	assert.False(t, PageOpens(full, false, "/portal/admin/x"))
	for _, link := range []string{"/portal/assets/a", "/portal/feedback", "/portal/approvals/apr_1"} {
		assert.True(t, PageOpens(none, false, link), link)
	}
	memoryOnly := none
	on := true
	memoryOnly.Memory = &on
	assert.True(t, PageOpens(memoryOnly, false, "/portal/knowledge"), "any of the four opens Knowledge")
	assert.False(t, PageOpens(persona.PortalAccess{}, false, "/portal/resources"), "an unset level reaches nothing")
}
