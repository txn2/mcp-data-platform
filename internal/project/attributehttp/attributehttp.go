// Package attributehttp serves attributes (#3156, #3157) to the portal: an
// item's attribute groups, the values a list shows, what an attribute filter
// keeps and everything that holds a value; and the groups themselves to
// administrators under /api/v1/admin/attribute-groups.
//
// A route that looks for a value an address must not carry takes it in its
// body, and no answer to a refused request repeats what was sent.
package attributehttp

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/work"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// maxBody bounds a request body: a long text is 10,000 characters and a
// choice lists 200 options.
const maxBody = 256 << 10

// queryKind names a kind of item in a query.
const queryKind = "kind"

// API serves the routes.
type API struct {
	Attributes *attribute.Service
	Work       *work.Finder
	// Actor is the signed-in caller, false when there is none.
	Actor func(r *http.Request) (project.Actor, bool)
	// Author is the administrator an admin route was called by.
	Author func(r *http.Request) string
}

const (
	portal = "/api/v1/portal/"
	admin  = "/api/v1/admin/attribute-groups"
)

// Register mounts the portal routes behind wrap and the admin routes behind
// adminWrap (skipped when nil).
func (a *API) Register(mux *http.ServeMux, wrap, adminWrap func(http.Handler) http.Handler) {
	route := func(pattern string, h asked) { mux.Handle(pattern, wrap(a.signedIn(h))) }
	route("GET "+portal+"attribute-groups", a.definitions)
	route("GET "+portal+"item-attributes", a.item)
	route("PATCH "+portal+"item-attributes", a.change)
	route("POST "+portal+"attribute-values", a.values)
	route("GET "+portal+"attribute-matches", a.matches)
	route("GET "+portal+"attribute-work", a.work)
	route("GET "+portal+"attribute-work/list", a.everything)
	route("GET "+portal+"attribute-values-in-use", a.valuesInUse)
	route("GET "+portal+"attribute-labels-in-use", a.labelsInUse)
	route("POST "+portal+"attribute-value-id", a.valueID)
	route("GET "+portal+"projects/{id}/attribute-groups", a.switches)
	route("PUT "+portal+"projects/{id}/attribute-groups/{group}", a.turn)
	if adminWrap == nil {
		return
	}
	manage := func(pattern string, h asked) { mux.Handle(pattern, adminWrap(a.administrator(h))) }
	manage("GET "+admin, a.catalog)
	manage("POST "+admin, a.addGroup)
	manage("PUT "+admin+"/{group}", a.saveGroup)
	manage("DELETE "+admin+"/{group}", a.deleteGroup)
	manage("PUT "+admin+"-order", a.orderGroups)
	manage("POST "+admin+"/{group}/attributes", a.addAttribute)
	manage("PUT "+admin+"/{group}/attributes/{attribute}", a.saveAttribute)
	manage("PUT "+admin+"/{group}/attribute-order", a.orderAttributes)
	manage("POST "+admin+"/{group}/attributes/{attribute}/merge", a.merge)
}

// asked is a route's work for a known caller: its answer, written as JSON.
type asked func(r *http.Request, who project.Actor) (any, error)

// signedIn runs h for the signed-in caller, 401 when there is none.
func (a *API) signedIn(h asked) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, ok := a.Actor(r)
		if !ok {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		answer(w, r, h, who)
	})
}

// administrator runs h for the administrator the admin API let in.
func (a *API) administrator(h asked) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := project.Actor{Admin: true}
		if a.Author != nil {
			who.Email = a.Author(r)
		}
		r = r.WithContext(configlog.WithAuthor(r.Context(), who.Email))
		answer(w, r, h, who)
	})
}

// errBody is a body a route does not read.
var errBody = &attribute.RefusedError{Msg: "the body is not the JSON this route reads"}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBody)).Decode(v); err != nil {
		return errBody
	}
	return nil
}

func answer(w http.ResponseWriter, r *http.Request, h asked, who project.Actor) {
	v, err := h(r, who)
	var refused *attribute.RefusedError
	var unread *listquery.RefusedError
	var alike *attribute.AlikeError
	var inUse *attribute.InUseError
	switch {
	case err == nil:
		httpjson.WriteJSON(w, http.StatusOK, v)
	case errors.As(err, &unread):
		httpjson.WriteError(w, http.StatusBadRequest, unread.Msg)
	case errors.As(err, &refused):
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
	case errors.As(err, &alike):
		httpjson.WriteJSON(w, http.StatusConflict, AlikeAnswer{Detail: alike.Error(), Names: alike.Names})
	case errors.As(err, &inUse):
		httpjson.WriteError(w, http.StatusConflict, inUse.Msg)
	case errors.Is(err, attribute.ErrNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "no such item")
	case errors.Is(err, attribute.ErrNotAllowed):
		httpjson.WriteError(w, http.StatusForbidden, err.Error())
	default:
		reqlog.Failed(r, "attribute request failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "the attributes could not be read or changed")
	}
}

// AlikeAnswer names the attributes or options a new name looks like.
type AlikeAnswer struct {
	Detail string            `json:"detail"`
	Names  []attribute.Alike `json:"names"`
}

// Groups is a list of attribute groups.
type Groups struct {
	Groups []attribute.Group `json:"groups"`
}

// definitions handles GET /api/v1/portal/attribute-groups.
//
// @Summary      List attribute groups
// @Description  The attribute groups an item of a kind can carry, with their attributes and options (#3156): what an attribute filter and Add attribute group offer. A managers-only attribute is listed only to someone who manages an item carrying its group. People of an external persona get none.
// @Tags         Attributes
// @Produce      json
// @Param        kind  query  string  false  "Only the groups this kind carries"
// @Success      200  {object}  Groups
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/attribute-groups [get]
func (a *API) definitions(r *http.Request, who project.Actor) (any, error) {
	groups, err := a.Attributes.Definitions(r.Context(), attribute.Who(who), r.URL.Query().Get(queryKind))
	return Groups{Groups: groups}, err
}

// item handles GET /api/v1/portal/item-attributes.
//
// @Summary      Read an item's attributes
// @Description  The attribute groups an item carries, each with the values the caller sees and who set them last (#3156, #3157), and, for someone who manages the item, the groups that can be added. A managers-only attribute is left out for anyone else. An item the caller cannot open is 404, as one that does not exist.
// @Tags         Attributes
// @Produce      json
// @Param        kind  query  string  true  "The item's kind"
// @Param        id    query  string  true  "The item's id, as its project link names it"
// @Success      200  {object}  attribute.Card
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/item-attributes [get]
func (a *API) item(r *http.Request, who project.Actor) (any, error) {
	q := r.URL.Query()
	return a.Attributes.Of(r.Context(), attribute.Who(who), q.Get(queryKind), q.Get("id"))
}

// ItemChange is the body of PATCH /api/v1/portal/item-attributes.
type ItemChange struct {
	// Attributes is the new values by group key and attribute key; null clears
	// one.
	Attributes  json.RawMessage `json:"attributes,omitempty" swaggertype:"object"`
	AddGroup    string          `json:"add_group,omitempty" example:"client-project"`
	RemoveGroup string          `json:"remove_group,omitempty"`
	// ClearValues also deletes the values held for the removed group.
	ClearValues bool `json:"clear_values,omitempty"`
}

// change handles PATCH /api/v1/portal/item-attributes.
//
// @Summary      Change an item's attributes
// @Description  Sets values, adds a group or removes one (#3156, #3157). Someone who can change the item sets the attributes its readers see; managers-only attributes and groups take someone who manages it. Each value is checked by its attribute's type, and one holding a credential is refused naming the attribute. A removed group keeps its values unless clear_values is set.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        kind  query  string      true  "The item's kind"
// @Param        id    query  string      true  "The item's id"
// @Param        body  body   ItemChange  true  "The change"
// @Success      200  {object}  attribute.Card
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/item-attributes [patch]
func (a *API) change(r *http.Request, who project.Actor) (any, error) {
	var in ItemChange
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	q := r.URL.Query()
	edit := attribute.Edit{Attributes: in.Attributes, AddGroup: in.AddGroup, RemoveGroup: in.RemoveGroup, Clear: in.ClearValues}
	if err := a.Attributes.Set(r.Context(), attribute.Who(who), q.Get(queryKind), q.Get("id"), edit); err != nil {
		return nil, err
	}
	return a.item(r, who)
}

// ItemsAsked names several items of one kind.
type ItemsAsked struct {
	Kind string   `json:"kind" example:"site"`
	IDs  []string `json:"ids"`
}

// ItemValues is the values several items hold, by the item's id.
type ItemValues struct {
	Items map[string][]attribute.GroupView `json:"items"`
}

// maxAsked is the most items one call reads.
const maxAsked = 500

// values handles POST /api/v1/portal/attribute-values.
//
// @Summary      Read the attributes of listed items
// @Description  For up to 500 items of one kind, the attribute values each holds that the caller sees (#3156): a list's attribute columns. An item the caller cannot open is left out.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        body  body  ItemsAsked  true  "The items"
// @Success      200  {object}  ItemValues
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/attribute-values [post]
func (a *API) values(r *http.Request, who project.Actor) (any, error) {
	var in ItemsAsked
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.IDs) > maxAsked {
		return nil, &attribute.RefusedError{Msg: "at most 500 items at once"}
	}
	views, err := a.Attributes.Views(r.Context(), attribute.Who(who), in.Kind, in.IDs)
	if err != nil {
		return nil, err
	}
	for id := range views {
		views[id] = attribute.Held(views[id])
	}
	return ItemValues{Items: views}, nil
}

// Matches is the items of a kind an attribute filter keeps, by id, each with
// how it matched.
type Matches struct {
	Items map[string][]work.Reason `json:"items"`
	// Hidden is how many more there are that the caller cannot open.
	Hidden int `json:"hidden" example:"2"`
}

// matches handles GET /api/v1/portal/attribute-matches.
//
// @Summary      Filter a list by attributes
// @Description  The ids of the items of a kind that hold every value asked for (#3156), themselves or through a project the caller can open, each with how it matched. Only items the caller can open are named; hidden is how many more there are. Each attr is <group>.<attribute>:<op>:<value>, with op is, contains, before, after, between (from..to), set, not_set or id, which names a stored value an address must not spell out. A managers-only attribute is refused to anyone who manages no item carrying it, in the words an unknown one is.
// @Tags         Attributes
// @Produce      json
// @Param        kind  query  string    true  "The list's kind"
// @Param        attr  query  []string  true  "The filters, all of which an item matches"  collectionFormat(multi)
// @Success      200  {object}  Matches
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/attribute-matches [get]
func (a *API) matches(r *http.Request, who project.Actor) (any, error) {
	q := r.URL.Query()
	terms, err := a.Attributes.Address(r.Context(), attribute.Who(who), q["attr"])
	if err != nil {
		return nil, err
	}
	items, hidden, err := a.Work.Matches(r.Context(), who, q.Get(queryKind), terms)
	return Matches{Items: items, Hidden: hidden}, err
}

// WorkAnswer is everything that holds a value.
type WorkAnswer struct {
	// Filters is what was looked for, as a person reads it. One naming a value
	// by its id carries the text only when the caller sees an item holding it.
	Filters []Looked `json:"filters"`
	// Kinds is the order the kinds are shown in.
	Kinds []string               `json:"kinds"`
	Items map[string][]work.Item `json:"items"`
}

// Looked is one filter in words.
type Looked struct {
	Attribute string `json:"attribute" example:"client-project.billing-code"`
	Label     string `json:"label" example:"Billing code"`
	Text      string `json:"text,omitempty" example:"ACME-2041"`
}

// work handles GET /api/v1/portal/attribute-work.
//
// @Summary      All work with a value
// @Description  Every item the caller can open that holds the values asked for (#3156), grouped by kind: the items holding them themselves, the projects holding them, and what is linked to those projects and, unless sub_projects is false, to the projects below them. Each says the attribute that matched and the project it is there through. Filters are written as on /portal/attribute-matches.
// @Tags         Attributes
// @Produce      json
// @Param        attr          query  []string  true   "The filters"  collectionFormat(multi)
// @Param        sub_projects  query  bool      false  "Include sub-projects (default true)"
// @Success      200  {object}  WorkAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/attribute-work [get]
func (a *API) work(r *http.Request, who project.Actor) (any, error) {
	q := r.URL.Query()
	terms, err := a.Attributes.Address(r.Context(), attribute.Who(who), q["attr"])
	if err != nil {
		return nil, err
	}
	if len(terms) == 0 {
		return nil, &attribute.RefusedError{Msg: "name an attribute and its value"}
	}
	items, err := a.Work.Work(r.Context(), who, work.Query{Terms: terms, Sub: q.Get("sub_projects") != "false"})
	if err != nil {
		return nil, err
	}
	return WorkAnswer{Filters: looked(terms, items), Kinds: work.Kinds, Items: items}, nil
}

// looked is each term with the value as one of the items found shows it.
func looked(terms []attribute.Term, items map[string][]work.Item) []Looked {
	texts := map[string]string{}
	for _, list := range items {
		for _, it := range list {
			for _, r := range it.Reasons {
				texts[r.Attribute] = r.Text
			}
		}
	}
	out := make([]Looked, 0, len(terms))
	for _, t := range terms {
		l := Looked{Attribute: t.Name(), Label: t.Label()}
		if t.OneValue() {
			l.Text = texts[t.Name()]
		}
		out = append(out, l)
	}
	return out
}

// ValueAsked is a value to name by its id.
type ValueAsked struct {
	Attribute string `json:"attribute" example:"client-project.email"`
	Value     any    `json:"value" swaggertype:"string" example:"dana@example.com"`
}

// ValueNamed is the stored value's id, "" when no item the caller sees holds it.
type ValueNamed struct {
	ID string `json:"id" example:"atv_91b2"`
}

// valueID handles POST /api/v1/portal/attribute-value-id.
//
// @Summary      Name a value by its id
// @Description  The id an address names a value by where it must not spell the value out (#3156): an email address, a phone number, or any managers-only value. The value is sent in the body. The id is empty when no item the caller sees holds the value.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        body  body  ValueAsked  true  "The value"
// @Success      200  {object}  ValueNamed
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/attribute-value-id [post]
func (a *API) valueID(r *http.Request, who project.Actor) (any, error) {
	var in ValueAsked
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	id, err := a.Attributes.ValueID(r.Context(), attribute.Who(who), in.Attribute, in.Value)
	return ValueNamed{ID: id}, err
}
