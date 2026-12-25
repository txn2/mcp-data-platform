// Package apireference shows the routes of the portal itself to a person who
// writes a program that talks to it (#3460): for whom each one is, what it
// takes and returns, and a name that a link can hold. It reads the document
// that is built into the server, so it describes the version that runs.
package apireference

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/apibrowse"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/swagger2"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

// For whom an operation is.
const (
	Everyone       = "everyone"
	AnyoneWithLink = "link"
	Administrators = "administrators"
)

// Where the page can try an operation.
const (
	tryHere   = "here"
	tryInAPIs = "apis"
	tryNot    = "no"
)

const (
	under    = "/api/v1"
	doRead   = "read"
	doChange = "change"

	// groupSep is between the audience and the topic in a value of filterGroup.
	groupSep = "|"
)

// Operation is one operation in the list.
type Operation struct {
	// Name is short, stays the same as long as the method and the path do, and
	// can stand in a link.
	Name    string `json:"name" example:"get.portal.assets._id"`
	Method  string `json:"method" example:"GET"`
	Path    string `json:"path" example:"/portal/assets/{id}"`
	Summary string `json:"summary" example:"Get asset"`
	// Topic is what it is listed under.
	Topic string `json:"topic" example:"Assets"`
	// For is who may call it.
	For string `json:"for" enums:"everyone,link,administrators" example:"everyone"`
	// Callback marks an operation a sign-in service opens, not a program.
	Callback bool `json:"callback,omitempty"`
	Reads    bool `json:"reads"`
	// Try is where the page can try it: here, with the sign-in of the person;
	// apis, on the page APIs, because it takes only a key or a token; or no.
	Try string `json:"try" enums:"here,apis,no" example:"here"`

	description string
	pattern     *regexp.Regexp
	source      *apigateway.OperationSource
}

// Reference is the operations of one document.
type Reference struct{ ops []Operation }

// Read reads a Swagger 2.0 document.
func Read(document string) (*Reference, error) {
	converted, err := swagger2.Convert(document)
	if err != nil {
		return nil, fmt.Errorf("converting the description of the portal's routes: %w", err)
	}
	sources, err := apigateway.SpecSources(converted, "", under)
	if err != nil {
		return nil, fmt.Errorf("reading the description of the portal's routes: %w", err)
	}
	out := &Reference{ops: make([]Operation, len(sources))}
	for i := range sources {
		out.ops[i] = operationOf(&sources[i])
	}
	return out, nil
}

var (
	value     = regexp.MustCompile(`\{([^}/]+)\}`)
	quoted    = regexp.MustCompile(`\\\{[^}/]+\\\}`)
	gatewayed = "/gateway/"
)

func operationOf(src *apigateway.OperationSource) Operation {
	path := strings.TrimPrefix(src.Path, under)
	op := Operation{
		Method: src.Method, Path: path, Summary: src.Summary, Reads: src.Method == http.MethodGet || src.Method == http.MethodHead,
		Name:        strings.ToLower(src.Method) + strings.ReplaceAll(value.ReplaceAllString(path, "_$1"), "/", "."),
		For:         audience(src, path),
		description: src.Description, source: src,
		pattern: regexp.MustCompile("(?i)^" + quoted.ReplaceAllString(regexp.QuoteMeta(path), "[^/]+") + "$"),
	}
	if len(src.Tags) > 0 {
		op.Topic = src.Tags[0]
	}
	op.Callback = op.For == AnyoneWithLink && strings.HasSuffix(path, "/callback")
	switch {
	case op.For == AnyoneWithLink:
		op.Try = tryNot
	case strings.HasPrefix(path, gatewayed):
		op.Try = tryInAPIs
	default:
		op.Try = tryHere
	}
	return op
}

// audience is for whom an operation is: one that names no way to sign in is
// open to who has the link, and the routes of the administration are for
// administrators.
func audience(src *apigateway.OperationSource, path string) string {
	switch {
	case src.Document.Security == nil || len(*src.Document.Security) == 0:
		return AnyoneWithLink
	case strings.HasPrefix(path, "/admin/"):
		return Administrators
	}
	return Everyone
}

func (o Operation) group() string { return o.For + groupSep + o.Topic }

func (o Operation) does() string {
	if o.Reads {
		return doRead
	}
	return doChange
}

// Names of the filters.
const (
	filterGroup = "group"
	filterDo    = "do"
	filterFor   = "for"
)

var operations = listquery.Memory[Operation]{
	Text: func(o Operation) []string { return []string{o.Summary, o.description, o.Path, o.Topic, o.Method} },
	Filters: map[string]func(Operation) []string{
		filterGroup: func(o Operation) []string { return []string{o.group()} },
		filterDo:    func(o Operation) []string { return []string{o.does()} },
		filterFor:   func(o Operation) []string { return []string{o.For} },
	},
	Labels:  map[string]func(string) string{filterGroup: func(v string) string { _, topic, _ := strings.Cut(v, groupSep); return topic }},
	Default: byPlace,
}

var audiences = []string{Everyone, AnyoneWithLink, Administrators}

func compareGroups(a, b string) int {
	forA, topicA, _ := strings.Cut(a, groupSep)
	forB, topicB, _ := strings.Cut(b, groupSep)
	return cmp.Or(cmp.Compare(slices.Index(audiences, forA), slices.Index(audiences, forB)), cmp.Compare(strings.ToLower(topicA), strings.ToLower(topicB)))
}

func byPlace(a, b Operation) int {
	return cmp.Or(compareGroups(a.group(), b.group()), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
}

// List is a page of operations.
type List struct {
	Operations []Operation `json:"operations"`
	listquery.Counts
	// Groups are the topics the operations that fit are listed under, in the
	// order of the page.
	Groups []Group `json:"groups"`
	// Reads and Changes count all operations, whatever the search is.
	Reads   int `json:"reads" example:"416"`
	Changes int `json:"changes" example:"384"`
}

// Group is one topic for one audience.
type Group struct {
	// Value is what the filter group takes, and what a link to a topic holds.
	Value string `json:"value" example:"everyone|Assets"`
	For   string `json:"for" enums:"everyone,link,administrators" example:"everyone"`
	Topic string `json:"topic" example:"Assets"`
	Count int    `json:"count" example:"21"`
}

// addressed is the path in a word of a search, "" when the word is none. A
// whole address, as a person copies it, is read without its server.
func addressed(word string) string {
	u, err := url.Parse(word)
	if err != nil || (!strings.HasPrefix(word, "/") && u.Host == "") {
		return ""
	}
	return strings.TrimPrefix(u.Path, under)
}

// notNamed is the rank of an operation that a path does not name.
const notNamed = 1 << 20

// rank puts the operations that a path names first: the one written the same,
// then those with values in the places for them, the fewest places first.
func (o Operation) rank(path string) int {
	switch {
	case path == "":
		return notNamed
	case strings.EqualFold(o.Path, path):
		return 0
	case o.pattern.MatchString(path):
		return 1 + strings.Count(o.Path, "{")
	}
	return notNamed
}

// asked splits a search into its words and the path in it.
func asked(q string) (words, path string) {
	var rest []string
	for word := range strings.FieldsSeq(q) {
		if at := addressed(word); at != "" && path == "" {
			path = at
			continue
		}
		rest = append(rest, word)
	}
	return strings.Join(rest, " "), path
}

// at is the operations with path in theirs, and the groups with one that path
// names.
func (r *Reference) at(path string) (ops []Operation, named map[string]bool) {
	named = map[string]bool{}
	for _, o := range r.ops {
		hit := o.rank(path) < notNamed
		if hit || strings.Contains(strings.ToLower(o.Path), strings.ToLower(path)) {
			ops, named[o.group()] = append(ops, o), named[o.group()] || hit
		}
	}
	return ops, named
}

// List answers a request for a page of operations.
func (r *Reference) List(req listquery.Request) List {
	words, path := asked(req.Query)
	req.Query = words
	list, ops, first := operations, r.ops, map[string]bool{}
	if path != "" {
		ops, first = r.at(path)
		list.Default = func(a, b Operation) int { return cmp.Or(cmp.Compare(a.rank(path), b.rank(path)), byPlace(a, b)) }
	}
	out := List{Groups: []Group{}}
	out.Operations, out.Counts = list.Of(ops, req)
	out.All = len(r.ops)
	for _, v := range out.Filters[filterGroup] {
		who, topic, _ := strings.Cut(v.Value, groupSep)
		out.Groups = append(out.Groups, Group{Value: v.Value, For: who, Topic: topic, Count: v.Count})
	}
	slices.SortFunc(out.Groups, func(a, b Group) int {
		if first[a.Value] != first[b.Value] {
			if first[a.Value] {
				return -1
			}
			return 1
		}
		return compareGroups(a.Value, b.Value)
	})
	for _, o := range r.ops {
		if o.Reads {
			out.Reads++
		}
	}
	out.Changes = len(r.ops) - out.Reads
	return out
}

// Detail is one operation: for whom it is, what it takes and what comes back.
type Detail struct {
	Operation
	Description string                `json:"description,omitempty"`
	Parameters  []apibrowse.Parameter `json:"parameters"`
	Body        *apibrowse.Body       `json:"body,omitempty"`
	Responses   []apibrowse.Response  `json:"responses"`
	Shapes      apibrowse.Shapes      `json:"shapes" swaggertype:"object"`
}

func (r *Reference) find(name string) *Operation {
	for i := range r.ops {
		if r.ops[i].Name == name {
			return &r.ops[i]
		}
	}
	return nil
}
