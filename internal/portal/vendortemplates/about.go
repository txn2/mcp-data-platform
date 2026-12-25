package vendortemplates

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/stepwords"
)

// About is what a template does and with what, for its reader.
type About struct {
	// StepNames names each step in plain words, by its id.
	StepNames map[string]stepwords.Words `json:"step_names"`
	// Systems are what the steps outside the vendor use, in the order the
	// steps come.
	Systems []System `json:"systems"`
	// Choices are the vendor's connections the reader can choose from.
	Choices []Choice `json:"choices"`
}

// System is one thing outside the vendor that steps use.
type System struct {
	Name        string   `json:"name" example:"warehouse"`
	Description string   `json:"description,omitempty" example:"Sales and stock of all stores."`
	Steps       []string `json:"steps"`
	// CannotUse is that the reader has no connection of the name, so a copy
	// stops at these steps.
	CannotUse bool `json:"cannot_use,omitempty"`
}

// Choice is one connection a copy can use.
type Choice struct {
	Name        string `json:"name" example:"vectorline-prod"`
	Description string `json:"description,omitempty" example:"The customers of all stores."`
}

const messages = "Messages"

// about reads what the page says beside the drawing.
func (h *handler) about(ctx context.Context, c Caller, flow scriptflow.Graph, conns []string) About {
	var usable []connreach.Connection
	if h.cfg.Usable != nil {
		usable = h.cfg.Usable(ctx, c.Roles)
	}
	described := map[string]string{}
	for _, u := range usable {
		described[u.Name] = u.Description
	}
	out := About{StepNames: stepwords.Of(flow), Systems: []System{}, Choices: make([]Choice, len(conns))}
	for i, name := range conns {
		out.Choices[i] = Choice{Name: name, Description: described[name]}
	}
	outside, at := Outside(flow, conns), map[string]int{}
	for i := range flow.Nodes {
		n := &flow.Nodes[i]
		if !slices.Contains(outside, n.ID) {
			continue
		}
		words := out.StepNames[n.ID]
		name := words.On
		if n.Kind == scriptflow.KindNotify || n.Kind == scriptflow.KindPublish {
			name = messages
		}
		where, known := at[name]
		if !known {
			description, can := described[words.Connection]
			where, at[name] = len(out.Systems), len(out.Systems)
			out.Systems = append(out.Systems, System{Name: name, Description: description, CannotUse: words.Connection != "" && !can})
		}
		out.Systems[where].Steps = append(out.Systems[where].Steps, n.ID)
	}
	return out
}

// named checks the name people read and fills in the name in code when it is
// left out, writing any refusal.
func (h *handler) named(w http.ResponseWriter, r *http.Request, c Caller, req *UseRequest) bool {
	req.Name, req.DisplayName = strings.TrimSpace(req.Name), strings.TrimSpace(req.DisplayName)
	if req.DisplayName == "" || h.cfg.CodeName == nil {
		return true
	}
	code, refusal, err := h.cfg.CodeName(r.Context(), c.Email, req.DisplayName)
	switch {
	case err != nil:
		h.fail(r.Context(), w, err)
	case refusal != "":
		httpjson.WriteError(w, http.StatusUnprocessableEntity, refusal)
	default:
		if req.Name == "" {
			req.Name = code
		}
		return true
	}
	return false
}
