package attributehttp

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// catalog handles GET /api/v1/admin/attribute-groups.
//
// @Summary      List every attribute group
// @Description  Every attribute group with its attributes and options, retired ones included, and how many items hold a value for each (#3156).
// @Tags         Attributes
// @Produce      json
// @Success      200  {object}  Groups
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups [get]
func (a *API) catalog(r *http.Request, who project.Actor) (any, error) {
	groups, err := a.Attributes.Catalog(r.Context(), attribute.Who(who))
	return Groups{Groups: groups}, err
}

// GroupInput is an attribute group as an administrator saves it.
type GroupInput struct {
	Label       string `json:"label" example:"Client project"`
	Description string `json:"description" example:"Work done for a client"`
	// Visibility is who reads an attribute added to the group, unless it says
	// otherwise: readers or managers.
	Visibility string `json:"visibility" example:"readers"`
	// Kinds are the kinds of item that can carry the group.
	Kinds        []string `json:"kinds"`
	EveryProject bool     `json:"on_every_project"`
	// EveryEpic and EveryWorkItem put it on the epics and the work items of every
	// project (#3711). Left out they are false.
	EveryEpic     bool `json:"on_every_epic"`
	EveryWorkItem bool `json:"on_every_work_item"`
	// New confirms a name that looks like one in use.
	New bool `json:"new,omitempty"`
}

func (a *API) save(r *http.Request, who project.Actor, key string) (any, error) {
	var in GroupInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Attributes.SaveGroup(r.Context(), attribute.Who(who), attribute.Group{
		Key: key, Label: in.Label, Description: in.Description, Visibility: in.Visibility, Kinds: in.Kinds, EveryProject: in.EveryProject,
		EveryEpic: in.EveryEpic, EveryWorkItem: in.EveryWorkItem,
	}, in.New)
}

// addGroup handles POST /api/v1/admin/attribute-groups.
//
// @Summary      Create an attribute group
// @Description  Creates a group with no attributes (#3156). Its key is made from its name and never changes. A name that looks like one in use is answered 409 with the names, and accepted with new set.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        body  body  GroupInput  true  "The group"
// @Success      200  {object}  attribute.Group
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  AlikeAnswer
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups [post]
func (a *API) addGroup(r *http.Request, who project.Actor) (any, error) { return a.save(r, who, "") }

// saveGroup handles PUT /api/v1/admin/attribute-groups/{group}.
//
// @Summary      Change an attribute group
// @Description  Changes a group's name, description, default visibility, the kinds it applies to and whether every project, every epic or every work item carries it (#3156, #3711). A changed name that looks like one in use is answered 409 with the names, and accepted with new set. A kind taken off hides the group on its items and keeps their values.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        group  path  string      true  "The group's key"
// @Param        body   body  GroupInput  true  "The group"
// @Success      200  {object}  attribute.Group
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups/{group} [put]
func (a *API) saveGroup(r *http.Request, who project.Actor) (any, error) {
	return a.save(r, who, r.PathValue(groupParam))
}

// deleteGroup handles DELETE /api/v1/admin/attribute-groups/{group}.
//
// @Summary      Delete an attribute group nothing uses
// @Description  Deletes a group with its attributes and their options (#3206), and answers the groups that are left. A group an item has, or one an item holds a value of (a retired attribute's, or one kept when the group was removed from the item, included), is refused with 409 saying how many items use it, and nothing changes. A group on every project is used by the projects that hold a value. The delete waits for a value being set and counts it.
// @Tags         Attributes
// @Produce      json
// @Param        group  path  string  true  "The group's key"
// @Success      200  {object}  Groups
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups/{group} [delete]
func (a *API) deleteGroup(r *http.Request, who project.Actor) (any, error) {
	if err := a.Attributes.DeleteGroup(r.Context(), attribute.Who(who), r.PathValue(groupParam)); err != nil {
		return nil, err
	}
	return a.catalog(r, who)
}

// Order is keys in the order to show what they name.
type Order struct {
	Keys []string `json:"keys"`
}

// orderGroups handles PUT /api/v1/admin/attribute-groups-order.
//
// @Summary      Order the attribute groups
// @Description  Places the groups in the order of the keys given (#3156).
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        body  body  Order  true  "Every group's key, in order"
// @Success      200  {object}  Groups
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups-order [put]
func (a *API) orderGroups(r *http.Request, who project.Actor) (any, error) {
	var in Order
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := a.Attributes.OrderGroups(r.Context(), attribute.Who(who), in.Keys); err != nil {
		return nil, err
	}
	return a.catalog(r, who)
}

// orderAttributes handles PUT /api/v1/admin/attribute-groups/{group}/attribute-order.
//
// @Summary      Order a group's attributes
// @Description  Places a group's attributes in the order of the keys given (#3156).
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        group  path  string  true  "The group's key"
// @Param        body   body  Order   true  "Every attribute's key, in order"
// @Success      200  {object}  Groups
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups/{group}/attribute-order [put]
func (a *API) orderAttributes(r *http.Request, who project.Actor) (any, error) {
	var in Order
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := a.Attributes.OrderAttributes(r.Context(), attribute.Who(who), r.PathValue(groupParam), in.Keys); err != nil {
		return nil, err
	}
	return a.catalog(r, who)
}

// AttributeInput is an attribute as an administrator saves it.
type AttributeInput struct {
	Label       string `json:"label" example:"Billing code"`
	Help        string `json:"help"`
	Type        string `json:"type" example:"text"`
	Visibility  string `json:"visibility" example:"readers"`
	Multiple    bool   `json:"multiple"`
	Required    bool   `json:"required"`
	Unit        string `json:"unit,omitempty" example:"km"`
	Currency    string `json:"currency,omitempty" example:"USD"`
	ShowInLists bool   `json:"show_in_lists"`
	// Retired leaves the attribute off items that hold no value for it.
	Retired bool `json:"retired"`
	// Options are a choice's, in order: one with a key is changed, one without
	// added, and one left out kept.
	Options []OptionInput `json:"options"`
	// Merge are the options that become others with this save, by key: every
	// value of from becomes into, and from is gone (#3519).
	Merge []attribute.Merging `json:"merge,omitempty"`
	// New confirms a name that looks like one in use.
	New bool `json:"new,omitempty"`
}

// OptionInput is an option as an administrator saves it.
type OptionInput struct {
	Key     string   `json:"key,omitempty" example:"priority"`
	Label   string   `json:"label" example:"Priority"`
	Aliases []string `json:"aliases"`
	Retired bool     `json:"retired"`
}

// groupParam is the part of a path that holds the key of a group.
const groupParam = "group"

func (a *API) saveIn(r *http.Request, who project.Actor, key string) (any, error) {
	var in AttributeInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	options := make([]attribute.Option, 0, len(in.Options))
	for _, o := range in.Options {
		options = append(options, attribute.Option{Key: o.Key, Label: o.Label, Aliases: o.Aliases, Retired: o.Retired})
	}
	save := a.Attributes.SaveAttribute
	if in.New {
		save = a.Attributes.SaveConfirmed
	}
	return save(r.Context(), attribute.Who(who), r.PathValue(groupParam), attribute.Attribute{
		Key: key, Label: in.Label, Help: in.Help, Type: in.Type, Visibility: in.Visibility, Multiple: in.Multiple, Required: in.Required,
		Unit: in.Unit, Currency: in.Currency, ShowInLists: in.ShowInLists, Retired: in.Retired, Options: options,
	}, in.Merge)
}

// addAttribute handles POST /api/v1/admin/attribute-groups/{group}/attributes.
//
// @Summary      Create an attribute
// @Description  Adds an attribute to a group (#3156): text, long_text, whole_number, number, money, yes_no, date, choice, email, phone, link, person or connection. Its key is made from its name and never changes. A name that looks like one in use is answered 409 with the names, and accepted with new set.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        group  path  string          true  "The group's key"
// @Param        body   body  AttributeInput  true  "The attribute"
// @Success      200  {object}  attribute.Attribute
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  AlikeAnswer
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups/{group}/attributes [post]
func (a *API) addAttribute(r *http.Request, who project.Actor) (any, error) {
	return a.saveIn(r, who, "")
}

// saveAttribute handles PUT /api/v1/admin/attribute-groups/{group}/attributes/{attribute}.
//
// @Summary      Change an attribute
// @Description  Changes an attribute and its options (#3156). Its type stays while an item holds a value. An attribute or option is retired, never deleted: what holds it keeps it. merge moves every value of an option to another in the same step and removes the first, whose spellings then mean the other (#3519). A changed name that looks like one in use is answered 409 with the names, and accepted with new set. help is at most 300 characters and unit 20. An attribute made managers-only leaves the search index at once.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        group      path  string          true  "The group's key"
// @Param        attribute  path  string          true  "The attribute's key"
// @Param        body       body  AttributeInput  true  "The attribute"
// @Success      200  {object}  attribute.Attribute
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  AlikeAnswer
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups/{group}/attributes/{attribute} [put]
func (a *API) saveAttribute(r *http.Request, who project.Actor) (any, error) {
	return a.saveIn(r, who, r.PathValue("attribute"))
}

// MergeInput names the option that goes and the one that stays.
type MergeInput struct {
	From string `json:"from" example:"prio"`
	Into string `json:"into" example:"priority"`
}

// merge handles POST /api/v1/admin/attribute-groups/{group}/attributes/{attribute}/merge.
//
// @Summary      Merge two options
// @Description  Moves every value of one option to another and keeps the first's spellings as the other's aliases (#3156), so a later write of them means the one that stayed.
// @Tags         Attributes
// @Accept       json
// @Produce      json
// @Param        group      path  string      true  "The group's key"
// @Param        attribute  path  string      true  "The attribute's key"
// @Param        body       body  MergeInput  true  "The options"
// @Success      200  {object}  attribute.Attribute
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/attribute-groups/{group}/attributes/{attribute}/merge [post]
func (a *API) merge(r *http.Request, who project.Actor) (any, error) {
	var in MergeInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Attributes.Merge(r.Context(), attribute.Who(who), r.PathValue(groupParam)+"."+r.PathValue("attribute"), in.From, in.Into)
}
