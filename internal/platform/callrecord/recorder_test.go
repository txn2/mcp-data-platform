package callrecord

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// fakeStore records what the recorder asked of the catalog.
type fakeStore struct {
	Store
	inserted  []Record
	credited  []Record
	insertErr error
	creditErr error
}

func (f *fakeStore) Insert(_ context.Context, r Record) error {
	f.inserted = append(f.inserted, r)
	return f.insertErr
}

func (f *fakeStore) CreditReuse(_ context.Context, r Record) (int, error) {
	f.credited = append(f.credited, r)
	return 0, f.creditErr
}

// fakeAudit stands in for the audit store the recorder decorates.
type fakeAudit struct {
	logged []audit.Event
	err    error
	closed bool
}

func (f *fakeAudit) Log(_ context.Context, ev audit.Event) error {
	f.logged = append(f.logged, ev)
	return f.err
}

func (*fakeAudit) Query(context.Context, audit.QueryFilter) ([]audit.Event, error) {
	return nil, nil
}

func (f *fakeAudit) Close() error {
	f.closed = true
	return nil
}

// testURN is the URN builder the recorder is given: a stand-in for the
// platform's connection-aware one.
// testURN stands in for the platform's builder. It puts the connection KIND in
// the platform segment, which is what the real one resolves it from, so a test
// asserting on a target is asserting the kind reached the builder (#1384).
func testURN(connectionKind, _, catalog, schema, table string) string {
	return "urn:li:dataset:(urn:li:dataPlatform:" + connectionKind + "," + catalog + "." + schema + "." + table + ",PROD)"
}

func TestRecorderCatalogsAQuery(t *testing.T) {
	t.Parallel()

	inner, store := &fakeAudit{}, &fakeStore{}
	rec := NewRecorder(inner, store, testURN, Exclusion{})

	err := rec.Log(context.Background(), audit.Event{
		ID:         "evt-1",
		Timestamp:  time.Now(),
		ToolName:   "trino_query",
		Connection: "acme",
		Purpose:    "Sizing Q3 revenue by region.",
		UserID:     "u1",
		SessionID:  "dps_abc",
		Success:    true,
		DurationMS: 143,
		Parameters: map[string]any{
			"sql": "SELECT region FROM iceberg.sales.orders JOIN iceberg.sales.regions ON true",
		},
	})
	if err != nil {
		t.Fatalf("Log: %v", err)
	}

	if len(inner.logged) != 1 {
		t.Fatalf("the audit row must still be written, got %d", len(inner.logged))
	}
	if len(store.inserted) != 1 {
		t.Fatalf("expected one record, got %d", len(store.inserted))
	}
	got := store.inserted[0]
	if got.Kind != KindSQL || got.EventID != "evt-1" || got.Purpose == "" {
		t.Errorf("record not built from the event: %+v", got)
	}
	// Both tables a join reads are targets: this is what supersession and the
	// per-table enrichment both key on.
	if len(got.Targets) != 2 {
		t.Errorf("targets = %v, want both joined tables", got.Targets)
	}
	if len(store.credited) != 1 {
		t.Error("a recorded call must be offered for reuse crediting")
	}
}

func TestRecorderCatalogsAnAPICall(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})

	if err := rec.Log(context.Background(), audit.Event{
		ID:         "evt-2",
		ToolName:   "api_invoke_endpoint",
		Connection: "acme-crm",
		Success:    true,
		Parameters: map[string]any{"method": "get", "path": "/v1/orders", "operation_id": "listOrders"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	got := store.inserted[0]
	if got.Kind != KindAPI || got.Method != "GET" || got.Path != "/v1/orders" {
		t.Errorf("api record not built from the event: %+v", got)
	}
	if len(got.Targets) != 1 || got.Targets[0] != "api:acme-crm:listOrders" {
		t.Errorf("targets = %v, want the endpoint identity", got.Targets)
	}
}

// TestRecorderNamesNoResourceWhenArgumentsAreNotKept: a call on a connection
// that does not keep what callers send is cataloged as its operation, with the
// time, sizes and outcome of any other, and no target: the values that tell two
// calls apart are not there to compare (#3183).
func TestRecorderNamesNoResourceWhenArgumentsAreNotKept(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		params   map[string]any
		path, op string
	}{
		"an operation of the catalog": {
			params: map[string]any{
				"method": "POST", "path": "/v1/projects/{project}/translate", "operation_id": "translateText",
				"path_params": callargs.Marker, "body": callargs.Marker,
			},
			path: "/v1/projects/{project}/translate", op: "translateText",
		},
		"a path nothing matches": {
			params: map[string]any{"method": "POST", "path": callargs.Marker, "body": callargs.Marker},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{},
				WithOperationRefs(func(context.Context, string, string, string, string) string { return "mcp:dataset:(api,x,y)" }))
			if err := rec.Log(context.Background(), audit.Event{
				ID: "evt-3", ToolName: "api_invoke_endpoint", Connection: "translate", Success: true,
				Purpose: "Translating the notice.", ResponseChars: 42, Parameters: tc.params, ArgumentsNotKept: true,
			}); err != nil {
				t.Fatalf("Log: %v", err)
			}
			got := store.inserted[0]
			if !got.ArgumentsNotKept || got.Method != "POST" || got.Path != tc.path || got.OperationID != tc.op {
				t.Errorf("record = %+v", got)
			}
			if len(got.Targets) != 0 || got.ResponseChars != 42 {
				t.Errorf("targets = %v, response chars = %d", got.Targets, got.ResponseChars)
			}
			if strings.Contains(IndexText(got), callargs.Marker) {
				t.Errorf("the index text carries the marker: %q", IndexText(got))
			}
		})
	}
}

// TestRecorderKeepsTheFilesSent: what the gateway reports a call sent is on its
// record, and a call that reports none, or something else there, has none
// (#3201).
func TestRecorderKeepsTheFilesSent(t *testing.T) {
	t.Parallel()
	sent := []requestbody.Sent{{Part: "document", Reference: "mcp:resource:r1", Version: 3, Size: 4, SHA256: "ab"}}
	for name, tc := range map[string]struct {
		result any
		want   []requestbody.Sent
	}{
		"as reported":   {map[string]any{requestbody.AuditKey: sent}, sent},
		"another fact":  {map[string]any{"pages_fetched": 2}, nil},
		"no result":     {nil, nil},
		"not a list":    {map[string]any{requestbody.AuditKey: "x"}, nil},
		"not even JSON": {map[string]any{requestbody.AuditKey: make(chan int)}, nil},
	} {
		store := &fakeStore{}
		rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})
		if err := rec.Log(context.Background(), audit.Event{
			ID: "evt-f", ToolName: "api_invoke_endpoint", Connection: "sign", Success: true,
			Parameters: map[string]any{"method": "POST", "path": "/envelopes", "result": tc.result},
		}); err != nil {
			t.Fatalf("Log: %v", err)
		}
		if got := store.inserted[0].FilesSent; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: files sent = %+v, want %+v", name, got, tc.want)
		}
	}
}

// TestRecorderResolvesPathParamsIntoTheTarget proves the arguments an audit row
// kept reach the target, so two calls that addressed different resources
// through one endpoint are two targets (#1352). Both argument shapes are
// exercised: the typed map a toolkit declares and the map a JSON round trip
// leaves behind.
func TestRecorderResolvesPathParamsIntoTheTarget(t *testing.T) {
	t.Parallel()

	const operation = "POST /admin/scripts/{id}/versions/{version}/approve"
	cases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{
			name: "typed map",
			params: map[string]any{
				"operation_id": operation, "method": "post",
				"path_params": map[string]string{"id": "script-a", "version": "3"},
			},
			want: "api:platform-admin:POST /admin/scripts/script-a/versions/3/approve",
		},
		{
			name: "json round trip",
			params: map[string]any{
				"operation_id": operation, "method": "post",
				"path_params": map[string]any{"id": "script-b", "version": "3"},
			},
			want: "api:platform-admin:POST /admin/scripts/script-b/versions/3/approve",
		},
		{
			name:   "no path params recorded",
			params: map[string]any{"operation_id": operation, "method": "post"},
			want:   "",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			store := &fakeStore{}
			rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})
			if err := rec.Log(context.Background(), audit.Event{
				ID: "evt-" + c.name, ToolName: "api_invoke_endpoint",
				Connection: "platform-admin", Success: true, Parameters: c.params,
			}); err != nil {
				t.Fatalf("Log: %v", err)
			}
			got := store.inserted[0].Targets
			if c.want == "" {
				if len(got) != 0 {
					t.Errorf("targets = %v, want none: an unresolved template names no resource", got)
				}
				return
			}
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("targets = %v, want [%s]", got, c.want)
			}
		})
	}
}

// TestRecorderTargetsCarryTheConnectionKind proves a recorded call's target
// names the platform the statement actually ran against (#1384). A Trino export
// over a connection whose name is also carried by an s3 connection recorded an
// s3 dataset URN, because the builder resolved the name alone; the kind is on
// the audit event this recorder reads, so it is passed rather than guessed.
func TestRecorderTargetsCarryTheConnectionKind(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})

	if err := rec.Log(context.Background(), audit.Event{
		ID: "evt-kind", ToolName: "trino_export", ToolkitKind: "trino",
		Connection: "acme", Success: true,
		Parameters: map[string]any{"sql": "SELECT * FROM warehouse.public.regions"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	want := "urn:li:dataset:(urn:li:dataPlatform:trino,warehouse.public.regions,PROD)"
	got := store.inserted[0].Targets
	if len(got) != 1 || got[0] != want {
		t.Errorf("targets = %v, want [%s]", got, want)
	}
}

func TestRecorderIgnoresEverythingElse(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})

	// Discovery, bookkeeping, and a call the platform minted no id for are all
	// outside the catalog: a record of them would be a record of nothing worth
	// running again, or one nothing could ever cite.
	for _, ev := range []audit.Event{
		{ID: "evt-3", ToolName: "trino_describe_table", Success: true},
		{ID: "evt-4", ToolName: "save_asset", Success: true},
		{ID: "", ToolName: "trino_query", Success: true},
	} {
		if err := rec.Log(context.Background(), ev); err != nil {
			t.Fatalf("Log: %v", err)
		}
	}
	if len(store.inserted) != 0 {
		t.Errorf("expected no records, got %+v", store.inserted)
	}
}

// A query answered with input requests ran nothing (#2586): the catalog keeps
// no record of it, as it keeps none of a call nobody could re-run.
func TestRecorderIgnoresACallThatRanNothing(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})
	if err := rec.Log(context.Background(), audit.Event{
		ID: "evt-ask", ToolName: "trino_query", Success: false, ErrorCategory: audit.CategoryInputRequired,
		Parameters: map[string]any{"sql": "SELECT 1"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}
	if len(store.inserted) != 0 {
		t.Errorf("expected no record, got %+v", store.inserted)
	}
}

func TestRecorderKeepsAFailedCall(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})

	if err := rec.Log(context.Background(), audit.Event{
		ID: "evt-5", ToolName: "trino_query", Success: false,
		ErrorMessage: "Table not found", Parameters: map[string]any{"sql": "SELECT 1 FROM nope"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	// A failed query is part of how an answer was reached, and the catalog is
	// where an agent sees that a correction followed it.
	if len(store.inserted) != 1 || store.inserted[0].Success {
		t.Fatalf("a failed call must still be cataloged, got %+v", store.inserted)
	}
	if len(store.credited) != 0 {
		t.Error("a failed call re-ran nothing and must not credit reuse")
	}
}

func TestRecorderNeverFailsTheAuditWrite(t *testing.T) {
	t.Parallel()

	// The catalog is derived from the audit log. Losing an entry costs a query
	// its place in the catalog; it must never cost the audit row.
	inner := &fakeAudit{err: errors.New("store down")}
	store := &fakeStore{insertErr: errors.New("catalog down")}
	rec := NewRecorder(inner, store, testURN, Exclusion{})

	err := rec.Log(context.Background(), audit.Event{
		ID: "evt-6", ToolName: "trino_query", Success: true,
		Parameters: map[string]any{"sql": "SELECT 1"},
	})
	if err == nil || !strings.Contains(err.Error(), "store down") {
		t.Errorf("the audit error must be returned unchanged, got %v", err)
	}
	if len(store.credited) != 0 {
		t.Error("a record that was not stored must not be credited")
	}
}

func TestRecorderWithoutACatalogIsTheAuditStore(t *testing.T) {
	t.Parallel()

	inner := &fakeAudit{}
	// A deployment with no database gets the audit store back unchanged rather
	// than a decorator that swallows every write into nothing.
	if got := NewRecorder(inner, nil, testURN, Exclusion{}); got != audit.Logger(inner) {
		t.Errorf("NewRecorder with no catalog = %T, want the audit store itself", got)
	}
}

func TestRecorderPassesThroughQueryAndClose(t *testing.T) {
	t.Parallel()

	inner := &fakeAudit{}
	rec := NewRecorder(inner, &fakeStore{}, testURN, Exclusion{})

	if _, err := rec.Query(context.Background(), audit.QueryFilter{}); err != nil {
		t.Errorf("Query: %v", err)
	}
	if err := rec.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if !inner.closed {
		t.Error("Close must reach the audit store, which owns the connection")
	}
}

func TestRecorderWithoutAURNBuilderStillRecords(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, nil, Exclusion{})

	if err := rec.Log(context.Background(), audit.Event{
		ID: "evt-7", ToolName: "trino_query", Success: true,
		Purpose: "Counting orders.", Parameters: map[string]any{"sql": "SELECT 1 FROM iceberg.sales.orders"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	// Without a URN builder a record carries no targets, which costs it
	// supersession and the per-table enrichment. It is still a record.
	got := store.inserted[0]
	if len(got.Targets) != 0 || got.Statement == "" {
		t.Errorf("record = %+v, want a statement and no targets", got)
	}
}

func TestKindForTool(t *testing.T) {
	t.Parallel()

	if KindForTool("trino_export") != KindSQL || KindForTool("api_export") != KindAPI {
		t.Error("the export tools produce records of their own kind")
	}
	if KindForTool("search") != "" {
		t.Error("discovery is not data access")
	}
}

func TestRecorderDoesNotCatalogAnExcludedPersona(t *testing.T) {
	t.Parallel()

	// The audit row is written and returned; only the catalog entry is
	// withheld. This is the whole of the exclusion: audit is the system of
	// record, and an automated system's traffic stays fully visible there.
	inner, store := &fakeAudit{}, &fakeStore{}
	rec := NewRecorder(inner, store, testURN, NewExclusion([]string{"ingest-service"}))

	if err := rec.Log(context.Background(), audit.Event{
		ID:         "evt-excluded",
		ToolName:   "api_invoke_endpoint",
		Connection: "acme-crm",
		Persona:    "ingest-service",
		UserID:     "apikey:ingest",
		Success:    true,
		Parameters: map[string]any{"method": "get", "path": "/v1/orders/4821"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	if len(inner.logged) != 1 {
		t.Fatalf("the audit row must still be written, got %d", len(inner.logged))
	}
	if got := inner.logged[0]; got.ID != "evt-excluded" || got.Persona != "ingest-service" {
		t.Errorf("the audit event reached the store altered: %+v", got)
	}
	if len(store.inserted) != 0 {
		t.Errorf("an excluded persona's call must not be cataloged, got %+v", store.inserted)
	}
	if len(store.credited) != 0 {
		t.Errorf("a call that was never cataloged credits nothing, got %+v", store.credited)
	}
}

func TestRecorderDoesNotCatalogAManagedScriptRun(t *testing.T) {
	t.Parallel()

	// A run presents the persona of the person who wrote the script, so the
	// persona exclusion cannot name it (#1624). The source can: the run is
	// audited in full and cataloged not at all.
	inner, store := &fakeAudit{}, &fakeStore{}
	rec := NewRecorder(inner, store, testURN, NewExclusion(nil))

	if err := rec.Log(context.Background(), audit.Event{
		ID:         "evt-run",
		ToolName:   "api_invoke_endpoint",
		Connection: "acme-weather",
		Persona:    "admin",
		UserID:     script.PrincipalPrefix + "acme-dc-weather-watch",
		Source:     middleware.SourceScript,
		Success:    true,
		Parameters: map[string]any{"method": "get", "path": "/v1/gridpoints/forecast"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	if len(inner.logged) != 1 || inner.logged[0].ID != "evt-run" {
		t.Fatalf("a run's call must still be audited, got %+v", inner.logged)
	}
	if len(store.inserted) != 0 {
		t.Errorf("a managed script run's call must not be cataloged, got %+v", store.inserted)
	}
}

func TestRecorderCatalogsAPersonsCallInAScriptAuthorsPersona(t *testing.T) {
	t.Parallel()

	// The rule is by how the call arrived, not by who the script's author is:
	// the same persona in an ordinary session is cataloged as it always was.
	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, NewExclusion(nil))

	if err := rec.Log(context.Background(), audit.Event{
		ID:         "evt-person",
		ToolName:   "trino_query",
		Connection: "acme",
		Persona:    "admin",
		UserID:     "user:sarah",
		Source:     middleware.SourceMCP,
		Success:    true,
		Parameters: map[string]any{"sql": "SELECT 1"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	if len(store.inserted) != 1 {
		t.Fatalf("expected one record, got %d", len(store.inserted))
	}
}

func TestRecorderCatalogsEveryOtherPersona(t *testing.T) {
	t.Parallel()

	// The exclusion is about who called, not about which tool: the same tool
	// the excluded persona called is cataloged for an ordinary caller.
	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, NewExclusion([]string{"ingest-service"}))

	if err := rec.Log(context.Background(), audit.Event{
		ID:         "evt-ordinary",
		ToolName:   "api_invoke_endpoint",
		Connection: "acme-crm",
		Persona:    "data-engineer",
		Success:    true,
		Parameters: map[string]any{"method": "get", "path": "/v1/orders/4821"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	if len(store.inserted) != 1 {
		t.Fatalf("expected one record, got %d", len(store.inserted))
	}
	if got := store.inserted[0].Persona; got != "data-engineer" {
		t.Errorf("persona = %q, want data-engineer", got)
	}
}

func TestRecorderExcludesNothingWhenNothingIsDeclared(t *testing.T) {
	t.Parallel()

	// A deployment that configures nothing catalogs exactly what it catalogs
	// today, including a call carrying no persona at all.
	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, NewExclusion(nil))

	if err := rec.Log(context.Background(), audit.Event{
		ID:         "evt-nopersona",
		ToolName:   "trino_query",
		Connection: "acme",
		Success:    true,
		Parameters: map[string]any{"sql": "SELECT 1"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	if len(store.inserted) != 1 {
		t.Fatalf("expected one record, got %d", len(store.inserted))
	}
}

func TestRecorderCatalogsAGraphQLCall(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})

	const document = `query Read($urn: String!) { dataset(urn: $urn) { urn name } }`
	if err := rec.Log(context.Background(), audit.Event{
		ID:         "evt-gql",
		ToolName:   "graphql_query",
		Connection: "erp",
		Success:    true,
		Parameters: map[string]any{"query": document, "operation_name": "Read"},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}

	got := store.inserted[0]
	if got.Kind != KindGraphQL {
		t.Errorf("kind = %q", got.Kind)
	}
	// The document is the statement: it is what a reader re-runs, the way
	// a SQL record's statement is.
	if got.Statement != document {
		t.Errorf("statement = %q", got.Statement)
	}
	// The operation kind is the method, because QUERY and MUTATION are
	// what say whether the call only read.
	if got.Method != "QUERY" || got.Path != "/dataset" || got.OperationID != "Read" {
		t.Errorf("record = %+v", got)
	}
	if len(got.Targets) != 1 || got.Targets[0] != "graphql:erp:dataset" {
		t.Errorf("targets = %v", got.Targets)
	}
}

func TestRecorderCatalogsAGraphQLMutationAndAMultiFieldDocument(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})

	if err := rec.Log(context.Background(), audit.Event{
		ID: "evt-m", ToolName: "graphql_export", Connection: "erp", Success: true,
		Parameters: map[string]any{"query": `mutation { retire(urn: "u") }`},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}
	if got := store.inserted[0]; got.Method != "MUTATION" {
		t.Errorf("method = %q", got.Method)
	}

	if err := rec.Log(context.Background(), audit.Event{
		ID: "evt-two", ToolName: "graphql_query", Connection: "erp", Success: true,
		Parameters: map[string]any{"query": `{ a { x } b { y } }`},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}
	got := store.inserted[1]
	// A document that reached two fields has no single path, and both are
	// targets.
	if got.Path != "" {
		t.Errorf("path = %q; a multi-field document names no one path", got.Path)
	}
	if len(got.Targets) != 2 {
		t.Errorf("targets = %v", got.Targets)
	}
}

func TestRecorderCatalogsAGraphQLCallItCannotParse(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{})

	// A deployment that redacts parameters, or a document the audit row
	// truncated, still produces a record: the purpose, the connection and
	// the outcome are worth having on their own.
	if err := rec.Log(context.Background(), audit.Event{
		ID: "evt-bad", ToolName: "graphql_query", Connection: "erp", Success: true,
		Parameters: map[string]any{},
	}); err != nil {
		t.Fatalf("Log: %v", err)
	}
	got := store.inserted[0]
	if got.Kind != KindGraphQL || got.Connection != "erp" {
		t.Errorf("record = %+v", got)
	}
	if got.Method != "" || len(got.Targets) != 0 {
		t.Errorf("record = %+v; nothing was inferred from a document that is not there", got)
	}
}

// TestRecorderCompletesAPartlyQualifiedName is #2384: a statement naming
// schema.table or a bare table hands the builder what it named, and the
// builder completes it from the connection's configured catalog and schema.
// A part the builder cannot complete names no dataset and is left out.
func TestRecorderCompletesAPartlyQualifiedName(t *testing.T) {
	t.Parallel()

	var asked [][3]string
	completing := func(_, connection, catalog, schema, table string) string {
		asked = append(asked, [3]string{catalog, schema, table})
		if connection != "acme" {
			return ""
		}
		catalog, schema = cmp.Or(catalog, "iceberg"), cmp.Or(schema, "sales")
		return "mcp:dataset:(trino,acme," + catalog + "." + schema + "." + table + ")"
	}
	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, completing, Exclusion{})
	for _, ev := range []audit.Event{
		{
			ID: "e1", ToolName: "trino_query", Connection: "acme", Success: true,
			Parameters: map[string]any{"sql": "SELECT * FROM sales.orders JOIN regions ON true"},
		},
		{
			ID: "e2", ToolName: "trino_query", Connection: "unknown", Success: true,
			Parameters: map[string]any{"sql": "SELECT * FROM sales.orders"},
		},
	} {
		if err := rec.Log(context.Background(), ev); err != nil {
			t.Fatalf("Log: %v", err)
		}
	}

	want := []string{"mcp:dataset:(trino,acme,iceberg.sales.orders)", "mcp:dataset:(trino,acme,iceberg.sales.regions)"}
	if got := store.inserted[0].Targets; !slices.Equal(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
	if got := store.inserted[1].Targets; len(got) != 0 {
		t.Errorf("a connection the builder cannot resolve named targets %v, want none", got)
	}
	if asked[0] != [3]string{"", "sales", "orders"} || asked[1] != [3]string{"", "", "regions"} {
		t.Errorf("the builder was asked %v, want the parts the statement named", asked)
	}
}

// TestRecorderAddsTheOperationDatasetToAnAPICall is #2384's second criterion:
// an api call's targets carry the catalog dataset of the operation it
// addressed, beside its resource target, so a lookup by the dataset's
// reference finds it; a call with no resource target gets neither.
func TestRecorderAddsTheOperationDatasetToAnAPICall(t *testing.T) {
	t.Parallel()

	var asked []string
	opRef := func(_ context.Context, connection, method, path, operationID string) string {
		asked = append(asked, connection+" "+method+" "+path+" "+operationID)
		op := operationID
		if op == "" && path == "/v1/orders/7" {
			op = "getOrder"
		}
		if op == "" {
			return ""
		}
		return "mcp:dataset:(api," + connection + "," + op + ")"
	}
	store := &fakeStore{}
	rec := NewRecorder(&fakeAudit{}, store, testURN, Exclusion{}, WithOperationRefs(opRef))
	for _, params := range []map[string]any{
		{"operation_id": "listOrders"},
		{"method": "get", "path": "/v1/orders/7"},
		{"method": "get", "path": "/v1/unmatched"},
		{"operation_id": "getOrder_{id}"}, // a template no path value resolved
	} {
		if err := rec.Log(context.Background(), audit.Event{
			ID: "e", ToolName: "api_invoke_endpoint", Connection: "crm", Success: true, Parameters: params,
		}); err != nil {
			t.Fatalf("Log: %v", err)
		}
	}

	wants := [][]string{
		{"api:crm:listOrders", "mcp:dataset:(api,crm,listOrders)"},
		{"api:crm:GET /v1/orders/7", "mcp:dataset:(api,crm,getOrder)"},
		{"api:crm:GET /v1/unmatched"},
		{},
	}
	for i, want := range wants {
		if got := store.inserted[i].Targets; !slices.Equal(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Errorf("call %d: targets = %v, want %v", i, got, want)
		}
	}
	if len(asked) != 3 {
		t.Errorf("the builder was asked %d times (%v), want once per call with a resource target", len(asked), asked)
	}
}

// TestRecorderCatalogsABatchOnceItIsWritten: a batch that is written again
// after an error is cataloged once, by the Follow of each of its events (#3700).
func TestRecorderCatalogsABatchOnceItIsWritten(t *testing.T) {
	inner, store := &fakeAudit{}, &fakeStore{}
	r := NewRecorder(inner, store, testURN, Exclusion{})
	events := []audit.Event{
		{ID: "evt_1", ToolName: "trino_query", Success: true, Parameters: map[string]any{"sql": "SELECT 1"}},
		{ID: "evt_2", ToolName: "manage_resource", Success: true},
	}
	for range 2 {
		if err := audit.LogBatch(context.Background(), r, events); err != nil {
			t.Fatal(err)
		}
	}
	if len(store.inserted) != 0 {
		t.Fatalf("a batch was cataloged before its writer said it is written: %+v", store.inserted)
	}
	for _, e := range events {
		audit.Follow(context.Background(), r, e)
	}
	if len(store.inserted) != 1 || store.inserted[0].EventID != "evt_1" {
		t.Errorf("cataloged = %+v, want evt_1 once", store.inserted)
	}
}
