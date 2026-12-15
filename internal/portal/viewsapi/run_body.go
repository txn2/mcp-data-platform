package viewsapi

import (
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
)

// RunResponse is one page of a view run for the caller: the same rows and
// row descriptions the asset listing returns, and the counts per status and
// per tag a board's columns read, all over what the caller can open.
type RunResponse struct {
	View   views.View               `json:"view"`
	Data   []portaldomain.Asset     `json:"data"`
	Total  int                      `json:"total" example:"42"`
	Limit  int                      `json:"limit" example:"50"`
	Offset int                      `json:"offset" example:"0"`
	Groups portaldomain.AssetGroups `json:"groups"`
	// ShareSummaries describe the rows the caller owns.
	ShareSummaries map[string]portaldomain.ShareSummary `json:"share_summaries,omitempty"`
	// Permissions is the caller's permission on each row they do not own.
	Permissions map[string]portaldomain.SharePermission `json:"permissions,omitempty"`
	// Starred is the ids of this page's rows the caller starred (#3073).
	Starred []string `json:"starred"`
}
