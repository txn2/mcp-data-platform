package pages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

var errTooManyRefs = fmt.Errorf("a page can be given at most %d references", maxRefs)

// cited reads references a page may hold.
func cited(urns []string) ([]knowledgepage.EntityRef, error) {
	if len(urns) > maxRefs {
		return nil, errTooManyRefs
	}
	out := make([]knowledgepage.EntityRef, 0, len(urns))
	for _, urn := range urns {
		ref, err := knowledgepage.ParseCitableRef(urn)
		if err != nil {
			return nil, fmt.Errorf("invalid reference: %w", err)
		}
		out = append(out, ref)
	}
	return out, nil
}

// byURN is what a page refers to, and the ids of the references that were given
// by hand.
func byURN(have []knowledgepage.EntityRef) (held map[string]bool, manual map[string]string) {
	held, manual = map[string]bool{}, map[string]string{}
	for i := range have {
		held[have[i].URN()] = true
		if have[i].Source == knowledgepage.RefSourceManual {
			manual[have[i].URN()] = have[i].ID
		}
	}
	return held, manual
}

// changeRefs adds references to those a page was given by hand and removes
// others of them, and answers what of it was a change.
func (s *Store) changeRefs(ctx context.Context, who Reader, id string, add, remove []knowledgepage.EntityRef) (refsChange, error) {
	done := refsChange{Add: []string{}, Remove: []string{}}
	if _, err := s.changeable(ctx, who, id, false); err != nil {
		return done, err
	}
	have, err := s.Pages.ListEntityRefs(ctx, id)
	if err != nil {
		return done, fmt.Errorf("reading the references of a page: %w", err)
	}
	held, manual := byURN(have)
	rows := []string{}
	for i := range remove {
		urn := remove[i].URN()
		if row, ok := manual[urn]; ok {
			rows, done.Remove = append(rows, row), append(done.Remove, urn)
			delete(manual, urn)
		}
	}
	added := []knowledgepage.EntityRef{}
	for _, ref := range add {
		if urn := ref.URN(); !held[urn] {
			ref.Source, ref.CreatedBy = knowledgepage.RefSourceManual, who.Email
			held[urn], added, done.Add = true, append(added, ref), append(done.Add, urn)
		}
	}
	if len(manual)+len(added) > maxRefs {
		return done, errTooManyRefs
	}
	if err := s.Pages.AddEntityRefs(ctx, id, added); err != nil {
		return done, err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM knowledge_page_entity_refs WHERE page_id = $1 AND id = ANY($2)`, id, pq.Array(rows)); err != nil {
		return done, fmt.Errorf("removing references of a page: %w", err)
	}
	return done, nil
}

type refsChange struct {
	// Add and Remove are references such as mcp:asset:ast_1.
	Add    []string `json:"add" example:"mcp:asset:ast_1"`
	Remove []string `json:"remove"`
}

// changeRefs handles POST /api/v1/portal/knowledge-pages/{id}/refs.
//
// @Summary      Add and remove references of a page
// @Description  Adds references to the ones a page was given by hand, and removes some of those, and leaves the others as they are: two people adding one at the same time both keep theirs (#3337). A reference that the text or an applied insight made stays. A page takes at most 100 by hand. The answer names what was added and removed: the opposite call with those takes it back.
// @Tags         Knowledge
// @Accept       json
// @Produce      json
// @Param        id    path  string      true  "Page id"
// @Param        body  body  refsChange  true  "References to add and to remove"
// @Success      200   {object}  refsChange
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      422  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/knowledge-pages/{id}/refs [post]
func (a *api) changeRefs(w http.ResponseWriter, r *http.Request) {
	who, ok := a.writer(w, r)
	if !ok {
		return
	}
	var in refsChange
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRefsBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the request must be JSON with add and remove")
		return
	}
	add, err := cited(in.Add)
	remove, errRemove := cited(in.Remove)
	if err = errors.Join(err, errRemove); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	done, err := a.Store.changeRefs(r.Context(), who, r.PathValue(idParam), add, remove)
	if err != nil {
		refuse(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, done)
}
