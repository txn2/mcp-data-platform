package apicatalogs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

func graphql(text string) apicatalog.SpecEntry {
	return apicatalog.SpecEntry{SpecFormat: apicatalog.FormatGraphQL, Content: text}
}

const petOpenAPI = `openapi: 3.0.3
info: {title: Pets, version: "1"}
paths:
  /pets:
    get: {operationId: petsList, responses: {"200": {description: ok}}}
`

// Two GraphQL schemas are compared by their operations, and a schema that takes
// the place of an OpenAPI description shares nothing with it.
func TestReport_GraphQL(t *testing.T) {
	was := graphql("type Query { customer(id: ID!): String order(id: ID!): String }")
	next := graphql("type Query { customer(id: ID!, day: String): String invoice(id: ID!): String }")
	got, err := report(was, next)
	require.NoError(t, err)
	require.Len(t, got.Removed, 1)
	assert.Equal(t, "order", got.Removed[0].Path)
	require.Len(t, got.Added, 1)
	assert.Equal(t, "invoice", got.Added[0].Path)
	require.Len(t, got.Changed, 1)
	assert.Equal(t, "customer", got.Changed[0].Path)
	assert.NotEmpty(t, got.Changed[0].Parts)

	pets := apicatalog.SpecEntry{Content: petOpenAPI}
	got, err = report(pets, next)
	require.NoError(t, err)
	assert.Equal(t, "petsList", got.Removed[0].ID)
	assert.Len(t, got.Added, 2)

	got, err = report(graphql("not a schema"), next)
	require.NoError(t, err)
	assert.Empty(t, got.Removed)
	assert.Len(t, got.Added, 2, "of a text that cannot be read, everything is new")
}

func TestDetect(t *testing.T) {
	for text, want := range map[string]string{
		"\ufeff <definitions/>":          apicatalog.FormatWSDL,
		`{"openapi":"3.0.3"}`:            apicatalog.FormatOpenAPI,
		"# mine\nswagger: '2.0'\n":       apicatalog.FormatOpenAPI,
		"# mine\ntype Query { a: Int }":  apicatalog.FormatGraphQL,
		"nothing that anybody would say": apicatalog.FormatOpenAPI,
	} {
		assert.Equal(t, want, Detect(text), text)
	}
}

func TestKindOf(t *testing.T) {
	assert.Equal(t, WSDL, kindOf(apicatalog.FormatWSDL, true), "a WSDL is converted too, and still one")
	assert.Equal(t, Swagger, kindOf(apicatalog.FormatOpenAPI, true))
	assert.Equal(t, OpenAPI, kindOf(apicatalog.FormatOpenAPI, false))
}

// The example of a description is an address to call, or only a path where the
// description names no complete one. What identifies a caller is not in it.
func TestFactsOf_Example(t *testing.T) {
	const from = "https://vendor.example/docs/openapi.yaml"
	for name, c := range map[string]struct{ servers, paths, source, method, url string }{
		"no server":            {"", "/a: {get: {responses: {default: {description: ok}}}}", from, "GET", ""},
		"a complete one":       {`servers: [{url: "https://me:pw@api.example/v1/?key=x#y"}]`, "/a: {get: {responses: {default: {description: ok}}}}", "", "GET", "https://api.example/v1/a"},
		"with variables":       {`servers: [{url: "https://{region}.api.example", variables: {region: {default: eu}}}]`, "/a: {get: {responses: {default: {description: ok}}}}", "", "GET", "https://eu.api.example/a"},
		"relative to its file": {`servers: [{url: "/v2"}]`, "/a: {get: {responses: {default: {description: ok}}}}", from, "GET", "https://vendor.example/v2/a"},
		"relative to nothing":  {`servers: [{url: "/v2"}]`, "/a: {get: {responses: {default: {description: ok}}}}", "", "GET", ""},
		"nothing that reads":   {`servers: [{url: "https://api.example"}]`, "/a: {delete: {responses: {default: {description: ok}}}, post: {responses: {default: {description: ok}}}}", "", "DELETE", "https://api.example/a"},
	} {
		text := "openapi: 3.1.0\ninfo: {title: '" + strings.Repeat("a", maxTitle+1) + "', version: '1'}\n" + c.servers + "\npaths:\n  " + c.paths + "\n"
		got := FactsOf(apicatalog.SpecEntry{Content: text, SourceURL: c.source})
		require.NotNil(t, got.Example, name)
		assert.Equal(t, Example{Method: c.method, URL: c.url, Path: "/a"}, *got.Example, name)
		assert.Equal(t, "OpenAPI 3.1", got.Format)
		assert.Equal(t, strings.Repeat("a", maxTitle-1)+"…", got.Title)
	}
	assert.Nil(t, FactsOf(apicatalog.SpecEntry{Content: "openapi: 3.0.3\ninfo: {title: A, version: '1'}\npaths: {}\n"}).Example)
	assert.Equal(t, Facts{Format: labels[GraphQL]}, FactsOf(graphql("type Query { a: Int }")))
}

// Why an address was not read is said in words, and never with an address
// inside the network.
func TestNotOpened(t *testing.T) {
	for name, c := range map[string]struct {
		err    error
		status int
		says   string
	}{
		"too large":        {fmt.Errorf("reading: %w", apicatalog.ErrTooLarge), http.StatusRequestEntityTooLarge, "larger than 10 MB"},
		"refused there":    {fmt.Errorf("status 404: %w", apicatalog.ErrUpstream), http.StatusServiceUnavailable, "The server responded with 404 Not Found. Check the URL"},
		"not https":        {fmt.Errorf("opening the address: %w: scheme must be https", apicatalog.ErrSSRFBlocked), http.StatusBadRequest, "Enter a URL that starts with https://."},
		"inside":           {fmt.Errorf("opening the address: %w: 10.0.0.7", apicatalog.ErrSSRFBlocked), http.StatusBadRequest, "not allowed to open URLs in the internal network"},
		"no such name":     {errors.Join(apicatalog.ErrSSRFBlocked, &net.DNSError{Name: "db.internal"}), http.StatusServiceUnavailable, "The URL did not respond. Check the URL, or upload a file."},
		"something else":   {errors.New("dial tcp 10.0.0.7:443"), http.StatusServiceUnavailable, "The URL did not respond. Check the URL, or upload a file."},
		"an odd status":    {fmt.Errorf("status 599: %w", apicatalog.ErrUpstream), http.StatusServiceUnavailable, "The server responded with 599. Check the URL"},
		"a look's failure": {fmt.Errorf("fetching the upstream of shop/default: status 503: %w", apicatalog.ErrUpstream), http.StatusServiceUnavailable, "The server responded with 503 Service Unavailable. Check the URL"},
	} {
		var no *RefusedError
		require.ErrorAs(t, notOpened(c.err), &no, name)
		assert.Equal(t, c.status, no.Status, name)
		assert.Contains(t, no.Error(), c.says, name)
		assert.NotContains(t, no.Error(), "10.0.0.7", name)
		assert.NotContains(t, no.Error(), "db.internal", name)
	}
}

func TestOpen_RefusesWhatIsTooLarge(t *testing.T) {
	s := &Service{Prepare: func(*apicatalog.SpecEntry) error { return errors.New("asked to read it") }}
	big := strings.Repeat("a", MaxText+1)
	for field, src := range map[string]Source{"file": {Content: big, File: true}, "content": {Content: big}, "url": {URL: "https://x.example/" + strings.Repeat("a", maxURL)}} {
		_, err := s.open(context.Background(), src, "")
		var no *RefusedError
		require.ErrorAs(t, err, &no, field)
		assert.Equal(t, field, no.Field)
		assert.Contains(t, no.Text, map[string]string{"file": "10 MB", "content": "10 MB", "url": "2,000"}[field])
	}
	_, err := s.open(context.Background(), Source{Content: "x", File: true}, "")
	var no *RefusedError
	require.ErrorAs(t, err, &no)
	assert.Equal(t, []string{"file", "The API description could not be read. Asked to read it."}, []string{no.Field, no.Text})
}

// The texts have limits, and one that was over them before stays allowed.
func TestTheTextsHaveLimits(t *testing.T) {
	long := func(n int) string { return strings.Repeat("ü", n+1) }
	for field, c := range map[string]apicatalog.Catalog{
		"name": {DisplayName: long(maxName)}, "version": {DisplayName: "a", Version: long(maxVersion)}, "description": {DisplayName: "a", Description: long(maxDescription)},
	} {
		var no *RefusedError
		require.ErrorAs(t, check(apicatalog.Catalog{}, c), &no, field)
		assert.Equal(t, field, no.Field)
		require.NoError(t, check(c, c), field)
	}
	title, summary, path, on, address := long(maxTitle), long(maxSummary), "/"+strings.Repeat("a", maxTitle), true, "https://x.example/schema"
	for field, c := range map[string]struct {
		in    Settings
		entry apicatalog.SpecEntry
	}{
		"title": {in: Settings{Title: &title}}, "summary": {in: Settings{Summary: &summary}}, "base_path": {in: Settings{BasePath: &path}},
		"ask_first": {Settings{AskFirst: &on}, graphql("")}, "vendor_url": {Settings{VendorURL: &address}, graphql("")},
	} {
		_, err := c.in.apply(settled{}, c.entry)
		var no *RefusedError
		require.ErrorAs(t, err, &no, field)
		assert.Equal(t, field, no.Field)
	}
	_, err := Settings{Title: &title, Summary: &summary, BasePath: &path}.apply(settled{title: title, summary: summary, basePath: path}, apicatalog.SpecEntry{})
	assert.NoError(t, err)
}

// The state of a description is the first thing somebody has to act on.
func TestState(t *testing.T) {
	s := &Service{ByMeaning: true}
	for _, c := range []struct {
		search Search
		more   Description
		want   string
	}{
		{s.search(3, indexing{found: 3}), Description{}, Ready},
		{s.search(3, indexing{found: 1, job: "running", tries: 1, done: 2}), Description{}, SearchPreparing},
		{s.search(3, indexing{found: 1, job: "pending", tries: 2, failure: "no answer"}), Description{}, SearchPreparing},
		{s.search(3, indexing{found: 1, job: "pending"}), Description{}, SearchWaiting},
		{s.search(3, indexing{found: 1, job: "failed", tries: 5, failure: "no answer"}), Description{Waiting: &Waiting{}}, SearchFailed},
		{s.search(3, indexing{found: 1}), Description{Waiting: &Waiting{}, Looks: Looks{Error: "x"}}, ChangeWaits},
		{s.search(3, indexing{found: 1}), Description{Looks: Looks{Error: "x"}}, NotChecked},
	} {
		d := c.more
		d.Operations, d.Search = 3, c.search
		assert.Equal(t, c.want, d.state(), "%+v", c)
	}
	assert.Equal(t, NoOperations, Description{Search: Search{State: "ready"}}.state())
	assert.Equal(t, Search{State: "preparing", Done: 2}, s.search(3, indexing{found: 1, job: "running", tries: 1, done: 2}))
	assert.Equal(t, Search{State: "preparing", Done: 1, Tries: 2, Error: "no answer"}, s.search(3, indexing{found: 1, job: "pending", tries: 2, failure: "no answer"}))
	assert.Equal(t, Search{State: "off"}, (&Service{}).search(3, indexing{job: "failed", tries: 5, failure: "x"}))
}

func TestTheOrdersOfTheList(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	using := func(n int) []apicatalog.UsingConnection { return make([]apicatalog.UsingConnection, n) }
	items := []Catalog{
		{ID: "a", Name: "Shop 10", Version: "9", State: Ready, Operations: 1, Connections: using(2), AddedAt: day(3)},
		{ID: "b", Name: "shop 2", Version: "10", State: ChangeWaits, Operations: 3, Connections: using(0), AddedAt: day(1)},
		{ID: "c", Name: "Crm", Version: "1", State: SearchPreparing, Operations: 2, Connections: using(1), AddedAt: day(2)},
	}
	for sort, want := range map[string]string{
		"": "bca", "state": "bca", "name": "cba", "version": "cab", "operations": "acb", "connections": "bca", "added": "bca",
	} {
		got, _ := (&Service{}).catalogs().Of(items, listquery.Request{Sort: sort, Page: 1, PerPage: 9})
		var ids strings.Builder
		for _, c := range got {
			_, _ = ids.WriteString(c.ID)
		}
		assert.Equal(t, want, ids.String(), sort)
	}
}
