package scriptdraft

import "github.com/txn2/mcp-data-platform/internal/platform/scriptrun"

// WriteCount is one kind of persisting call a draft made and how many times
// it made it (#3198).
type WriteCount struct {
	// Tool is the tool the script called.
	Tool string `json:"tool" example:"manage_resource"`
	// Call names the call the write barrier decided on: the tool, and the
	// action or method that made it a write where the tool has one.
	Call  string `json:"call" example:"manage_resource action=create"`
	Count int    `json:"count" example:"50"`
}

// Writes is what the draft's writes report: one entry for each distinct tool
// and call, in the order first made ([] for none), and how many writes the
// draft made in all. A loop that files 400 images is one entry counting 400
// rather than 400 entries that read the same.
func (o *Outcome) Writes() (grouped []WriteCount, total int) {
	grouped = []WriteCount{}
	if o == nil || o.Result == nil {
		return grouped, 0
	}
	at := map[scriptrun.WriteRecord]int{}
	for _, w := range o.Result.Writes {
		i, seen := at[w]
		if !seen {
			i = len(grouped)
			at[w] = i
			grouped = append(grouped, WriteCount{Tool: w.Tool, Call: w.Call})
		}
		grouped[i].Count++
	}
	return grouped, len(o.Result.Writes)
}
