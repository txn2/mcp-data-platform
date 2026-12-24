package sitecompare

import "github.com/txn2/mcp-data-platform/internal/site"

// End is a side as it was read.
type End struct {
	Site        string `json:"site" example:"harbor"`
	Environment string `json:"environment,omitempty" example:"dev"`
	Release     int    `json:"release" example:"12"`
}

// Counts is how many paths of the whole site are in each group.
type Counts struct {
	Different  int `json:"different" example:"3"`
	Added      int `json:"added" example:"1"`
	Removed    int `json:"removed" example:"0"`
	Whitespace int `json:"whitespace" example:"412"`
	Identical  int `json:"identical" example:"96"`
}

// Page is one path that is not the same.
type Page struct {
	Path   string `json:"path" example:"about/index.html"`
	Change string `json:"change" enums:"different,added,removed,whitespace" example:"different"`
	// Excerpt is the first differing lines of a different text file.
	Excerpt *Excerpt `json:"excerpt,omitempty"`
	// Note says why a different file has no lines.
	Note string `json:"note,omitempty"`
}

// Comparison is what one side serves and the other does not.
type Comparison struct {
	From   End    `json:"from"`
	To     End    `json:"to"`
	Counts Counts `json:"counts"`
	// Pages is one page of the paths asked for, Total how many there are.
	Pages []Page `json:"pages"`
	Total int    `json:"total" example:"4"`
	// NextOffset continues the list, 0 at its end.
	NextOffset       int             `json:"next_offset,omitempty" example:"25"`
	RedirectsAdded   []site.Redirect `json:"redirects_added"`
	RedirectsRemoved []site.Redirect `json:"redirects_removed"`
	// LeftOut says what was not compared, "" for nothing.
	LeftOut string `json:"left_out,omitempty"`
}

// PageDiff is one path's whole change.
type PageDiff struct {
	From   End    `json:"from"`
	To     End    `json:"to"`
	Path   string `json:"path" example:"about/index.html"`
	Change string `json:"change" enums:"identical,different,added,removed,whitespace" example:"different"`
	// Diff is a unified diff, "" for a file that is no text or is too large.
	Diff      string `json:"diff"`
	Truncated bool   `json:"truncated" example:"false"`
	Note      string `json:"note,omitempty"`
}
