package toolsapi

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/toolhide"
	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/toollist"
)

const maxBulkBody = 256 << 10

// The actions of the bulk route.
const (
	actionHide = "hide"
	actionShow = "show"
)

// bulk handles POST /api/v1/admin/tools/bulk.
//
// @Summary      Hide tools from assistants, or show them again
// @Description  action hide or show for up to 500 tools at once, which is one entry of the Change Log. A tool that a rule or the configuration file hides cannot be shown here and is skipped with the reason. The opposite action on the ids in applied takes the change back.
// @Tags         Tools
// @Accept       json
// @Produce      json
// @Param        body  body  bulkroute.Request  true  "The tools"
// @Success      200  {object}  bulkroute.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail  "The configuration file decides"
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tools/bulk [post]
func (c *Config) bulk(w http.ResponseWriter, r *http.Request) {
	var in bulkroute.Request
	if err := httpjson.DecodeBody(w, r, &in, maxBulkBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.IDs = named(in.IDs)
	if why := refusedBulk(in); why != "" {
		httpjson.WriteError(w, http.StatusBadRequest, why)
		return
	}
	all, err := toollist.List(r.Context(), c.Server)
	if err != nil {
		listanswer.Failed(w, r, "the tools", err)
		return
	}
	here := make([]string, 0, len(all))
	for _, t := range all {
		here = append(here, t.Name)
	}
	known := slices.DeleteFunc(slices.Clone(in.IDs), func(id string) bool { return !slices.Contains(here, id) })
	done, err := c.Hidden.Change(r.Context(), c.Admin(r), in.Action == actionHide, known)
	if errors.Is(err, toolhide.ErrReadOnly) {
		httpjson.WriteError(w, http.StatusConflict, "This is set in the configuration file of the server.")
		return
	}
	if err != nil {
		listanswer.Failed(w, r, "the hidden tools", err)
		return
	}
	configlog.SetHeader(w, done.Version)
	out := bulkroute.Result{Action: in.Action, Requested: len(in.IDs), Applied: done.Applied, Skipped: []bulkroute.Skipped{}}
	for _, id := range in.IDs {
		if !slices.Contains(known, id) {
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: "This tool was not found."})
		} else if why := done.Skipped[id]; why != "" {
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: why})
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func refusedBulk(in bulkroute.Request) string {
	switch {
	case in.Action != actionHide && in.Action != actionShow:
		return "The action must be hide or show."
	case len(in.IDs) == 0:
		return "Choose at least one tool."
	case len(in.IDs) > bulkroute.MaxItems:
		return "Choose up to 500 tools."
	default:
		return ""
	}
}

func named(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// HiddenRule is one entry of the hidden tools.
type HiddenRule struct {
	// Rule is the name of a tool, or a rule with * such as crm__delete_*.
	Rule string `json:"rule" example:"crm__delete_*"`
	// IsName is whether it is the name of one tool.
	IsName bool `json:"is_name"`
	// Tools are the tools it hides now, none for one whose tool is gone.
	Tools []Named `json:"tools"`
}

// Named is a tool by its two names.
type Named struct {
	Name  string `json:"name" example:"crm__delete_note"`
	Title string `json:"title" example:"Delete a note"`
}

// HiddenList is what decides which tools assistants are told of.
type HiddenList struct {
	Rules []HiddenRule `json:"rules"`
	// Only is the configuration file's list of the tools that are shown, empty
	// when it has none.
	Only     []string `json:"only"`
	ReadOnly bool     `json:"read_only"`
	// Version goes in If-Match with PUT /admin/config/entries/tools.deny.
	Version   string     `json:"version,omitempty" example:"412"`
	ChangedBy string     `json:"changed_by,omitempty" example:"dana@example.com"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
}

// hidden handles GET /api/v1/admin/tools/hidden.
//
// @Summary      Get what hides tools from assistants
// @Description  Every name and rule of the hidden tools with the tools it hides now, the configuration file's list of shown tools, and the version to save a new list with: PUT /admin/config/entries/tools.deny takes a JSON list of names and rules as text.
// @Tags         Tools
// @Produce      json
// @Success      200  {object}  HiddenList
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/tools/hidden [get]
func (c *Config) hidden(w http.ResponseWriter, r *http.Request) {
	all, err := toollist.List(r.Context(), c.Server)
	if err != nil {
		listanswer.Failed(w, r, "the tools", err)
		return
	}
	last, known, err := c.Hidden.Last(r.Context())
	if err != nil {
		listanswer.Failed(w, r, "the hidden tools", err)
		return
	}
	rules := c.Hidden.Rules(r.Context())
	out := HiddenList{Rules: []HiddenRule{}, Only: append([]string{}, rules.Show...), ReadOnly: c.Hidden.ReadOnly()}
	for _, rule := range rules.Hide {
		one := HiddenRule{Rule: rule, IsName: !strings.ContainsAny(rule, `*?[\`), Tools: []Named{}}
		for _, t := range all {
			if toolhide.Fits(rule, t.Name) {
				one.Tools = append(one.Tools, Named{Name: t.Name, Title: toollist.Title(t)})
			}
		}
		out.Rules = append(out.Rules, one)
	}
	if known {
		out.Version, out.ChangedBy = last.Version, last.ChangedBy
		if !last.ChangedAt.IsZero() {
			out.ChangedAt = &last.ChangedAt
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
