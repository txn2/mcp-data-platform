package branchhttp

import (
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
)

// List is a site's branches, newest first.
type List struct {
	Branches []site.BranchSummary `json:"branches"`
}

// Page is a page of a site's branches.
type Page struct {
	Items []site.BranchSummary `json:"items"`
	listquery.Counts
}

// StartBody is a new branch.
type StartBody struct {
	Name        string `json:"name" example:"marketing-2026"`
	Description string `json:"description"`
	From        string `json:"from" enums:"prod,dev,empty" example:"prod"`
}

// SiteCopyBody is a separate site made from a copy.
type SiteCopyBody struct {
	Name        string `json:"name" example:"spring-fair"`
	Description string `json:"description"`
	// From is prod unless it says otherwise, and dev when prod has no release.
	From string `json:"from" enums:"prod,dev" example:"prod"`
}

// RedirectsBody is a redirect for each missing page.
type RedirectsBody struct {
	Redirects []sitebranch.PageRedirect `json:"redirects"`
}

// LeftGoneBody is a missing page and whether it is left without a redirect.
type LeftGoneBody struct {
	Page     string `json:"page" example:"/blog/2025-launch/"`
	LeftGone bool   `json:"left_gone"`
}

// ReleaseBody is the branch's release to release, 0 for the one its dev
// serves.
type ReleaseBody struct {
	Release int    `json:"release" example:"18"`
	Note    string `json:"note"`
}

// CopyBody is the files to copy from the original into the branch: paths, or
// every file the branch did not change.
type CopyBody struct {
	Paths        []string `json:"paths" example:"pricing.html"`
	AllUnchanged bool     `json:"all_unchanged"`
	// Replace copies over a file the branch changed too.
	Replace bool `json:"replace"`
}
