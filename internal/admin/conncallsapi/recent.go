package conncallsapi

import (
	"cmp"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/internal/conncalls"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
)

// Recent is one call that was made. What was sent with it is in the event of
// the same id.
type Recent struct {
	ID        string    `json:"id" example:"evt_7f3a9c21"`
	At        time.Time `json:"at"`
	Person    string    `json:"person" example:"dana@example.com"`
	Persona   string    `json:"persona,omitempty" example:"analyst"`
	Tool      string    `json:"tool" example:"api_invoke_endpoint"`
	Operation string    `json:"operation" example:"createRefund"`
	// Line says shortly what it was: the method and the path, or the start of
	// the statement.
	Line   string `json:"line,omitempty" example:"POST /refunds"`
	Result string `json:"result" example:"worked" enums:"worked,failed,refused,waited"`
	// By is the automation that refused or held it.
	By string `json:"by,omitempty" example:"Check refunds"`
	// ValuesKept is false when the log does not have what was sent, or not all
	// of it.
	ValuesKept bool `json:"values_kept"`
}

// RecentList is a page of them.
type RecentList struct {
	Items []Recent `json:"items"`
	listquery.Counts
	Looked
}

const (
	resultWorked  = "worked"
	resultFailed  = "failed"
	resultRefused = "refused"
	resultWaited  = "waited"

	outcomeDeny = "deny"
	outcomeHold = "require_approval"

	// lineLength is in characters.
	lineLength = 200
)

var recentCalls = listquery.Memory[Recent]{
	Text:   func(c Recent) []string { return []string{c.Persona, c.Operation, c.Tool, c.Line} },
	Owners: func(c Recent) []listquery.Owner { return []listquery.Owner{{Address: c.Person}} },
	Filters: map[string]func(Recent) []string{
		"by":        func(c Recent) []string { return []string{c.Person} },
		"operation": func(c Recent) []string { return []string{c.Operation} },
		"tool":      func(c Recent) []string { return []string{c.Tool} },
		"result":    func(c Recent) []string { return []string{c.Result} },
	},
	Default: func(x, y Recent) int { return cmp.Or(y.At.Compare(x.At), cmp.Compare(x.ID, y.ID)) },
}

// recent handles GET /api/v1/admin/connections/{kind}/{name}/calls/recent.
//
// @Summary      List the calls made on a connection
// @Description  The calls of the last days, the newest first, to start a test from (#3464). q searches the person, the persona, the operation, the tool and the short line. What was sent is not in the list: read GET /admin/audit/events/{id}/page.
// @Tags         Connections
// @Produce      json
// @Param        kind         path   string    true   "Kind of the connection"
// @Param        name         path   string    true   "Name of the connection"
// @Param        days         query  int       false  "Days back, 7 without it, at most 90"
// @Param        q            query  string    false  "Search words"
// @Param        f.by         query  []string  false  "Who called"  collectionFormat(multi)
// @Param        f.operation  query  []string  false  "An operation"  collectionFormat(multi)
// @Param        f.tool       query  []string  false  "A tool"  collectionFormat(multi)
// @Param        f.result     query  []string  false  "worked, failed, refused or waited"  collectionFormat(multi)
// @Param        page         query  int       false  "Page, from 1"
// @Param        per_page     query  int       false  "Calls on a page, at most 200"
// @Success      200  {object}  RecentList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/calls/recent [get]
func (a *api) recent(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, recentCalls.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	days, err := daysOf(r, fitDays)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	connection, all := a.connection(r), []Recent{}
	out := RecentList{}
	out.Looked, err = a.each(r, days, func(ctx context.Context, c conncalls.Call) { all = append(all, a.recentOf(ctx, connection, c)) })
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out.Items, out.Counts = recentCalls.Of(all, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) recentOf(ctx context.Context, connection string, c conncalls.Call) Recent {
	out := Recent{ID: c.ID, At: c.At, Person: c.User, Persona: c.Persona, Tool: c.Tool, Operation: c.Tool, ValuesKept: c.Whole}
	out.Result, out.By = resultOf(c)
	if a.Shapes != nil {
		s := a.shape(ctx, connection, c)
		out.Operation, out.Line = cmp.Or(s.Operation, c.Tool), lineOf(s)
	}
	return out
}

func resultOf(c conncalls.Call) (result, by string) {
	switch {
	case c.Worked:
		return resultWorked, ""
	case c.Waited:
		return resultWaited, scriptWith(c, outcomeHold)
	}
	if by = scriptWith(c, outcomeDeny); by != "" {
		return resultRefused, by
	}
	return resultFailed, ""
}

func scriptWith(c conncalls.Call, outcome string) string {
	for _, r := range c.Runs {
		if r.Outcome == outcome {
			return r.Script
		}
	}
	return ""
}

// lineOf is what a call was about, short enough for a list.
func lineOf(c *callhandler.Call) string {
	line := strings.TrimSpace(c.Method + " " + c.Path)
	if line == "" {
		line = cmp.Or(c.SQL, cfgmap.String(c.Arguments, "query"))
	}
	runes := []rune(strings.Join(strings.Fields(line), " "))
	if len(runes) > lineLength {
		return string(runes[:lineLength]) + "…"
	}
	return string(runes)
}
