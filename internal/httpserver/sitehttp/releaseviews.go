package sitehttp

import (
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
)

// ReleaseList is one page of a site's releases, how many match in all (#3091).
type ReleaseList struct {
	Releases []ReleaseView `json:"releases"`
	Total    int           `json:"total" example:"300"`
	Limit    int           `json:"limit" example:"20"`
	Offset   int           `json:"offset" example:"0"`
}

// ReleaseView is a release, the environments serving it, and what keeps it
// from the next sweep (#2602).
type ReleaseView struct {
	site.Release
	ServedIn []string `json:"served_in"`
	// KeptBy is the environments whose release limit keeps it, an
	// "application <name>" release pinning it, or "approval" for a pending
	// request; empty for a release the next sweep removes, or one it removed.
	KeptBy []string `json:"kept_by"`
}

// ReleaseDetail is one release with its files and redirect map. A file's bytes
// are never read back through the portal origin.
type ReleaseDetail struct {
	ReleaseView
	Files []site.File `json:"files"`
	// Deployments is every move that put the release into an environment or
	// took it out, newest first, in the environments the caller can open
	// (#2895).
	Deployments []site.Deployment `json:"deployments"`
	// Warnings are what the release's source holds or reads to no effect
	// (#2960). They name source files, so only someone who manages the site
	// is given any.
	Warnings []siterender.Warning `json:"warnings"`
}

// ApplicationAddresses is where an application answers.
type ApplicationAddresses struct {
	PageOrigin string   `json:"page_origin"`
	Domains    []string `json:"domains"`
	// PageOriginRouting is the Site routing script's status for the page
	// origin (#2659); absent when no script is chosen.
	PageOriginRouting *site.Routing `json:"page_origin_routing,omitempty"`
}

// DeploymentList is every move of a site's environments, newest first.
type DeploymentList struct {
	Deployments []site.Deployment `json:"deployments"`
}
