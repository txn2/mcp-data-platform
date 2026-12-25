package graphqlapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	graphqlkit "github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

// SchemaView is what the page of a connection says of its schema (#3465).
type SchemaView struct {
	graphqlkit.SchemaInfo
	// UploadedBy is who uploaded the schema in use.
	UploadedBy string `json:"uploaded_by,omitempty" example:"alex@example.com"`
	// ErrorKind is why the last read failed, for a page that says what to do.
	ErrorKind string `json:"error_kind,omitempty" enums:"not_given,no_answer,firewall,too_large,sign_in,no_catalog,other" example:"not_given"`
	// CatalogID is the API catalog the schema comes from. A schema cannot be
	// uploaded then.
	CatalogID string `json:"catalog_id,omitempty"`
	// CanChange is whether the schema can be read again and uploaded here: not
	// on a portal without a database.
	CanChange bool `json:"can_change"`
	// Reads and Changes are how many operations read and change data.
	Reads   int `json:"reads" example:"9"`
	Changes int `json:"changes" example:"8"`
	// Difference is what the read or the upload that this answers changed.
	// Nothing keeps it.
	Difference *Difference `json:"difference,omitempty"`
}

// Difference is what one schema changed from the one before.
type Difference struct {
	// First is that there was no schema before.
	First   bool            `json:"first"`
	Removed []ChangedOp     `json:"removed"`
	Changed []ChangedOp     `json:"changed"`
	Added   []ChangedOp     `json:"added"`
	Totals  DifferenceTotal `json:"totals"`
}

// DifferenceTotal are the full numbers: each list holds at most 200.
type DifferenceTotal struct {
	Removed int `json:"removed" example:"1"`
	Changed int `json:"changed" example:"1"`
	Added   int `json:"added" example:"2"`
	// InUse is how many of the removed and changed ones something here uses.
	InUse int `json:"in_use" example:"2"`
}

// ChangedOp is one operation of a difference.
type ChangedOp struct {
	Operation string `json:"operation_id" example:"query:notes"`
	Name      string `json:"name" example:"notes"`
	// What are the changes, each a sentence.
	What []string `json:"what,omitempty" example:"“from” is new and needed"`
	// UsedBy are the automations, endpoints and prompts whose text calls it.
	UsedBy []apichange.Caller `json:"used_by,omitempty"`
}

const differenceListed = 200

func (h *handler) view(ctx context.Context, tk *graphqlkit.Toolkit, info graphqlkit.SchemaInfo) SchemaView {
	out := SchemaView{
		SchemaInfo: info, ErrorKind: readFailure(info.Error), CatalogID: tk.SchemaCatalog(info.Connection),
		CanChange: h.cfg.Mutable,
	}
	if h.cfg.Uploads != nil && info.Source == graphqlkit.SchemaSourceUpload {
		by, err := h.cfg.Uploads.UploadedBy(ctx, info.Connection)
		if err != nil {
			slog.WarnContext(ctx, "graphql: reading who uploaded a schema failed", "error", logsan.SanitizeForLog(err.Error()))
		}
		out.UploadedBy = by
	}
	if held, err := tk.Held(ctx, info.Connection); err == nil {
		for _, op := range held.Operations {
			if op.Kind == gqlschema.OperationQuery {
				out.Reads++
			}
		}
		out.Changes = len(held.Operations) - out.Reads
	}
	return out
}

// difference compares two schemas, and names what uses the operations that
// are gone or different.
func (h *handler) difference(ctx context.Context, connection string, prev, next gqlschema.Snapshot) *Difference {
	d := gqlschema.Compare(prev, next)
	touched := make([]gqlschema.Operation, 0, len(d.Changed))
	touched = append(touched, d.Removed...)
	for _, c := range d.Changed {
		touched = append(touched, c.Operation)
	}
	uses := h.usesOf(ctx, connection, touched)
	out := &Difference{
		First: prev.Schema == nil, Removed: []ChangedOp{}, Changed: []ChangedOp{}, Added: []ChangedOp{},
		Totals: DifferenceTotal{Removed: len(d.Removed), Changed: len(d.Changed), Added: len(d.Added), InUse: len(uses)},
	}
	if out.First {
		return out
	}
	of := func(op gqlschema.Operation) ChangedOp {
		return ChangedOp{Operation: op.ID, Name: op.Dotted(), UsedBy: uses[op.ID]}
	}
	for _, op := range cut(d.Removed) {
		out.Removed = append(out.Removed, of(op))
	}
	for _, c := range cut(d.Changed) {
		one := of(c.Operation)
		one.What = c.What
		out.Changed = append(out.Changed, one)
	}
	for _, op := range cut(d.Added) {
		out.Added = append(out.Added, of(op))
	}
	return out
}

func cut[T any](list []T) []T { return list[:min(len(list), differenceListed)] }

func (h *handler) usesOf(ctx context.Context, connection string, ops []gqlschema.Operation) map[string][]apichange.Caller {
	if h.cfg.Uses == nil || len(ops) == 0 {
		return nil
	}
	uses, err := h.cfg.Uses(ctx, connection, ops)
	if err != nil {
		slog.WarnContext(ctx, "graphql: reading what uses the operations failed", "error", logsan.SanitizeForLog(err.Error()))
	}
	return uses
}

// Checked is what an uploaded schema would do.
type Checked struct {
	Hash       string `json:"schema_hash"`
	Operations int    `json:"operation_count" example:"11"`
	// Held is the schema it was compared with. Send it back as held when the
	// schema is used, so that one uploaded meanwhile is not replaced unseen.
	Held       string      `json:"held,omitempty"`
	Difference *Difference `json:"difference"`
}

// checkSchema handles POST /api/v1/admin/connection-instances/graphql/{name}/schema/check.
//
// @Summary      Check a schema before it is used
// @Description  Reads the body as a schema, in the schema language of GraphQL or as a saved introspection result, and compares it with the one the connection uses: the operations that are removed, changed and new, and what uses the removed and changed ones here. Nothing is stored and nothing changes (#3465).
// @Tags         Connections
// @Accept       plain
// @Produce      json
// @Param        name  path  string  true  "GraphQL connection name"
// @Param        body  body  string  true  "The schema, at most 16 MB"
// @Success      200  {object}  Checked
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      413  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/graphql/{name}/schema/check [post]
func (h *handler) checkSchema(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)
	tk, payload, ok := h.upload(w, r)
	if !ok {
		return
	}
	next, err := tk.ReadUpload(r.Context(), name, payload)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, uploadRefusal(payload, err))
		return
	}
	held, err := tk.Held(r.Context(), name)
	if err != nil {
		httpjson.WriteError(w, http.StatusNotFound, noConnection)
		return
	}
	out := Checked{Hash: next.Schema.Hash(), Operations: len(next.Operations), Difference: h.difference(r.Context(), name, held, next)}
	if held.Schema != nil {
		out.Held = held.Schema.Hash()
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// OperationUses is what uses one operation.
type OperationUses struct {
	Operation string             `json:"operation_id" example:"query:notes"`
	UsedBy    []apichange.Caller `json:"used_by"`
}

// Uses is what uses the operations of a connection.
type Uses struct {
	Connection string          `json:"connection"`
	Operations []OperationUses `json:"operations"`
}

// usedBy handles GET /api/v1/admin/connection-instances/graphql/{name}/used-by.
//
// @Summary      Get what uses a GraphQL connection's operations
// @Description  Lists, for each operation that something uses, the automations, endpoints and prompts whose text names the connection and calls the operation (#3465). Operations nothing uses are left out. A call an automation puts together while it runs is not found.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "GraphQL connection name"
// @Success      200  {object}  Uses
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/graphql/{name}/used-by [get]
func (h *handler) usedBy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue(pathKeyName)
	tk := h.toolkitFor(r.Context(), name)
	if tk == nil {
		httpjson.WriteError(w, http.StatusNotFound, noConnection)
		return
	}
	out := Uses{Connection: name, Operations: []OperationUses{}}
	held, err := tk.Held(r.Context(), name)
	if err != nil {
		httpjson.WriteError(w, http.StatusNotFound, noConnection)
		return
	}
	uses := h.usesOf(r.Context(), name, held.Operations)
	for _, op := range held.Operations {
		if list := uses[op.ID]; len(list) > 0 {
			out.Operations = append(out.Operations, OperationUses{Operation: op.ID, UsedBy: list})
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
