package catalogapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcuration"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// reach is whose tables the caller sees, as the curation store asks for it.
func (h *Handler) reach(c *caller) catalogcuration.Reach {
	out := catalogcuration.Reach{All: c.admin, Connections: []string{}}
	if !c.admin {
		for _, conn := range h.reachable(c) {
			out.Connections = append(out.Connections, conn.Kind+"/"+conn.Name)
		}
	}
	return out
}

// listRequest reads a list's search, filters, order and page, writing 400 when
// the list does not have them.
func listRequest(w http.ResponseWriter, r *http.Request, has listquery.Fields) (listquery.Request, bool) {
	req, err := listquery.Read(r, has)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return req, false
	}
	return req, true
}

// TableList is one page of tables and API operations.
type TableList struct {
	Items []catalogcuration.Table `json:"items"`
	listquery.Counts
	Writable bool `json:"writable"`
}

// listTables handles GET /api/v1/portal/catalog/tables/list.
//
// @Summary      List catalog tables
// @Description  Returns a page of the tables and API operations on the connections the caller's persona reaches, with how many match and the number beside each filter value. A table the last scan did not find is in the list with removed_at. The search looks in the name, the path, the connection, the description and the tags, and in the names and descriptions of the columns; found_columns says which of them have a word of it. Without a sort, tables with the words in their name are first and those found only by a column last.
// @Tags         Data Catalog
// @Produce      json
// @Param        q              query  string  false  "Words to find"
// @Param        f.connection   query  string  false  "Connection as kind/name; repeatable"
// @Param        f.tag          query  string  false  "Tag; empty for tables without one; repeatable"
// @Param        f.domain       query  string  false  "Domain reference; empty for tables in no domain; repeatable"
// @Param        f.owner        query  string  false  "Who looks after it; empty for nobody; repeatable"
// @Param        f.description  query  string  false  "written or nothing"
// @Param        f.kind         query  string  false  "Type: table, view, api_operation, ...; repeatable"
// @Param        f.found        query  string  false  "yes, or no for tables the last scan did not find"
// @Param        f.changed      query  string  false  "When it was last changed: 24h, 7d, 30d or days"
// @Param        tz             query  string  false  "Time zone of the days"
// @Param        sort           query  string  false  "name, where, domain, undescribed or changed; a minus before it for the other way round"
// @Param        page           query  int     false  "Page, from 1"
// @Param        per_page       query  int     false  "Page size (default 50, at most 200)"
// @Success      200  {object}  TableList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/tables/list [get]
func (h *Handler) listTables(w http.ResponseWriter, r *http.Request) {
	c, ok := h.reader(w, r)
	if !ok {
		return
	}
	req, ok := listRequest(w, r, catalogcuration.TableFields())
	if !ok {
		return
	}
	items, counts, err := h.deps.Curation.Tables(r.Context(), h.reach(c), req)
	if err != nil {
		writeStoreError(w, err, "tables")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, TableList{Items: items, Counts: counts, Writable: c.canWrite()})
}

// ColumnList is one page of a table's columns, with the names of the terms
// they carry.
type ColumnList struct {
	Items []catalogcuration.Column `json:"items"`
	listquery.Counts
	Names map[string]string `json:"names"`
}

// listColumns handles GET /api/v1/portal/catalog/dataset/columns/list.
//
// @Summary      List a table's columns
// @Description  Returns a page of a table's columns in their order in the table, with what each means, its tags, its terms and the version of each part somebody wrote. A table on a connection the persona does not reach is not found.
// @Tags         Data Catalog
// @Produce      json
// @Param        ref            query  string  true   "Dataset reference"
// @Param        q              query  string  false  "Words to find in the name, the type, the description and the tags"
// @Param        f.description  query  string  false  "written or nothing"
// @Param        f.tag          query  string  false  "Tag; repeatable"
// @Param        sort           query  string  false  "position, name or type"
// @Param        page           query  int     false  "Page, from 1"
// @Param        per_page       query  int     false  "Page size (default 50, at most 200)"
// @Success      200  {object}  ColumnList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/dataset/columns/list [get]
func (h *Handler) listColumns(w http.ResponseWriter, r *http.Request) {
	c, ok := h.reader(w, r)
	if !ok {
		return
	}
	ref, ok := parseRef(w, r)
	if !ok {
		return
	}
	if ref.Kind != catalog.KindDataset || !c.reaches(ref.String()) {
		httpjson.WriteError(w, http.StatusNotFound, "dataset not found")
		return
	}
	req, ok := listRequest(w, r, catalogcuration.ColumnFields())
	if !ok {
		return
	}
	items, counts, err := h.deps.Curation.Columns(r.Context(), ref.String(), req)
	if err != nil {
		writeStoreError(w, err, "dataset")
		return
	}
	var refs []string
	for _, col := range items {
		var terms []string
		_ = json.Unmarshal(col.Terms, &terms) // stored as a list of references
		refs = append(refs, terms...)
	}
	httpjson.WriteJSON(w, http.StatusOK, ColumnList{Items: items, Counts: counts, Names: h.namesOf(r.Context(), refs)})
}

// SuggestionList is what people wrote on other tables, the most used first.
type SuggestionList struct {
	Items []catalogcuration.Suggestion `json:"items"`
}

// suggestions handles GET /api/v1/portal/catalog/suggestions.
//
// @Summary      Suggest fact names and note headings
// @Description  Returns the names of facts, or the headings of notes, in use on the tables the caller's persona reaches, up to 100, the most used first.
// @Tags         Data Catalog
// @Produce      json
// @Param        what  query  string  true  "facts or headings"
// @Success      200  {object}  SuggestionList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/suggestions [get]
func (h *Handler) suggestions(w http.ResponseWriter, r *http.Request) {
	c, ok := h.reader(w, r)
	if !ok {
		return
	}
	items, err := h.deps.Curation.Suggestions(r.Context(), r.URL.Query().Get("what"), h.reach(c))
	if err != nil {
		writeStoreError(w, err, "suggestions")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, SuggestionList{Items: items})
}

// ItemWrite is a change of one entry of an aspect that holds several.
type ItemWrite struct {
	Reference string             `json:"reference"`
	Aspect    catalog.AspectName `json:"aspect" example:"tags"`
	// Action is add, set or remove.
	Action string `json:"action" example:"add"`
	// Item is the entry: a tag, a term's reference, an owner
	// {"owner", "type"}, a note {"id", "title", "content", "category"} or a
	// fact {"name", "value"}.
	Item json.RawMessage `json:"item" swaggertype:"object"`
	// Was is the entry as it was read, needed to set and optional to remove.
	// When it is another one by now the change is refused with 409.
	Was json.RawMessage `json:"was,omitempty" swaggertype:"object"`
}

// ItemResult is the aspect after the change.
type ItemResult struct {
	Value json.RawMessage `json:"value" swaggertype:"object"`
	// Versions are the versions of every aspect after the change.
	Versions map[string]catalogcuration.Version `json:"versions"`
}

// writeItem handles POST /api/v1/portal/catalog/item.
//
// @Summary      Change one entry of a curation aspect
// @Description  Adds, changes or removes one tag, glossary term, owner, fact (custom_properties) or note (context_documents) of a table, column or definition, and leaves the others as they are, so that two people do not undo each other. The opposite action takes it back. A fact whose name is there already is refused with 409, and so is a change of an entry that was changed since it was read, with who changed it and when. A new owner has to be a person known here. Takes the write level of the portal catalog setting and, for a table or column, the persona's reach of its connection.
// @Tags         Data Catalog
// @Accept       json
// @Produce      json
// @Param        body  body      ItemWrite  true  "The entry and what to do with it"
// @Success      200   {object}  ItemResult
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/item [post]
func (h *Handler) writeItem(w http.ResponseWriter, r *http.Request) {
	c, ok := h.writer(w, r)
	if !ok {
		return
	}
	var in ItemWrite
	if !decodeBody(w, r, &in) {
		return
	}
	ref, ok := bodyRef(w, c, in.Reference)
	if !ok {
		return
	}
	ctx := r.Context()
	if in.Aspect == catalog.AspectOwners && in.Action != catalogcuration.ItemRemove && !h.knownOwner(ctx, w, in.Item) {
		return
	}
	value, err := h.deps.Curation.EditItem(ctx, catalogcuration.ItemEdit{
		Ref: ref, Aspect: in.Aspect, Action: in.Action, Item: in.Item, Was: in.Was, By: c.user.Email,
	})
	h.audit(ctx, c, "write_item", map[string]any{keyReference: ref.String(), keyAspect: string(in.Aspect), "item_action": in.Action}, err)
	if err != nil {
		writeStoreError(w, err, whatEntity)
		return
	}
	versions, err := h.versionsOf(ctx, ref.String())
	if err != nil {
		writeStoreError(w, err, whatEntity)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, ItemResult{Value: value, Versions: versions})
}

// versionsOf are the versions of every aspect of one thing, which a change
// answers so that the page can save again without reading it anew.
func (h *Handler) versionsOf(ctx context.Context, reference string) (map[string]catalogcuration.Version, error) {
	versions, err := h.deps.Curation.Versions(ctx, reference, false)
	return versions[reference], err
}

// bodyRef reads a reference from a body, writing 400 when it is none and 404
// when the caller does not reach it.
func bodyRef(w http.ResponseWriter, c *caller, reference string) (catalog.Ref, bool) {
	ref, err := catalog.ParseRef(reference)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "reference: "+err.Error())
		return ref, false
	}
	if !c.reaches(ref.String()) {
		httpjson.WriteError(w, http.StatusNotFound, "entity not found")
		return ref, false
	}
	return ref, true
}

// knownOwner refuses an owner who is not a person here, writing the answer.
func (h *Handler) knownOwner(ctx context.Context, w http.ResponseWriter, item json.RawMessage) bool {
	var o catalog.Owner
	if err := json.Unmarshal(item, &o); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "select a person")
		return false
	}
	if h.deps.IsPerson == nil || h.deps.IsPerson(ctx, o.Owner) {
		return true
	}
	httpjson.WriteError(w, http.StatusBadRequest, "There is no account with this address. Select a person from the list.")
	return false
}

// PutBackRequest names a change to take back.
type PutBackRequest struct {
	Reference string `json:"reference"`
	ChangeID  string `json:"change_id"`
	// Everything also takes, for a merge of two tags, the tag that stayed off
	// what got it by the merge.
	Everything bool `json:"everything,omitempty"`
}

// putBack handles POST /api/v1/portal/catalog/put-back.
//
// @Summary      Take back one change
// @Description  Takes one change of a table, column or definition back and leaves what was changed since as it is: a tag the change added is taken off, one it took off is put on again, and a text, a name or a group becomes what it was. For a merge of two tags it brings the merged one back on what had it. Any change of the history can be taken back, not only the last. A name that is taken by now is refused with 409, and so is a merge that reached tables on connections the caller does not reach.
// @Tags         Data Catalog
// @Accept       json
// @Produce      json
// @Param        body  body  PutBackRequest  true  "The change"
// @Success      200   {object}  AspectsResult
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/put-back [post]
func (h *Handler) putBack(w http.ResponseWriter, r *http.Request) {
	c, ok := h.writer(w, r)
	if !ok {
		return
	}
	var in PutBackRequest
	if !decodeBody(w, r, &in) {
		return
	}
	ref, ok := bodyRef(w, c, in.Reference)
	if !ok {
		return
	}
	err := h.deps.Curation.PutBack(r.Context(), catalogcuration.PutBackInput{
		Ref: ref, ChangeID: in.ChangeID, Everything: in.Everything, Reach: h.reach(c), By: c.user.Email,
	})
	h.audit(r.Context(), c, "put_back", map[string]any{keyReference: ref.String(), "change_id": in.ChangeID}, err)
	if err != nil {
		writeStoreError(w, err, "change")
		return
	}
	versions, err := h.versionsOf(r.Context(), ref.String())
	if err != nil {
		writeStoreError(w, err, whatEntity)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, AspectsResult{Versions: versions})
}

// AspectsWrite is several aspects of one table, column or definition to write
// at once.
type AspectsWrite struct {
	Reference string `json:"reference"`
	// Aspects are the new values by aspect; null clears one.
	Aspects map[catalog.AspectName]json.RawMessage `json:"aspects" swaggertype:"object"`
	// Versions are the versions the change began from, by aspect, "0" for one
	// that was never written. One that is left out is not compared.
	Versions map[catalog.AspectName]string `json:"versions,omitempty"`
}

// AspectsResult is the version of every aspect after the change.
type AspectsResult struct {
	Versions map[string]catalogcuration.Version `json:"versions"`
}

// writeAspects handles PUT /api/v1/portal/catalog/aspects.
//
// @Summary      Write several curation aspects at once
// @Description  Writes several aspects of one table, column or definition, all of them or none, as the editor of a column does with its description, tags and terms. An aspect whose version is not the one named is refused with 409, with who changed it and when.
// @Tags         Data Catalog
// @Accept       json
// @Produce      json
// @Param        body  body      AspectsWrite  true  "The aspects"
// @Success      200   {object}  AspectsResult
// @Failure      400   {object}  httpjson.ProblemDetail
// @Failure      403   {object}  httpjson.ProblemDetail
// @Failure      404   {object}  httpjson.ProblemDetail
// @Failure      409   {object}  basedon.Conflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/catalog/aspects [put]
func (h *Handler) writeAspects(w http.ResponseWriter, r *http.Request) {
	c, ok := h.writer(w, r)
	if !ok {
		return
	}
	var in AspectsWrite
	if !decodeBody(w, r, &in) {
		return
	}
	ref, ok := bodyRef(w, c, in.Reference)
	if !ok {
		return
	}
	edits := make([]catalog.AspectEdit, 0, len(in.Aspects))
	names := make([]string, 0, len(in.Aspects))
	for name, value := range in.Aspects {
		edits = append(edits, catalog.AspectEdit{Ref: ref, Aspect: name, Value: value, Base: in.Versions[name]})
		names = append(names, string(name))
	}
	slices.Sort(names)
	if len(edits) == 0 {
		httpjson.WriteError(w, http.StatusBadRequest, "aspects is required")
		return
	}
	ctx := r.Context()
	_, err := h.deps.Store.WriteAspects(ctx, edits, c.user.Email)
	h.audit(ctx, c, "write_aspects", map[string]any{keyReference: ref.String(), "aspects": names}, err)
	if err != nil {
		writeStoreError(w, err, whatEntity)
		return
	}
	versions, err := h.versionsOf(ctx, ref.String())
	if err != nil {
		writeStoreError(w, err, whatEntity)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, AspectsResult{Versions: versions})
}

// DatasetVersions is what a dataset's page needs to notice that somebody else
// saved first, and when the portal last looked at the connection.
type DatasetVersions struct {
	// Versions are the versions of what was written on the table, by aspect.
	Versions map[string]catalogcuration.Version `json:"versions"`
	// ColumnVersions are those of its columns, by column name and aspect.
	ColumnVersions map[string]map[string]catalogcuration.Version `json:"column_versions"`
	// ScannedAt is when the portal last looked at the connection.
	ScannedAt *time.Time `json:"scanned_at,omitempty"`
}

func (h *Handler) datasetVersions(ctx context.Context, d *catalog.Dataset) (DatasetVersions, error) {
	out := DatasetVersions{ColumnVersions: map[string]map[string]catalogcuration.Version{}}
	if h.deps.Curation == nil {
		return out, nil
	}
	versions, err := h.deps.Curation.Versions(ctx, d.Reference, true)
	if err != nil {
		return out, err
	}
	out.Versions = versions[d.Reference]
	for _, col := range d.Columns {
		if v := versions[catalog.ColumnRef(d.Ref, col.Name).String()]; v != nil {
			out.ColumnVersions[col.Name] = v
		}
	}
	at, scanned, err := h.deps.Curation.ScannedAt(ctx, d.Ref.ConnectionKind, d.Ref.Connection)
	if scanned {
		out.ScannedAt = &at
	}
	return out, err
}
