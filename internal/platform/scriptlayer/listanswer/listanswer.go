// Package listanswer is the answer manage_script list gives (#3127): each
// script as one row, without its description when brief, and the total a
// list cut by its limit adds so a caller knows the list is not the whole.
package listanswer

import (
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// MaxRows is the store's own cap on one listing (scriptstore's
// defaultListLimit), the size a list is cut at when no smaller limit is asked.
const MaxRows = 200

// Cap is the most rows the store returns for a list's limit: the limit asked
// for, or MaxRows when none or one past it is asked.
func Cap(limit int) int {
	if limit <= 0 || limit > MaxRows {
		return MaxRows
	}
	return limit
}

// Row is one script as list answers it. brief leaves out the description and
// library, so the answer grows with the number of scripts and not with what
// each describes. id is what a list of runs names each run's script by
// (#3226). Tags are [] for a script with none.
func Row(sc *script.Script, brief bool) map[string]any {
	tags := sc.Tags
	if tags == nil {
		tags = []string{}
	}
	row := map[string]any{
		"id": sc.ID, "name": sc.Name, "display_name": sc.DisplayName, "owner_email": sc.OwnerEmail,
		"status": sc.Status, "version": sc.Version, "category": sc.Category, "tags": tags,
	}
	if !brief {
		row["description"] = sc.Description
		row["library"] = sc.Library
	}
	return row
}

// AddTotal adds to out what a list the limit cut says: how many matched,
// that it was cut, and how to narrow it. A total no larger than what was
// shown cut nothing and adds nothing.
func AddTotal(out map[string]any, shown, total int) {
	if total <= shown {
		return
	}
	out["total"] = total
	out["truncated"] = true
	out["message"] = fmt.Sprintf("%d of %d matching scripts are listed. Narrow the list with owner_email, search, category or tags.", shown, total)
}
