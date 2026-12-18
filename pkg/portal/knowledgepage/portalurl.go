package knowledgepage

import (
	"net/url"
	"strings"
)

// The portal's routes for a project and a knowledge page (#3143): "/portal"
// is the portal app's base path (ui/vite.config.ts) and the rest is the
// route its own router matches (ui/src/components/layout/AppShell.tsx,
// ui/src/pages/projects/ProjectPage.tsx).
const (
	projectRoute = "/portal/projects/"
	pageRoute    = "/portal/knowledge/pages/"
)

// ProjectPortalURL is the full address of a project's page on a portal
// served at base, or "" when there is no base or no project.
func ProjectPortalURL(base, projectID string) string {
	base = strings.TrimRight(base, "/")
	if base == "" || projectID == "" {
		return ""
	}
	return base + projectRoute + url.PathEscape(projectID)
}

// PagePortalURL is the full address a person reads a knowledge page at: a
// page a project owns opens inside its project, on the Knowledge tab, and any
// other page on its own knowledge page. "" when there is no base or no page.
func PagePortalURL(base, projectID, pageID string) string {
	base = strings.TrimRight(base, "/")
	if base == "" || pageID == "" {
		return ""
	}
	if projectID != "" {
		return ProjectPortalURL(base, projectID) + "/knowledge/" + url.PathEscape(pageID)
	}
	return base + pageRoute + url.PathEscape(pageID)
}
