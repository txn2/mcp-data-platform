// Package apibrowse lists the operations of a connected service or of an API
// catalog for a person, shows what one takes and returns to any depth, and
// calls it from the portal through the tool an assistant would use (#3424,
// #3425).
package apibrowse

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

// Op is one operation in a list.
type Op struct {
	ID      string `json:"operation_id" example:"get_order"`
	Spec    string `json:"spec,omitempty" example:"shop"`
	Method  string `json:"method" example:"GET"`
	Path    string `json:"path" example:"/orders/{order_id}"`
	Summary string `json:"summary,omitempty" example:"Reads one order with its lines"`
	// Topics are what the description files it under; it is listed under the
	// first.
	Topics []string `json:"topics" example:"Orders"`
	// Reads is false for an operation that changes data.
	Reads      bool `json:"reads"`
	Deprecated bool `json:"deprecated,omitempty"`

	description string
}

// Part is a part of a description that could not be read.
type Part struct {
	Name string `json:"name" example:"returns"`
	// Reason is for administrators.
	Reason string `json:"reason,omitempty" example:"It is not a valid OpenAPI description."`
}

// Service is what a list is made from: only what the caller may see.
type Service struct {
	Ops []Op
	// More reports operations the caller may not use, never how many.
	More   bool
	Unread []Part
}

func fromREST(ops []apigateway.BrowsedOperation) []Op {
	out := make([]Op, len(ops))
	for i, op := range ops {
		out[i] = Op{
			ID: op.OperationID, Spec: op.Spec, Method: op.Method, Path: op.Path, Summary: op.Summary,
			Topics: topics(op.Tags), Reads: reads(op.Method), Deprecated: op.Deprecated, description: op.Description,
		}
	}
	return out
}

func fromGraphQL(ops []gqlschema.Operation, spec string) []Op {
	out := make([]Op, len(ops))
	for i, op := range ops {
		var under []string
		if len(op.Path) > 1 {
			under = op.Path[:1]
		}
		first, rest, _ := strings.Cut(op.Description, "\n")
		out[i] = Op{
			ID: op.ID, Spec: spec, Method: string(op.Kind), Path: op.Dotted(), Summary: first,
			Topics: topics(under), Reads: reads(string(op.Kind)), Deprecated: op.Deprecated, description: rest,
		}
	}
	return out
}

func topics(tags []string) []string {
	out := []string{}
	for _, t := range tags {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func reads(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == string(gqlschema.OperationQuery)
}

// Names of the filters.
const (
	filterGroup = "group"
	filterDo    = "do"
	filterTopic = "topic"

	doRead   = "read"
	doChange = "change"

	// groupSep is between the part and the topic in a value of filterGroup.
	groupSep = "|"
)

// groupOf is where an operation is listed: its part and its first topic.
func (o Op) groupOf() string {
	topic := ""
	if len(o.Topics) > 0 {
		topic = o.Topics[0]
	}
	return o.Spec + groupSep + topic
}

func (o Op) does() string {
	if o.Reads {
		return doRead
	}
	return doChange
}

func (o Op) text() []string {
	return append([]string{o.ID, o.Path, o.Summary, o.Spec, o.Method, o.description}, o.Topics...)
}

var operations = listquery.Memory[Op]{
	Text: Op.text,
	Filters: map[string]func(Op) []string{
		filterGroup: func(o Op) []string { return []string{o.groupOf()} },
		filterDo:    func(o Op) []string { return []string{o.does()} },
		filterTopic: func(o Op) []string { return o.Topics },
	},
	Labels:  map[string]func(string) string{filterGroup: func(v string) string { _, topic, _ := strings.Cut(v, groupSep); return topic }},
	Default: byPlace,
}

func byPlace(a, b Op) int {
	return cmp.Or(compareGroups(a.groupOf(), b.groupOf()), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method), cmp.Compare(a.ID, b.ID))
}

// compareGroups orders the parts by name, and in each what has no topic last.
func compareGroups(a, b string) int {
	specA, topicA, _ := strings.Cut(a, groupSep)
	specB, topicB, _ := strings.Cut(b, groupSep)
	if n := cmp.Compare(specA, specB); n != 0 {
		return n
	}
	if (topicA == "") != (topicB == "") {
		return cmp.Compare(topicB, topicA)
	}
	return cmp.Or(cmp.Compare(strings.ToLower(topicA), strings.ToLower(topicB)), cmp.Compare(topicA, topicB))
}

// List is a page of operations.
type List struct {
	Items []Op `json:"items"`
	listquery.Counts
	// Groups are the topics the operations that fit are listed under, in the
	// order of the page.
	Groups []Group `json:"groups"`
	// Reads and Changes count all operations, whatever the search is.
	Reads   int `json:"reads" example:"9"`
	Changes int `json:"changes" example:"8"`
	// More reports operations the caller may not use.
	More   bool   `json:"more_not_allowed"`
	Unread []Part `json:"unread"`
}

// Group is one topic of one part.
type Group struct {
	// Value is what the filter group takes.
	Value string `json:"value" example:"shop|Orders"`
	Spec  string `json:"spec,omitempty" example:"shop"`
	// Topic is empty for operations without one.
	Topic string `json:"topic" example:"Orders"`
	Count int    `json:"count" example:"5"`
}

// List answers a request for a page of operations.
func (s Service) List(req listquery.Request) List {
	out := List{Groups: []Group{}, More: s.More, Unread: s.Unread}
	if out.Unread == nil {
		out.Unread = []Part{}
	}
	out.Items, out.Counts = operations.Of(s.Ops, req)
	for _, v := range out.Filters[filterGroup] {
		spec, topic, _ := strings.Cut(v.Value, groupSep)
		out.Groups = append(out.Groups, Group{Value: v.Value, Spec: spec, Topic: topic, Count: v.Count})
	}
	slices.SortFunc(out.Groups, func(a, b Group) int { return compareGroups(a.Value, b.Value) })
	for _, o := range s.Ops {
		if o.Reads {
			out.Reads++
		}
	}
	out.Changes = len(s.Ops) - out.Reads
	return out
}

// Topic is a topic with a few of its operations, for a page where none is
// chosen yet.
type Topic struct {
	Name       string `json:"name" example:"Orders"`
	Count      int    `json:"count" example:"6"`
	Operations []Op   `json:"operations"`
}

// aFew is how many operations are named under a topic.
const aFew = 3

// Topics are all topics, those with the most operations first.
func (s Service) Topics() []Topic {
	at, out := map[string]int{}, []Topic{}
	ops := slices.Clone(s.Ops)
	slices.SortStableFunc(ops, byPlace)
	for _, o := range ops {
		for _, name := range o.Topics {
			i, ok := at[name]
			if !ok {
				i = len(out)
				at[name] = i
				out = append(out, Topic{Name: name, Operations: []Op{}})
			}
			out[i].Count++
			if len(out[i].Operations) < aFew {
				out[i].Operations = append(out[i].Operations, o)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Topic) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name)) })
	return out
}
