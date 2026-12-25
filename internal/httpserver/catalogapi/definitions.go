package catalogapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcuration"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// usesLimit bounds the datasets and columns listed under one definition.
const usesLimit = 100

// childLimit bounds the glossary entries listed under one node.
const childLimit = 500

// DefinitionList is one page of definitions.
type DefinitionList struct {
	Results []catalog.DefinitionSummary `json:"results"`
}

// listDefinitions handles GET /api/v1/portal/catalog/definitions.
//
// @Summary      List catalog definitions
// @Description  Returns a page of glossary terms, glossary nodes, tags, domains and data products, ordered by name: of the kinds named (every kind when none is), under one glossary node, or at the root of the glossary, matching q in the name, the slug or the description. Each glossary node says how many entries sit directly under it.
// @Tags         Data Catalog
// @Produce      json
// @Param        kind    query  string  false  "Definition kind; repeatable"
// @Param        parent  query  string  false  "Glossary node reference whose entries are listed"
// @Param        roots   query  bool    false  "Only the entries under no glossary node"
// @Param        q       query  string  false  "Text to match"
// @Param        limit   query  int     false  "Page size (default 50, at most 200)"
// @Param        offset  query  int     false  "Page offset"
// @Success      200  {object}  DefinitionList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definitions [get]
func (h *Handler) listDefinitions(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.reader(w, r); !ok {
		return
	}
	q := r.URL.Query()
	query := catalog.DefinitionQuery{
		Parent: q.Get("parent"),
		Roots:  q.Get("roots") == "true",
		Text:   q.Get("q"),
		Limit:  pageLimit(q.Get("limit")),
		Offset: max(atoi(q.Get("offset")), 0),
	}
	for _, k := range q["kind"] {
		query.Kinds = append(query.Kinds, catalog.Kind(k))
	}
	results, err := h.deps.Store.ListDefinitions(r.Context(), query)
	if err != nil {
		writeStoreError(w, err, "glossary node")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, DefinitionList{Results: results})
}

// DefinitionView is a definition as its page shows it: the definition, the
// glossary entries under a node, the datasets and columns that carry a term,
// tag or domain the caller's persona reaches, and whether the caller may edit
// it.
type DefinitionView struct {
	*catalog.Definition
	Children []catalog.DefinitionSummary `json:"children"`
	Uses     []catalog.Use               `json:"uses"`
	// UsesWithheld counts the carriers on connections the persona does not
	// reach.
	UsesWithheld int `json:"uses_withheld"`
	// MoreUses is set when more datasets and columns carry the definition than
	// the page lists.
	MoreUses bool `json:"more_uses"`
	Writable bool `json:"writable"`
	// Declared is false for a tag that is on tables and has no entry of its
	// own. Changing it makes one.
	Declared bool `json:"declared"`
	// Versions are the versions of the name, the parent and each aspect
	// somebody wrote. A save sends back the one it began from.
	Versions map[string]catalogcuration.Version `json:"versions"`
	// SameName are the others of the same name, a term's in its own group and in
	// other ones, and Near are
	// definitions written almost like this one, the most used first.
	SameName []catalogcuration.Like `json:"same_name"`
	Near     []catalogcuration.Like `json:"near"`
	// TwiceAfterDelete are, of a group, the names that would be there twice
	// after deleting it, since what is in it moves into the group around it.
	TwiceAfterDelete []string `json:"twice_after_delete,omitempty" example:"Return"`
	// RenamedUnseen is, of a tag, on how many tables and columns that the
	// caller does not reach a rename changes it too.
	RenamedUnseen int `json:"renamed_unseen,omitempty" example:"3"`
}

// describeDefinition adds the versions and what is called alike.
func (h *Handler) describeDefinition(ctx context.Context, c *caller, view *DefinitionView) error {
	view.Declared = view.ID != ""
	if h.deps.Curation == nil {
		return nil
	}
	versions, err := h.deps.Curation.Versions(ctx, view.Reference, false)
	if err != nil {
		return err
	}
	view.Versions = versions[view.Reference]
	switch view.Kind {
	case catalog.KindGlossaryNode:
		view.TwiceAfterDelete, err = h.deps.Curation.TwiceWithout(ctx, view.ID)
	case catalog.KindTag:
		view.RenamedUnseen, err = h.deps.Curation.Beyond(ctx, view.Name, h.reach(c))
	}
	if err != nil {
		return err
	}
	view.SameName, view.Near, err = h.deps.Curation.Alike(ctx, view.Kind, view.Name, view.Reference, h.reach(c))
	return err
}

// getDefinition handles GET /api/v1/portal/catalog/definition.
//
// @Summary      Get a catalog definition
// @Description  Returns a glossary term, glossary node, tag, domain or data product by reference (its key may be the id or the slug), the entries under a glossary node, and up to 100 datasets and columns carrying a term, tag or domain, without those on connections the caller's persona does not reach, which are counted instead; more_uses says more carry it than are listed. Of a group, twice_after_delete has the names that would be there twice after deleting it. Of a tag, renamed_unseen says on how many tables and columns that the caller does not reach a rename changes it too: a tag is one thing for all of them.
// @Tags         Data Catalog
// @Produce      json
// @Param        ref  query  string  true  "Definition reference, e.g. mcp:glossary_term:revenue"
// @Success      200  {object}  DefinitionView
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definition [get]
func (h *Handler) getDefinition(w http.ResponseWriter, r *http.Request) {
	c, ok := h.reader(w, r)
	if !ok {
		return
	}
	ref, ok := parseRef(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	def, err := h.definition(ctx, c, ref)
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	view := DefinitionView{Definition: def, Children: []catalog.DefinitionSummary{}, Uses: []catalog.Use{}, Writable: c.canWrite()}
	if def.Kind == catalog.KindGlossaryNode {
		if view.Children, err = h.deps.Store.ListDefinitions(ctx, catalog.DefinitionQuery{Parent: def.Reference, Limit: childLimit}); err != nil {
			writeStoreError(w, err, "glossary node")
			return
		}
	}
	uses, err := h.deps.Store.Uses(ctx, ref, usesLimit+1)
	if err == nil || errors.Is(err, catalog.ErrNotFound) { // a tag without an entry: the uses list has them
		err = h.describeDefinition(ctx, c, &view)
	}
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	view.usedIn(c, uses)
	httpjson.WriteJSON(w, http.StatusOK, view)
}

// usedIn puts the first uses into the view, and counts those the caller does
// not reach.
func (v *DefinitionView) usedIn(c *caller, uses []catalog.Use) {
	if len(uses) > usesLimit {
		uses, v.MoreUses = uses[:usesLimit], true
	}
	for _, u := range uses {
		if c.reaches(u.Dataset) {
			v.Uses = append(v.Uses, u)
		} else {
			v.UsesWithheld++
		}
	}
}

// DefinitionCreate is a definition to create.
type DefinitionCreate struct {
	Kind catalog.Kind `json:"kind"`
	Name string       `json:"name"`
	// Parent is the glossary node a term or node is placed under.
	Parent      string `json:"parent,omitempty"`
	Description string `json:"description,omitempty"`
}

// createDefinition handles POST /api/v1/portal/catalog/definitions.
//
// @Summary      Create a catalog definition
// @Description  Creates a glossary term, glossary node, tag, domain or data product, with its description when one is given. A term or node may be placed under a glossary node. A name that another definition of the kind has is refused with 409; two terms may have one name in two groups. Takes the apply_knowledge tool on the caller's persona.
// @Tags         Data Catalog
// @Accept       json
// @Produce      json
// @Param        body  body      DefinitionCreate  true  "The definition"
// @Success      201   {object}  catalog.Definition
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definitions [post]
func (h *Handler) createDefinition(w http.ResponseWriter, r *http.Request) {
	c, ok := h.writer(w, r)
	if !ok {
		return
	}
	var in DefinitionCreate
	if !decodeBody(w, r, &in) {
		return
	}
	ctx := r.Context()
	def, err := h.deps.Curation.Create(ctx, catalogcuration.Create{
		Kind: in.Kind, Name: in.Name, Parent: in.Parent, Description: strings.TrimSpace(in.Description), By: c.user.Email,
	})
	h.audit(ctx, c, "create_definition", map[string]any{"kind": string(in.Kind), "name": in.Name}, err)
	if err != nil {
		writeStoreError(w, err, "glossary node")
		return
	}
	httpjson.WriteJSON(w, http.StatusCreated, def)
}

// deleteDefinition handles DELETE /api/v1/portal/catalog/definition.
//
// @Summary      Delete a catalog definition
// @Description  Deletes a glossary term, glossary node, tag, domain or data product. With take_off it is first taken off every table and column that has it, what is in a group moves up into the group around it, and the answer has an undo id; a definition that is also on tables the caller's persona does not reach is refused with 409, and an administrator can delete it. Without take_off a glossary node with entries under it, and a term, tag or domain a dataset or column carries, is refused with 409 naming what still uses it. Takes the apply_knowledge tool on the caller's persona.
// @Tags         Data Catalog
// @Param        ref       query  string  true   "Definition reference"
// @Param        take_off  query  bool    false  "Also take it off where it is used"
// @Success      200  {object}  Deleted  "With take_off"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definition [delete]
func (h *Handler) deleteDefinition(w http.ResponseWriter, r *http.Request) {
	c, ok := h.writer(w, r)
	if !ok {
		return
	}
	ref, ok := parseRef(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("take_off") == "true" {
		h.deleteEverywhere(w, r, c, ref)
		return
	}
	err := h.deps.Store.DeleteDefinition(r.Context(), ref)
	h.audit(r.Context(), c, "delete_definition", map[string]any{keyReference: ref.String()}, err)
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
