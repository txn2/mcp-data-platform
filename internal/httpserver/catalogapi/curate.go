package catalogapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcuration"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// definitionKinds are the kinds the definition lists and creations take.
var definitionKinds = []catalog.Kind{
	catalog.KindGlossaryTerm, catalog.KindGlossaryNode, catalog.KindTag, catalog.KindDomain, catalog.KindDataProduct,
}

// ItemList is one page of definitions.
type ItemList struct {
	Items []*catalogcuration.Item `json:"items"`
	listquery.Counts
	Writable bool `json:"writable"`
}

// listItems handles GET /api/v1/portal/catalog/definitions/list.
//
// @Summary      List glossary entries, tags, domains or data products
// @Description  Returns a page of the definitions of the kinds named, each with the groups it is in, on how many tables and columns it is that the caller's persona reaches, how many more there are out of reach (hidden, a number only), and who changed it last. A tag that is on tables and has no entry of its own is listed with declared false.
// @Tags         Data Catalog
// @Produce      json
// @Param        kind          query  string  true   "glossary_term, glossary_node, tag, domain or data_product; repeatable"
// @Param        q             query  string  false  "Words to find in the name and the description"
// @Param        f.kind        query  string  false  "One of the kinds asked for"
// @Param        f.group       query  string  false  "Reference of a group, for what is in it and in the groups inside it; empty for what is in none"
// @Param        f.parent      query  string  false  "Reference of a group, for what is directly in it; empty for the top"
// @Param        f.meaning     query  string  false  "written or nothing"
// @Param        f.used        query  string  false  "yes or no"
// @Param        f.changed_by  query  string  false  "Who changed it last; repeatable"
// @Param        f.changed     query  string  false  "When it was last changed: 24h, 7d, 30d or days"
// @Param        tz            query  string  false  "Time zone of the days"
// @Param        sort          query  string  false  "name, used, changed or children"
// @Param        page          query  int     false  "Page, from 1"
// @Param        per_page      query  int     false  "Page size (default 50, at most 200)"
// @Success      200  {object}  ItemList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definitions/list [get]
func (h *Handler) listItems(w http.ResponseWriter, r *http.Request) {
	c, ok := h.reader(w, r)
	if !ok {
		return
	}
	var kinds []catalog.Kind
	for _, k := range r.URL.Query()["kind"] {
		kinds = append(kinds, catalog.Kind(k))
	}
	if len(kinds) == 0 || slices.ContainsFunc(kinds, func(k catalog.Kind) bool { return !slices.Contains(definitionKinds, k) }) {
		httpjson.WriteError(w, http.StatusBadRequest, "kind is glossary_term, glossary_node, tag, domain or data_product")
		return
	}
	req, ok := listRequest(w, r, catalogcuration.DefinitionFields())
	if !ok {
		return
	}
	items, counts, err := h.deps.Curation.Definitions(r.Context(), kinds, h.reach(c), req)
	if err != nil {
		writeStoreError(w, err, "definitions")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, ItemList{Items: items, Counts: counts, Writable: c.canWrite()})
}

// NameAnswer says whether a definition can have a name.
type NameAnswer struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	// SameName are the definitions of the kind that have the name, a term's in
	// other groups among them.
	SameName []catalogcuration.Like `json:"same_name"`
	// Near are those written almost like it, which may be a typing mistake.
	Near []catalogcuration.Like `json:"near"`
}

// nameAvailable handles GET /api/v1/portal/catalog/definitions/name-available.
//
// @Summary      Check a definition's name
// @Description  Says whether a term, group, tag, domain or data product can have a name, by the rule that saving uses: a term or a group needs a name that is free in its group, the others one that is free among their kind, and with except a tag one that no table carries. Also names the definitions that would have the same name, each with its group, and up to three written almost like it.
// @Tags         Data Catalog
// @Produce      json
// @Param        kind    query  string  true   "Definition kind"
// @Param        name    query  string  true   "The name"
// @Param        parent  query  string  false  "Reference of the group it goes into"
// @Param        except  query  string  false  "Reference of the definition being renamed"
// @Success      200  {object}  NameAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definitions/name-available [get]
func (h *Handler) nameAvailable(w http.ResponseWriter, r *http.Request) {
	c, ok := h.reader(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind := catalog.Kind(q.Get("kind"))
	if !slices.Contains(definitionKinds, kind) {
		httpjson.WriteError(w, http.StatusBadRequest, "kind is glossary_term, glossary_node, tag, domain or data_product")
		return
	}
	ctx := r.Context()
	out := NameAnswer{Available: true}
	err := h.deps.Curation.NameFree(ctx, kind, q.Get("name"), q.Get("parent"), q.Get("except"))
	taken := &catalogcuration.TakenError{}
	switch {
	case errors.As(err, &taken), errors.Is(err, catalog.ErrInvalidDefinition):
		out.Available, out.Reason = false, sentence(err)
	case err != nil:
		writeStoreError(w, err, whatDefinition)
		return
	}
	if out.SameName, out.Near, err = h.deps.Curation.Alike(ctx, kind, q.Get("name"), q.Get("except"), h.reach(c)); err != nil {
		writeStoreError(w, err, "definitions")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// DefinitionEdit is a change of a definition. What is left out stays as it is.
type DefinitionEdit struct {
	Reference   string  `json:"reference"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	// Parent is the group a term or a group goes into, empty for none.
	Parent *string `json:"parent,omitempty"`
	// Versions are the versions the change began from, by name, parent and
	// description, as the definition's answer gives them. One that is left out
	// is not compared.
	Versions map[string]string `json:"versions,omitempty"`
}

// EditedDefinition is a definition after a change, under the reference it has
// now, with the versions the next change begins from.
type EditedDefinition struct {
	*catalog.Definition
	Versions map[string]catalogcuration.Version `json:"versions"`
}

// editDefinition handles PUT /api/v1/portal/catalog/definition.
//
// @Summary      Change a catalog definition
// @Description  Renames, moves and describes a term, group, tag, domain or data product, all of it or nothing. Tables and columns keep it when it is renamed, and links with the old name lead to it. A tag is one name for every table, so a rename also reaches those on connections the caller does not reach: renamed_unseen of the definition says how many. A name that is taken (for a tag also one that tables carry without a definition), a group that would go into itself, and a part somebody else changed since it was read (with who and when) are refused with 409.
// @Tags         Data Catalog
// @Accept       json
// @Produce      json
// @Param        body  body      DefinitionEdit  true  "What to change"
// @Success      200   {object}  EditedDefinition
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definition [put]
func (h *Handler) editDefinition(w http.ResponseWriter, r *http.Request) {
	c, ok := h.writer(w, r)
	if !ok {
		return
	}
	var in DefinitionEdit
	if !decodeBody(w, r, &in) {
		return
	}
	ref, ok := h.definitionRef(w, r, c, in.Reference)
	if !ok {
		return
	}
	ctx := r.Context()
	def, err := h.deps.Curation.Edit(ctx, catalogcuration.Edit{
		Ref: ref, Name: in.Name, Parent: in.Parent, Description: in.Description, Base: in.Versions, By: c.user.Email,
	})
	h.audit(ctx, c, "edit_definition", map[string]any{keyReference: ref.String()}, err)
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	versions, err := h.versionsOf(ctx, def.Reference)
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, EditedDefinition{Definition: def, Versions: versions})
}

// definitionRef reads the reference of a definition the caller may see. A tag
// that is only on tables out of reach is not found.
func (h *Handler) definitionRef(w http.ResponseWriter, r *http.Request, c *caller, reference string) (catalog.Ref, bool) {
	ref, err := catalog.ParseRef(reference)
	if err != nil || !slices.Contains(definitionKinds, ref.Kind) {
		httpjson.WriteError(w, http.StatusBadRequest, "reference is the one of a glossary entry, tag, domain or data product")
		return ref, false
	}
	if _, err := h.definition(r.Context(), c, ref); err != nil {
		writeStoreError(w, err, whatDefinition)
		return ref, false
	}
	return ref, true
}

// definition reads a definition, or a tag that is on tables the caller reaches
// and has no entry of its own.
func (h *Handler) definition(ctx context.Context, c *caller, ref catalog.Ref) (*catalog.Definition, error) {
	def, err := h.deps.Store.GetDefinition(ctx, ref)
	if errors.Is(err, catalog.ErrNotFound) && ref.Kind == catalog.KindTag && h.deps.Curation != nil {
		return h.deps.Curation.UndeclaredTag(ctx, ref.Key, h.reach(c))
	}
	return def, err
}

// listUses handles GET /api/v1/portal/catalog/definition/uses/list.
//
// @Summary      List where a definition is used
// @Description  Returns a page of the tables and columns that have a term, tag or domain, or the tables of a data product, on the connections the caller's persona reaches. hidden is how many more there are out of reach.
// @Tags         Data Catalog
// @Produce      json
// @Param        ref           query  string  true   "Definition reference"
// @Param        q             query  string  false  "Words to find in the table, the column, the path and the connection"
// @Param        f.kind        query  string  false  "dataset or column"
// @Param        f.connection  query  string  false  "Connection as kind/name; repeatable"
// @Param        sort          query  string  false  "name or where"
// @Param        page          query  int     false  "Page, from 1"
// @Param        per_page      query  int     false  "Page size (default 50, at most 200)"
// @Success      200  {object}  catalogcuration.UsesList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definition/uses/list [get]
func (h *Handler) listUses(w http.ResponseWriter, r *http.Request) {
	c, ok := h.reader(w, r)
	if !ok {
		return
	}
	ref, ok := h.definitionRef(w, r, c, r.URL.Query().Get("ref"))
	if !ok {
		return
	}
	req, ok := listRequest(w, r, catalogcuration.UsesFields())
	if !ok {
		return
	}
	out, err := h.deps.Curation.Uses(r.Context(), ref, h.reach(c), req)
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// UsesWrite puts a definition on tables and columns, or takes it off.
type UsesWrite struct {
	Reference string   `json:"reference"`
	Add       []string `json:"add,omitempty"`
	Remove    []string `json:"remove,omitempty"`
}

// UsesResult is what became of each table and column.
type UsesResult struct {
	Added   *catalogcuration.PutOn `json:"added,omitempty"`
	Removed *catalogcuration.PutOn `json:"removed,omitempty"`
	// Skipped were not changed: they are not there, or not for the caller.
	Skipped []SkippedUse `json:"skipped"`
}

// SkippedUse is a table or column that was left as it is, and why.
type SkippedUse struct {
	Reference string `json:"reference"`
	Reason    string `json:"reason"`
}

// writeUses handles POST /api/v1/portal/catalog/definition/uses.
//
// @Summary      Put a definition on tables, or take it off
// @Description  Puts a term or a tag on up to 50 tables and columns, moves tables into a domain or adds them to a data product, and takes it off others. A table is in one domain at most: the answer says which one it was in. The opposite call takes the change back; for moved tables it is an add to the domain they were in.
// @Tags         Data Catalog
// @Accept       json
// @Produce      json
// @Param        body  body      UsesWrite  true  "The definition and the tables"
// @Success      200   {object}  UsesResult
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definition/uses [post]
func (h *Handler) writeUses(w http.ResponseWriter, r *http.Request) {
	c, ok := h.writer(w, r)
	if !ok {
		return
	}
	var in UsesWrite
	if !decodeBody(w, r, &in) {
		return
	}
	if n := len(in.Add) + len(in.Remove); n == 0 || n > catalogcuration.MaxPutOn {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("select between 1 and %d tables or columns", catalogcuration.MaxPutOn))
		return
	}
	ref, ok := h.definitionRef(w, r, c, in.Reference)
	if !ok {
		return
	}
	ctx := r.Context()
	out := UsesResult{Skipped: []SkippedUse{}}
	put := func(refs []string, on bool) (*catalogcuration.PutOn, error) {
		return h.deps.Curation.Put(ctx, ref, refs, on, c.user.Email)
	}
	var err error
	if out.Removed, err = out.put(c, ref.Kind, in.Remove, false, put); err == nil {
		out.Added, err = out.put(c, ref.Kind, in.Add, true, put)
	}
	h.audit(ctx, c, "write_uses", map[string]any{keyReference: ref.String(), "add": in.Add, "remove": in.Remove}, err)
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// put writes the refs the caller reaches and names those that were skipped.
func (u *UsesResult) put(c *caller, kind catalog.Kind, refs []string, on bool, write func([]string, bool) (*catalogcuration.PutOn, error)) (got *catalogcuration.PutOn, err error) {
	if len(refs) > 0 {
		got, err = write(u.reached(c, kind, refs), on)
	}
	if err != nil || got == nil {
		return nil, err
	}
	for _, m := range got.Missing {
		u.skip(m, reasonNotThere)
	}
	return got, nil
}

const reasonNotThere = "It is not in the catalog or you do not have access to it."

func (u *UsesResult) skip(reference, reason string) {
	u.Skipped = append(u.Skipped, SkippedUse{Reference: reference, Reason: reason})
}

// reached keeps what the caller reaches and the definition can be put on. What
// is out of reach answers as if it were not there.
func (u *UsesResult) reached(c *caller, kind catalog.Kind, refs []string) []string {
	out := make([]string, 0, len(refs))
	for _, reference := range refs {
		ref, err := catalog.ParseRef(reference)
		switch {
		case err != nil || !c.reaches(ref.String()):
			u.skip(reference, reasonNotThere)
		case ref.Kind == catalog.KindColumn && (kind == catalog.KindDomain || kind == catalog.KindDataProduct):
			u.skip(reference, "This action applies to tables only.")
		default:
			out = append(out, ref.String())
		}
	}
	return out
}

// DefinitionHistory is what was changed of a definition, the newest first.
type DefinitionHistory struct {
	Changes []catalogcuration.Change `json:"changes"`
	// Names are the names of the groups and domains the changes refer to.
	Names map[string]string `json:"names"`
}

// definitionHistory handles GET /api/v1/portal/catalog/definition/history.
//
// @Summary      Get a definition's history
// @Description  Returns what was changed of a glossary entry, tag, domain or data product, up to 500 changes, the newest first: its name, its group, what it means, the tag that was put together with it, and the tables it was put on or taken off that the caller's persona reaches. A change with an id is taken back through put-back; one of where it is used by the opposite call to uses.
// @Tags         Data Catalog
// @Produce      json
// @Param        ref  query  string  true  "Definition reference"
// @Success      200  {object}  DefinitionHistory
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definition/history [get]
func (h *Handler) definitionHistory(w http.ResponseWriter, r *http.Request) {
	c, ok := h.reader(w, r)
	if !ok {
		return
	}
	ref, ok := h.definitionRef(w, r, c, r.URL.Query().Get("ref"))
	if !ok {
		return
	}
	changes, err := h.deps.Curation.History(r.Context(), ref, h.reach(c))
	if errors.Is(err, catalog.ErrNotFound) {
		changes, err = []catalogcuration.Change{}, nil // a tag without an entry has none
	}
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	var refs []string
	for _, ch := range changes {
		for _, raw := range []json.RawMessage{ch.Previous, ch.Value} {
			var reference string
			if ch.What == "parent" && json.Unmarshal(raw, &reference) == nil {
				refs = append(refs, reference)
			}
		}
		for _, p := range ch.Added {
			refs = append(refs, p.From)
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, DefinitionHistory{Changes: changes, Names: h.namesOf(r.Context(), refs)})
}

// MergeRequest names the tag that goes and the one that stays.
type MergeRequest struct {
	From string `json:"from" example:"mcp:tag:refund"`
	Into string `json:"into" example:"mcp:tag:returns"`
}

// mergeTags handles POST /api/v1/portal/catalog/definition/merge.
//
// @Summary      Put two tags together
// @Description  Puts the tag into on everything that has the tag from, and deletes from. Links with its name lead to the other one. A tag that is also on tables the caller's persona does not reach is refused with 409: an administrator can do it. put-back with change_id and everything true takes it all back.
// @Tags         Data Catalog
// @Accept       json
// @Produce      json
// @Param        body  body      MergeRequest  true  "The two tags"
// @Success      200   {object}  catalogcuration.Merged
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/definition/merge [post]
func (h *Handler) mergeTags(w http.ResponseWriter, r *http.Request) {
	c, ok := h.writer(w, r)
	if !ok {
		return
	}
	var in MergeRequest
	if !decodeBody(w, r, &in) {
		return
	}
	from, ok := h.definitionRef(w, r, c, in.From)
	if !ok {
		return
	}
	into, ok := h.definitionRef(w, r, c, in.Into)
	if !ok {
		return
	}
	out, err := h.deps.Curation.Merge(r.Context(), from, into, h.reach(c), c.user.Email)
	h.audit(r.Context(), c, "merge_tags", map[string]any{"from": from.String(), "into": into.String()}, err)
	if err != nil {
		writeStoreError(w, err, "tag")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// undoDelete is the kind of undo step that puts a definition back.
const undoDelete = "catalog-definition"

// Deleted answers a delete that can be undone.
type Deleted struct {
	Undo *undo.Ticket `json:"undo"`
}

// deleteEverywhere deletes a definition after taking it off what has it.
func (h *Handler) deleteEverywhere(w http.ResponseWriter, r *http.Request, c *caller, ref catalog.Ref) {
	if _, ok := h.definitionRef(w, r, c, ref.String()); !ok {
		return
	}
	var out Deleted
	ctx := r.Context()
	err := h.deps.Curation.Delete(ctx, ref, h.reach(c), c.user.Email, func(ctx context.Context, snap *catalogcuration.Snapshot) (err error) {
		out.Undo, err = h.deps.Curation.Keep(ctx, h.deps.Steps, undo.Step{Kind: undoDelete, Subject: snap.Reference, By: c.user.Email, Before: snap})
		return err
	})
	h.audit(ctx, c, "delete_definition", map[string]any{keyReference: ref.String(), "take_off": true}, err)
	if err != nil {
		writeStoreError(w, err, whatDefinition)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// mayRestoreDefinition lets who may curate the catalog now.
func (h *Handler) mayRestoreDefinition(ctx context.Context, _, _ string, _ json.RawMessage) error {
	if c := h.callerOf(portal.GetUser(ctx)); c == nil || !c.canWrite() {
		return undo.ErrNotAllowed
	}
	return nil
}

// restoreDefinition puts a deleted definition back.
func (h *Handler) restoreDefinition(ctx context.Context, by, reference string, before json.RawMessage) error {
	c := h.callerOf(portal.GetUser(ctx))
	if c == nil {
		return undo.ErrNotAllowed
	}
	var snap catalogcuration.Snapshot
	if err := json.Unmarshal(before, &snap); err != nil {
		return fmt.Errorf("reading what was deleted: %w", err)
	}
	err := h.deps.Curation.Restore(ctx, &snap, h.reach(c), by)
	undo.Recorded(ctx)
	h.audit(ctx, c, "restore_definition", map[string]any{keyReference: reference}, err)
	if _, hidden := errors.AsType[*catalogcuration.HiddenUsesError](err); hidden {
		return undo.ErrNotAllowed
	}
	return err
}
