package attributehttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/itemlist"
	"github.com/txn2/mcp-data-platform/internal/project/work"
)

// ValuePage is everything that holds a value, as a list.
type ValuePage struct {
	itemlist.Page
	// Values is what was looked for, as a person reads it. One naming a value
	// by its id carries the text only when the caller sees an item holding it.
	Values []Looked `json:"values"`
	// Kinds is the order the kinds are shown in.
	Kinds []string `json:"kinds"`
}

// everything handles GET /api/v1/portal/attribute-work/list.
//
// @Summary      Everything with an attribute value, as a list
// @Description  Every item the caller can open that holds the values asked for, or belongs to a project that does (#3330): projects, epics and work items among them, each with its owner, when it last changed and why it is here. Every word of q has to be in its name or in the name of a project it is there through. filters.kind counts every kind. With each=<n> the first n of every kind come, and the rest of one with f.kind and page. An attribute that does not exist and one the caller may not see are refused in the same words; a value nothing the caller opens holds answers an empty list.
// @Tags         Attributes
// @Produce      json
// @Param        attr          query  []string  true   "The filters, as on /portal/attribute-matches"  collectionFormat(multi)
// @Param        sub_projects  query  bool      false  "false leaves out what is there through a sub-project alone; below says how many that is"
// @Param        each          query  int       false  "The first n of every kind, up to 50, in place of a page"
// @Param        q             query  string    false  "Search"
// @Param        f.kind        query  []string  false  "Kinds"
// @Param        sort          query  string    false  "name, owner or changed; a leading minus for the other direction. The latest change first without one"
// @Param        page          query  int       false  "From 1"
// @Param        per_page      query  int       false  "Up to 200"
// @Success      200  {object}  ValuePage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/attribute-work/list [get]
func (a *API) everything(r *http.Request, who project.Actor) (any, error) {
	terms, err := a.Attributes.Address(r.Context(), attribute.Who(who), r.URL.Query()["attr"])
	if err != nil {
		return nil, err
	}
	if len(terms) == 0 {
		return nil, &attribute.RefusedError{Msg: "name an attribute and its value"}
	}
	found, err := a.Work.Everything(r.Context(), who, terms)
	if err != nil {
		return nil, err
	}
	rows, byKind := make([]itemlist.Row, 0, len(found)), map[string][]work.Item{}
	for _, f := range found {
		rows = append(rows, itemlist.Row{Item: f.Item.Item, Reasons: f.Reasons, Below: f.Below})
		byKind[f.Kind] = append(byKind[f.Kind], f.Item)
	}
	page, err := itemlist.List(r, a.Work.DB, rows, work.Kinds, func(row itemlist.Row) []string {
		out := []string{row.Name}
		for _, why := range row.Reasons {
			out = append(out, why.ProjectName)
		}
		return out
	})
	if err != nil {
		return nil, err
	}
	return ValuePage{Page: *page, Values: looked(terms, byKind), Kinds: work.Kinds}, nil
}

// ValuesInUse is the values of one attribute.
type ValuesInUse struct {
	Items []work.InUse `json:"items"`
	Total int          `json:"total" example:"8"`
}

// valuesInUse handles GET /api/v1/portal/attribute-values-in-use.
//
// @Summary      The values of an attribute that are in use
// @Description  Every value of an attribute that something the caller opens holds (#3330), the most used first, each with how many items the caller opens hold it or belong to a project that does, and the name of such a project. id, value and by_id write the filter for one: <group>.<attribute>:is:<value>, or :id:<id> with by_id. An attribute that does not exist and one the caller may not see are refused in the same words.
// @Tags         Attributes
// @Produce      json
// @Param        attribute     query  string  true   "The attribute: <group>.<attribute>"
// @Param        sub_projects  query  bool    false  "Count what is there through sub-projects (default true)"
// @Param        q             query  string  false  "Every word has to be in the value or in the project's name"
// @Success      200  {object}  ValuesInUse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/attribute-values-in-use [get]
func (a *API) valuesInUse(r *http.Request, who project.Actor) (any, error) {
	q := r.URL.Query()
	req, err := listquery.Read(r, listquery.Fields{})
	if err != nil {
		return nil, err
	}
	values, err := a.Work.InUse(r.Context(), who, q.Get("attribute"), q.Get("sub_projects") != "false")
	if err != nil {
		return nil, err
	}
	req.Page, req.PerPage = 1, maxAsked
	list := listquery.Memory[work.InUse]{
		Text:    func(v work.InUse) []string { return []string{v.Text, v.Project} },
		Name:    func(v work.InUse) []string { return []string{v.Text} },
		Default: func(work.InUse, work.InUse) int { return 0 },
	}
	items, counts := list.Of(values, req)
	return ValuesInUse{Items: items, Total: counts.Total}, nil
}

// LabelsInUse is the labels of an attribute that takes several entries.
type LabelsInUse struct {
	Labels []string `json:"labels" example:"Mobile,Office"`
}

// labelsInUse handles GET /api/v1/portal/attribute-labels-in-use.
//
// @Summary      The labels beside the values of an attribute that are in use
// @Description  What people wrote beside the entries of an attribute that takes several, such as Mobile and Office, on the items the caller reads it on, the most used first and at most 50 (#3328).
// @Tags         Attributes
// @Produce      json
// @Param        attribute  query  string  true  "The attribute: <group>.<attribute>"
// @Success      200  {object}  LabelsInUse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/attribute-labels-in-use [get]
func (a *API) labelsInUse(r *http.Request, who project.Actor) (any, error) {
	labels, err := a.Work.Labels(r.Context(), who, r.URL.Query().Get("attribute"))
	return LabelsInUse{Labels: labels}, err
}
