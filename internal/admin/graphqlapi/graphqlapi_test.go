package graphqlapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	graphqlkit "github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

const introspectionResult = `{"data":{"__schema":{
  "queryType": {"name": "Query"},
  "types": [
    {"kind": "OBJECT", "name": "Query", "fields": [
      {"name": "health", "args": [], "type": {"kind": "SCALAR", "name": "String"}, "isDeprecated": false}
    ]}
  ],
  "directives": []
}}}`

// endpoint starts a GraphQL endpoint whose introspection answer the test
// controls.
func endpoint(t *testing.T, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

// mount builds a toolkit against an endpoint and registers these routes.
func mount(t *testing.T, endpointURL string, mutable bool) (*http.ServeMux, *graphqlkit.Toolkit) {
	mux, tk, _ := mountAnnouncing(t, endpointURL, mutable)
	return mux, tk
}

// mountAnnouncing is mount with the stored-schema announcements recorded.
func mountAnnouncing(t *testing.T, endpointURL string, mutable bool) (*http.ServeMux, *graphqlkit.Toolkit, *[]string) {
	t.Helper()
	cfg, err := graphqlkit.ParseConfig(map[string]any{"endpoint_url": endpointURL})
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	cfg.ConnectionName = "gql"
	tk := graphqlkit.NewMulti(graphqlkit.MultiConfig{
		DefaultName: "gql", Instances: map[string]graphqlkit.Config{"gql": cfg},
	})
	mux := http.NewServeMux()
	announced := &[]string{}
	Register(mux, Config{
		Toolkits:     func() []registry.Toolkit { return []registry.Toolkit{tk} },
		Mutable:      mutable,
		SchemaStored: func(kind, name string) { *announced = append(*announced, kind+"/"+name) },
	})
	return mux, tk, announced
}

// call issues one request against the mounted routes.
func call(t *testing.T, mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decodeInfo(t *testing.T, rec *httptest.ResponseRecorder) graphqlkit.SchemaInfo {
	t.Helper()
	var info graphqlkit.SchemaInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatalf("decoding: %v\n%s", err, rec.Body.String())
	}
	return info
}

func TestGetSchemaReportsWhatThePlatformHolds(t *testing.T) {
	server := endpoint(t, introspectionResult)
	mux, tk := mount(t, server.URL, true)
	if err := tk.RefreshSchema(context.Background(), "gql"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rec := call(t, mux, http.MethodGet, "/api/v1/admin/connection-instances/graphql/gql/schema", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	info := decodeInfo(t, rec)
	if info.Connection != "gql" || info.OperationCount != 1 || info.Hash == "" {
		t.Errorf("info = %+v", info)
	}
}

func TestGetSchemaOnAConnectionThisDeploymentDoesNotHold(t *testing.T) {
	server := endpoint(t, introspectionResult)
	mux, _ := mount(t, server.URL, true)
	rec := call(t, mux, http.MethodGet, "/api/v1/admin/connection-instances/graphql/absent/schema", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
}

// savedConnections is a graphqlkit.ConnectionStore holding connections
// another replica saved.
type savedConnections map[string]map[string]any

func (s savedConnections) GetConnection(_ context.Context, name string) (map[string]any, error) {
	cfg, ok := s[name]
	if !ok {
		return nil, graphqlkit.ErrConnectionNotFound
	}
	return cfg, nil
}

func TestTheSchemaRoutesFindAConnectionAnotherReplicaSaved(t *testing.T) {
	server := endpoint(t, introspectionResult)
	mux, tk := mount(t, server.URL, true)
	tk.SetConnectionStore(savedConnections{"saved": {"endpoint_url": server.URL}, "reread": {"endpoint_url": server.URL}})

	rec := call(t, mux, http.MethodGet, "/api/v1/admin/connection-instances/graphql/saved/schema", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", rec.Code, rec.Body)
	}
	if info := decodeInfo(t, rec); info.Connection != "saved" || info.OperationCount != 1 {
		t.Errorf("info = %+v", info)
	}
	rec = call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/reread/refresh-schema", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh status = %d: %s", rec.Code, rec.Body)
	}
}

func TestRefreshWithNoBodyReadsTheEndpoint(t *testing.T) {
	server := endpoint(t, introspectionResult)
	mux, _ := mount(t, server.URL, true)

	rec := call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	info := decodeInfo(t, rec)
	if info.Source != graphqlkit.SchemaSourceIntrospection || info.OperationCount != 1 {
		t.Errorf("info = %+v", info)
	}
}

func TestRefreshWithABodyTakesTheBodyAsTheSchema(t *testing.T) {
	// An endpoint that refuses introspection is exactly why this path
	// exists.
	server := endpoint(t, `{"errors":[{"message":"introspection disabled"}]}`)
	mux, _ := mount(t, server.URL, true)
	sdl, err := os.ReadFile("../../../internal/gqlschema/testdata/flat.graphql")
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}

	rec := call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", string(sdl))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	info := decodeInfo(t, rec)
	if info.Source != graphqlkit.SchemaSourceUpload || info.OperationCount == 0 {
		t.Errorf("info = %+v", info)
	}
}

func TestRefreshAcceptsAnIntrospectionResultAsWellAsSDL(t *testing.T) {
	server := endpoint(t, `{"errors":[{"message":"introspection disabled"}]}`)
	mux, _ := mount(t, server.URL, true)
	rec := call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", introspectionResult)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	if info := decodeInfo(t, rec); info.OperationCount != 1 {
		t.Errorf("info = %+v", info)
	}
}

func TestRefreshSeparatesTheOperatorsInputFromTheUpstreamsFailure(t *testing.T) {
	server := endpoint(t, `{"errors":[{"message":"introspection disabled"}]}`)
	mux, _ := mount(t, server.URL, true)

	// The endpoint would not answer: that is the upstream's answer, and it
	// is recorded on the connection. The route reports the state it left,
	// the same shape GET .../schema answers, in a status no CDN replaces
	// (#1704).
	rec := call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", "")
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d; a refused re-read is reported as state", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type = %q; the state is the schema info, not a problem", ct)
	}
	if info := decodeInfo(t, rec); !strings.Contains(info.Error, "introspection disabled") {
		t.Errorf("info = %+v; the upstream's own words are the diagnosis", info)
	}
	get := call(t, mux, http.MethodGet, "/api/v1/admin/connection-instances/graphql/gql/schema", "")
	if get.Body.String() != rec.Body.String() {
		t.Errorf("the refresh answered %s and the read answers %s; one state, one shape", rec.Body, get.Body)
	}

	// A schema they supplied that does not parse is their input.
	rec = call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", "type Query {")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d; an unparseable upload is a 400", rec.Code)
	}
}

// TestAStoredSchemaIsAnnouncedToPeers: an upload and a re-read both replace
// the stored schema, and each is announced so the other replicas install it
// (#1676). A re-read the endpoint refused beside a held schema is recorded
// with it and announced too, so every replica reports it (#1703). An upload
// that did not parse, and a refusal on a connection holding no schema,
// stored nothing, and announce nothing.
func TestAStoredSchemaIsAnnouncedToPeers(t *testing.T) {
	server := endpoint(t, introspectionResult)
	mux, _, announced := mountAnnouncing(t, server.URL, true)
	sdl, err := os.ReadFile("../../../internal/gqlschema/testdata/flat.graphql")
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}

	call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", string(sdl))
	call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", "")
	call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", "type Query {")

	if got := *announced; len(got) != 2 || got[0] != "graphql/gql" || got[1] != "graphql/gql" {
		t.Errorf("announced = %v; want one announcement per stored schema and none for the refused upload", got)
	}

	refusing := endpoint(t, `{"errors":[{"message":"introspection disabled"}]}`)
	mux, _, announced = mountAnnouncing(t, refusing.URL, true)
	call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", "")
	if got := *announced; len(got) != 0 {
		t.Errorf("announced = %v; a refusal on a connection holding no schema stored nothing", got)
	}

	call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", string(sdl))
	call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", "")
	if got := *announced; len(got) != 2 {
		t.Errorf("announced = %v; want the upload and the refusal recorded beside it", got)
	}
}

func TestRefreshOnAConnectionThisDeploymentDoesNotHold(t *testing.T) {
	server := endpoint(t, introspectionResult)
	mux, _ := mount(t, server.URL, true)
	rec := call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/absent/refresh-schema", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestReadOnlyModeMountsTheReadRouteOnly(t *testing.T) {
	server := endpoint(t, introspectionResult)
	mux, _ := mount(t, server.URL, false)
	if rec := call(t, mux, http.MethodGet, "/api/v1/admin/connection-instances/graphql/gql/schema", ""); rec.Code == http.StatusNotFound {
		t.Error("the read route was not mounted")
	}
	// A refresh writes the schema to the store, and a file-configured
	// deployment has nowhere to put it.
	rec := call(t, mux, http.MethodPost, "/api/v1/admin/connection-instances/graphql/gql/refresh-schema", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d; the write route must not be mounted", rec.Code)
	}
}

func TestNothingIsMountedWithoutAToolkitSource(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, Config{Mutable: true})
	rec := call(t, mux, http.MethodGet, "/api/v1/admin/connection-instances/graphql/gql/schema", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestAToolkitOfAnotherKindIsSkipped(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, Config{
		Toolkits: func() []registry.Toolkit { return []registry.Toolkit{nil} },
		Mutable:  true,
	})
	rec := call(t, mux, http.MethodGet, "/api/v1/admin/connection-instances/graphql/gql/schema", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d", rec.Code)
	}
}

// keptUploads is who uploaded a schema, in memory.
type keptUploads map[string]string

func (k keptUploads) UploadedBy(_ context.Context, name string) (string, error) { return k[name], nil }

func (k keptUploads) SetUploadedBy(_ context.Context, name, _, by string) error {
	k[name] = by
	return nil
}

// An upload is compared before it is used, names what uses the operations it
// changes, and does not replace a schema it was not compared with (#3465).
func TestAnUploadIsComparedBeforeItIsUsed(t *testing.T) {
	server := endpoint(t, introspectionResult)
	_, tk := mount(t, server.URL, true)
	kept := keptUploads{}
	mux := http.NewServeMux()
	Register(mux, Config{
		Toolkits: func() []registry.Toolkit { return []registry.Toolkit{tk} }, Mutable: true, Uploads: kept,
		Author: func(context.Context) string { return "alex@example.com" },
		Uses: func(_ context.Context, _ string, ops []gqlschema.Operation) (map[string][]apichange.Caller, error) {
			out := map[string][]apichange.Caller{}
			for _, op := range ops {
				if op.ID == "query:notes" {
					out[op.ID] = []apichange.Caller{{Kind: apichange.CallerPrompt, ID: "p1", Name: "Notes"}}
				}
			}
			return out, nil
		},
	})
	const base = "/api/v1/admin/connection-instances/graphql/gql/"
	decode := func(rec *httptest.ResponseRecorder, into any) {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}
	var first SchemaView
	decode(call(t, mux, http.MethodPost, base+"refresh-schema", "type Query { notes: String old: String }\ntype Mutation { add: String }"), &first)
	if first.UploadedBy != "alex@example.com" || first.Reads != 2 || first.Changes != 1 || !first.CanChange || !first.Difference.First {
		t.Errorf("view = %+v", first)
	}

	const next = "type Query { notes(from: String!): String fresh: String }\ntype Mutation { add: String }"
	var checked Checked
	decode(call(t, mux, http.MethodPost, base+"schema/check", next), &checked)
	d := checked.Difference
	if checked.Held != first.Hash || checked.Operations != 3 || d.Totals != (DifferenceTotal{Removed: 1, Changed: 1, Added: 1, InUse: 1}) ||
		d.Changed[0].Name != "notes" || len(d.Changed[0].UsedBy) != 1 || d.Changed[0].What[0] != "“from” is new and needed" {
		t.Errorf("checked = %+v, difference = %+v", checked, d)
	}
	var now SchemaView
	decode(call(t, mux, http.MethodGet, base+"schema", ""), &now)
	if now.Hash != first.Hash {
		t.Error("a check changed the schema in use")
	}
	var uses Uses
	decode(call(t, mux, http.MethodGet, base+"used-by", ""), &uses)
	if len(uses.Operations) != 1 || uses.Operations[0].Operation != "query:notes" {
		t.Errorf("uses = %+v", uses)
	}

	decode(call(t, mux, http.MethodPost, base+"refresh-schema?held="+checked.Held, next), &now)
	rec := call(t, mux, http.MethodPost, base+"refresh-schema?held="+checked.Held, "type Query { other: String }")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "alex@example.com changed the schema in the meantime") {
		t.Errorf("an upload compared with another schema answered %d: %s", rec.Code, rec.Body)
	}
	rec = call(t, mux, http.MethodPost, base+"schema/check", "openapi: 3.0.0\npaths: {}")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "OpenAPI description") {
		t.Errorf("an OpenAPI description answered %d: %s", rec.Code, rec.Body)
	}
	rec = call(t, mux, http.MethodPost, base+"schema/check", strings.Repeat(" ", maxSchemaUploadBytes+1))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a schema over the limit answered %d", rec.Code)
	}
}
