package projecthttp

import (
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
)

// maxAcross is the most work items one request changes across projects: a page
// of the list.
const maxAcross = 200

// ItemPatch is one work item and what to change of it.
type ItemPatch struct {
	// Ref is the item's id, or its reference when one project has it.
	Ref string `json:"ref" example:"kp_9a10..." validate:"required"`
	WorkPatch
}

// ItemPatches is the body of POST /api/v1/portal/work/bulk.
type ItemPatches struct {
	// Items is up to 200 work items, of any projects.
	Items []ItemPatch `json:"items"`
}

// ItemsChanged is what changing several work items came to.
type ItemsChanged struct {
	// Items is the ones changed, as they now read, without their text.
	Items []workitem.Item `json:"items"`
	// Refused is the ones left as they were, each with why.
	Refused []RefusedItem `json:"refused"`
}

// changeAcross handles POST /api/v1/portal/work/bulk.
//
// @Summary      Change work items of several projects
// @Description  Changes up to 200 work items, of any projects the caller opens, each with its own change: the fields of PATCH .../work/{ref} that a work item has (#3709). Each is allowed or refused by the caller's role in its own project, as its own route does: one refused is left as it was and listed in refused with why, and the others are changed. One in a project the caller does not open answers as one that does not exist. An item sent with a base_version that is no longer current is refused, so sending the values it had with the version this answered takes a change back.
// @Tags         Projects
// @Accept       json
// @Produce      json
// @Param        body  body  ItemPatches  true  "The work items and their changes"
// @Success      200  {object}  ItemsChanged
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/work/bulk [post]
func (a *API) changeAcross(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.actor(w, r)
	var in ItemPatches
	if !ok || !Decode(w, r, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > maxAcross {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("items names from 1 to %d work items", maxAcross))
		return
	}
	who, err := a.Work.Writing(r.Context(), actor)
	if err != nil {
		failWork(w, r, err)
		return
	}
	out := ItemsChanged{Items: []workitem.Item{}, Refused: []RefusedItem{}}
	for _, c := range in.Items {
		it, err := who.UpdateItem(r.Context(), c.Ref, "", c.itemChange())
		if err != nil {
			out.Refused = append(out.Refused, RefusedItem{Ref: c.Ref, Reason: reasonOf(err)})
			continue
		}
		it.Text = ""
		out.Items = append(out.Items, *it)
	}
	answerWork(w, r, http.StatusOK, out, nil)
}

// itemChange is what a patch changes of a work item.
func (p *WorkPatch) itemChange() workitem.ItemChange {
	return workitem.ItemChange{
		Title: p.Title, Text: p.Text, BaseVersion: p.BaseVersion, State: p.State, BlockedReason: p.BlockedReason,
		BlockedBy: p.BlockedBy, Outcome: p.Outcome, Assignee: p.Assignee, Start: p.Start, Due: p.Due, Epic: p.Epic,
		Rank: p.Rank, Before: p.Before, After: p.After, Attributes: p.Attributes,
	}
}
