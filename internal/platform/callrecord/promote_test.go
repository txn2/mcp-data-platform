package callrecord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// promoteStore is a catalog holding one record, which the promoter reads,
// updates, and reads back.
type promoteStore struct {
	Store
	rec       *Record
	promotion *Promotion
	rejection *Rejection
	getErr    error
}

func (p *promoteStore) Get(context.Context, Scope) (*Record, error) {
	if p.getErr != nil {
		return nil, p.getErr
	}
	copied := *p.rec
	return &copied, nil
}

func (p *promoteStore) Promote(_ context.Context, _ string, pr Promotion) error {
	p.promotion = &pr
	p.rec.PromotedURN = pr.URN
	p.rec.PromotedBy = pr.Actor
	return nil
}

func (p *promoteStore) Reject(_ context.Context, _ string, r Rejection) error {
	p.rejection = &r
	at := time.Now()
	p.rec.RejectedAt = &at
	p.rec.RejectedBy = r.Actor
	p.rec.RejectionNote = r.Note
	return nil
}

func (*promoteStore) Locked(_ context.Context, _ string, fn func() error) error { return fn() }

func (p *promoteStore) Reopen(context.Context, string) error {
	p.rec.PromotedURN, p.rec.PromotedBy, p.rec.PromotedAt = "", "", nil
	p.rec.RejectedAt, p.rec.RejectedBy, p.rec.RejectionNote = nil, "", ""
	return nil
}

// queryWriter stands in for the catalog curated-query write path.
type queryWriter struct {
	datasetURNs []string
	name        string
	sql         string
	description string
	err         error
	removed     []string
	held        []string
}

func (q *queryWriter) RemoveCuratedQuery(_ context.Context, _ []string, name, sql string) error {
	q.removed = append(q.removed, name+": "+sql)
	return q.err
}

func (q *queryWriter) HeldDatasets(context.Context, []string) ([]string, error) { return q.held, q.err }

func (q *queryWriter) CreateCuratedQuery(_ context.Context, datasetURNs []string, name, sql, description string) (string, error) {
	q.datasetURNs, q.name, q.sql, q.description = datasetURNs, name, sql, description
	if q.err != nil {
		return "", q.err
	}
	return "urn:li:query:abc", nil
}

// exampleWriter stands in for the API catalog's example store.
type exampleWriter struct {
	saved   Example
	deleted string
}

func (e *exampleWriter) DeleteExample(_ context.Context, id string) error {
	e.deleted = id
	return nil
}

func (e *exampleWriter) SaveExample(_ context.Context, ex Example) (string, error) {
	e.saved = ex
	return "example-1", nil
}

func satisfiedSQL() *Record {
	return &Record{
		ID:         "call-1",
		Kind:       KindSQL,
		Outcome:    OutcomeSatisfied,
		Purpose:    "Revenue by region for the board deck.",
		Statement:  "SELECT region, SUM(amount) FROM sales.orders GROUP BY region",
		SessionID:  "dps_abc",
		ReuseCount: 2,
		Targets: []string{
			"urn:li:dataset:(urn:li:dataPlatform:trino,sales.orders,PROD)",
			"urn:li:dataset:(urn:li:dataPlatform:trino,sales.regions,PROD)",
		},
	}
}

func TestPromoteQueryCarriesEveryDatasetItReads(t *testing.T) {
	t.Parallel()

	store := &promoteStore{rec: satisfiedSQL()}
	writer := &queryWriter{}
	promoter := NewPromoter(store, writer, nil)

	got, err := promoter.Promote(context.Background(), Scope{ID: "call-1"}, "reviewer@example.com", Publishing{})
	if err != nil {
		t.Fatalf("Promote: %v", err)
	}

	// A query that joins two tables belongs to both, and the catalog write
	// accepts the set.
	if len(writer.datasetURNs) != 2 {
		t.Errorf("dataset URNs = %v, want both targets", writer.datasetURNs)
	}
	if writer.name != "Revenue by region for the board deck." {
		t.Errorf("name = %q, want the stated purpose", writer.name)
	}
	if !strings.Contains(writer.description, "dps_abc") {
		t.Errorf("description %q must lead back to the session that produced it", writer.description)
	}
	if !strings.Contains(writer.description, "2 later session") {
		t.Errorf("description %q must carry the reuse a reviewer weighed", writer.description)
	}
	if got.PromotedURN != "urn:li:query:abc" || store.promotion.Actor != "reviewer@example.com" {
		t.Errorf("promotion not recorded on the record: %+v", got)
	}
}

func TestPromoteAPICallBecomesAnExample(t *testing.T) {
	t.Parallel()

	store := &promoteStore{rec: &Record{
		ID: "call-2", Kind: KindAPI, Outcome: OutcomeSatisfied,
		Purpose: "Listing open orders.", Connection: "acme-crm",
		Method: "GET", Path: "/v1/orders", OperationID: "listOrders",
	}}
	examples := &exampleWriter{}
	promoter := NewPromoter(store, nil, examples)

	if _, err := promoter.Promote(context.Background(), Scope{ID: "call-2"}, "reviewer@example.com", Publishing{}); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if examples.saved.OperationID != "listOrders" || examples.saved.Connection != "acme-crm" {
		t.Errorf("example not saved against its endpoint: %+v", examples.saved)
	}
	if examples.saved.CallRecordID != "call-2" {
		t.Error("an example must lead back to the call it was promoted from")
	}
}

func TestPromoteRefusesARecordThatAnsweredNothing(t *testing.T) {
	t.Parallel()

	store := &promoteStore{rec: &Record{ID: "call-3", Kind: KindSQL, Outcome: OutcomeRan}}
	promoter := NewPromoter(store, &queryWriter{}, nil)

	_, err := promoter.Promote(context.Background(), Scope{ID: "call-3"}, "reviewer@example.com", Publishing{})
	if !errors.Is(err, ErrNotPromotable) {
		t.Errorf("err = %v, want ErrNotPromotable", err)
	}
}

func TestPromoteRefusesWithNowhereToPromoteTo(t *testing.T) {
	t.Parallel()

	// A deployment with no catalog must refuse rather than report a promotion
	// that persisted nothing.
	store := &promoteStore{rec: satisfiedSQL()}
	promoter := NewPromoter(store, nil, nil)

	_, err := promoter.Promote(context.Background(), Scope{ID: "call-1"}, "reviewer@example.com", Publishing{})
	if !errors.Is(err, ErrNoPromotionTarget) {
		t.Errorf("err = %v, want ErrNoPromotionTarget", err)
	}
	if store.promotion != nil {
		t.Error("a refused promotion must not be recorded on the record")
	}
}

func TestPromoteLeavesTheRecordAloneWhenTheWriteFails(t *testing.T) {
	t.Parallel()

	store := &promoteStore{rec: satisfiedSQL()}
	promoter := NewPromoter(store, &queryWriter{err: errors.New("catalog down")}, nil)

	if _, err := promoter.Promote(context.Background(), Scope{ID: "call-1"}, "reviewer@example.com", Publishing{}); err == nil {
		t.Fatal("expected the write failure to surface")
	}
	if store.promotion != nil {
		t.Error("a record must not be marked promoted when nothing was written")
	}
}

func TestPromoteRefusesAStatementItNoLongerHas(t *testing.T) {
	t.Parallel()

	// Audit parameter policy can drop a statement. Promoting the record would
	// create a catalog query with no query in it.
	rec := satisfiedSQL()
	rec.Statement = ""
	promoter := NewPromoter(&promoteStore{rec: rec}, &queryWriter{}, nil)

	_, err := promoter.Promote(context.Background(), Scope{ID: "call-1"}, "reviewer@example.com", Publishing{})
	if !errors.Is(err, ErrNotPromotable) {
		t.Errorf("err = %v, want ErrNotPromotable", err)
	}
}

func TestRejectRecordsTheDecision(t *testing.T) {
	t.Parallel()

	store := &promoteStore{rec: satisfiedSQL()}
	promoter := NewPromoter(store, &queryWriter{}, nil)

	got, err := promoter.Reject(context.Background(), Scope{ID: "call-1"}, "reviewer@example.com", "Superseded by the revenue view.")
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if store.rejection == nil || store.rejection.Note == "" {
		t.Fatalf("rejection not recorded: %+v", store.rejection)
	}
	// A declined record must stop being offered, which is what the queue reads.
	if got.Promotable() {
		t.Error("a declined record must not still be promotable")
	}
}

func TestPromotedNameFallsBackToWhatWasAddressed(t *testing.T) {
	t.Parallel()

	if got := PromotedName(Record{Purpose: "  Revenue.  "}); got != "Revenue." {
		t.Errorf("name = %q, want the trimmed purpose", got)
	}
	if got := PromotedName(Record{OperationID: "listOrders"}); got != "listOrders" {
		t.Errorf("name = %q, want the operation id", got)
	}
	if got := PromotedName(Record{Kind: KindGraphQL, Method: "QUERY", Path: "orders"}); got != "QUERY orders" {
		t.Errorf("name = %q, want what the query read", got)
	}
	// The path of a request has the values it was made with.
	made := Record{Kind: KindAPI, Method: "GET", Path: "/v1/orders/10482", ToolName: "api_invoke_endpoint", Connection: "shop"}
	if got := PromotedName(made); got != "api_invoke_endpoint on shop" {
		t.Errorf("name = %q, want none of the path", got)
	}
	made.Targets = orderTargets
	if got := PromotedName(made); got != "getOrder" {
		t.Errorf("name = %q, want the operation the path matched", got)
	}
	if got := PromotedName(Record{ToolName: "trino_query", Connection: "acme"}); got != "trino_query on acme" {
		t.Errorf("name = %q, want the tool and connection", got)
	}
	// A catalog list is unreadable when an entry is a paragraph.
	long := PromotedName(Record{Purpose: strings.Repeat("a", 400)})
	if len([]rune(long)) != maxPromotedNameLen {
		t.Errorf("a long purpose must be cut to %d runes, got %d", maxPromotedNameLen, len([]rune(long)))
	}
}

func TestPromoteReportsAnUnreadableRecord(t *testing.T) {
	t.Parallel()

	promoter := NewPromoter(&promoteStore{getErr: ErrNotFound}, &queryWriter{}, nil)
	if _, err := promoter.Promote(context.Background(), Scope{ID: "gone"}, "reviewer@example.com", Publishing{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if _, err := promoter.Reject(context.Background(), Scope{ID: "gone"}, "reviewer@example.com", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestDecisionCanBeTakenBackAndNamesWhoDecidedFirst(t *testing.T) {
	t.Parallel()
	ctx, scope := context.Background(), Scope{ID: "call-1"}
	store, writer := &promoteStore{rec: satisfiedSQL()}, &queryWriter{}
	p := NewPromoter(store, writer, nil)

	if _, err := p.Unpublish(ctx, scope); !errors.Is(err, ErrNotPublished) {
		t.Errorf("Unpublish of a waiting call = %v", err)
	}
	if _, err := p.PutBack(ctx, scope); !errors.Is(err, ErrNotDeclined) {
		t.Errorf("PutBack of a waiting call = %v", err)
	}
	if _, err := p.Promote(ctx, scope, "dana@example.com", Publishing{}); err != nil {
		t.Fatal(err)
	}
	var decided *DecidedError
	if _, err := p.Reject(ctx, scope, "sam@example.com", "no"); !errors.As(err, &decided) || decided.By != "dana@example.com" || decided.Review != ReviewPublished {
		t.Errorf("a second decision = %v", err)
	}
	rec, err := p.Unpublish(ctx, scope)
	if err != nil || rec.Review() != ReviewWaiting || len(writer.removed) != 1 || !strings.Contains(writer.removed[0], "SELECT region") {
		t.Errorf("Unpublish = %+v, %v, removed %v", rec, err, writer.removed)
	}
	if _, err := p.Reject(ctx, scope, "sam@example.com", strings.Repeat("ü", MaxNote+1)); !errors.Is(err, ErrNoteTooLong) {
		t.Errorf("a long note = %v", err)
	}
	if _, err := p.Reject(ctx, scope, "sam@example.com", strings.Repeat("ü", MaxNote)); err != nil {
		t.Errorf("a note of the whole length = %v", err)
	}
	if rec, err = p.PutBack(ctx, scope); err != nil || rec.Review() != ReviewWaiting || rec.RejectionNote != "" {
		t.Errorf("PutBack = %+v, %v", rec, err)
	}
	writer.err = errors.New("catalog down")
	store.rec.PromotedURN = "x"
	if _, err := p.Unpublish(ctx, scope); err == nil || store.rec.PromotedURN == "" {
		t.Errorf("a failed removal must leave the call published: %v", err)
	}
}

// A person takes back what they decided on their own call, and an administrator
// takes back any decision.
func TestADecisionIsTakenBackByWhoMadeItOrAnAdministrator(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	own, all := Scope{ID: "call-1", UserID: "u-ann"}, Scope{ID: "call-1"}
	store := &promoteStore{rec: satisfiedSQL()}
	store.rec.UserID, store.rec.UserEmail = "u-ann", "ann@example.com"
	p := NewPromoter(store, &queryWriter{}, nil)

	steps := []struct {
		name string
		do   func(by string) (*Record, error)
		back func(context.Context, Scope) (*Record, error)
	}{
		{"declined", func(by string) (*Record, error) { return p.Reject(ctx, all, by, "") }, p.PutBack},
		{"published", func(by string) (*Record, error) { return p.Promote(ctx, all, by, Publishing{}) }, p.Unpublish},
	}
	for _, s := range steps {
		for _, by := range []string{"alex@example.com", ""} {
			rec, err := s.do(by)
			if err != nil {
				t.Fatal(err)
			}
			if own.MayTakeBack(*rec) || !all.MayTakeBack(*rec) {
				t.Errorf("%s by %q: who may take it back is wrong", s.name, by)
			}
			if _, err := s.back(ctx, own); !errors.Is(err, ErrNotYours) || store.rec.Review() != s.name {
				t.Errorf("%s by %q, taken back by its person = %v, now %s", s.name, by, err, store.rec.Review())
			}
			if rec, err := s.back(ctx, all); err != nil || rec.Review() != ReviewWaiting || own.MayTakeBack(*rec) {
				t.Errorf("%s by %q, taken back by an administrator = %v", s.name, by, err)
			}
		}
		for _, by := range []string{"Ann@example.com", "u-ann"} {
			if _, err := s.do(by); err != nil {
				t.Fatal(err)
			}
			if rec, err := s.back(ctx, own); err != nil || rec.Review() != ReviewWaiting {
				t.Errorf("%s by %q themselves, taken back = %v", s.name, by, err)
			}
		}
	}
}

func TestAnExampleNeedsAnOperation(t *testing.T) {
	t.Parallel()
	ctx, scope := context.Background(), Scope{ID: "call-2"}
	store := &promoteStore{rec: &Record{ID: "call-2", Kind: KindAPI, Outcome: OutcomeSatisfied, Method: "GET", Path: "/v1/orders", Targets: []string{"api:crm:GET /v1/orders"}}}
	examples := &exampleWriter{}
	p := NewPromoter(store, nil, examples)
	if _, err := p.Promote(ctx, scope, "a", Publishing{}); !errors.Is(err, ErrNotDescribed) {
		t.Errorf("Promote of a request nothing describes = %v", err)
	}
	if _, blocked, _ := p.Reads(ctx, *store.rec); blocked != BlockedNotDescribed {
		t.Errorf("blocked = %q", blocked)
	}
	store.rec.Targets = append(store.rec.Targets, "mcp:dataset:(api,crm,listOrders)")
	if _, err := p.Promote(ctx, scope, "a", Publishing{}); err != nil || examples.saved.OperationID != "listOrders" {
		t.Errorf("Promote = %v, saved %+v", err, examples.saved)
	}
	if _, err := p.Unpublish(ctx, scope); err != nil || examples.deleted != "call-2" {
		t.Errorf("Unpublish = %v, deleted %q", err, examples.deleted)
	}
}

func TestReads_SaysWhyACallCannotBePublished(t *testing.T) {
	t.Parallel()
	w := &queryWriter{}
	for name, tt := range map[string]struct {
		change func(*Record)
		held   []string
		want   string
	}{
		"held":             {held: []string{"mcp:dataset:(trino,w,a.b.c)"}},
		"none held":        {want: BlockedNotInCatalog},
		"reads no table":   {change: func(r *Record) { r.Targets = nil }, want: BlockedReadsNothing},
		"not kept":         {change: func(r *Record) { r.ArgumentsNotKept = true }, want: BlockedNotKept},
		"request, nowhere": {change: func(r *Record) { r.Kind = KindAPI }, want: BlockedNoCatalog},
	} {
		rec := *satisfiedSQL()
		if tt.change != nil {
			tt.change(&rec)
		}
		w.held = tt.held
		if _, got, err := NewPromoter(nil, w, nil).Reads(context.Background(), rec); err != nil || got != tt.want {
			t.Errorf("%s: blocked = %q, %v, want %q", name, got, err, tt.want)
		}
	}
	graph := satisfiedSQL()
	graph.Kind = KindGraphQL
	if graph.Promotable() || graph.Review() != ReviewNever {
		t.Error("a GraphQL call must not wait for review")
	}
}

func TestWriteActionError_NamesWhoDecided(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	if !WriteActionError(w, fmt.Errorf("x: %w", &DecidedError{Review: ReviewDeclined, By: "sam@example.com", At: time.Unix(10, 0)})) || w.Code != 409 {
		t.Fatalf("status %d", w.Code)
	}
	var got Decided
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.DecidedBy != "sam@example.com" || got.DecidedAt == nil || got.Review != ReviewDeclined {
		t.Errorf("body %s", w.Body)
	}
	for err, want := range map[error]int{ErrNotFound: 404, ErrNoteTooLong: 400, ErrNotPublished: 409, ErrNoPromotionTarget: 409, errors.New("x"): 500} {
		w := httptest.NewRecorder()
		if !WriteActionError(w, err) || w.Code != want {
			t.Errorf("%v answered %d, want %d", err, w.Code, want)
		}
	}
	if WriteActionError(w, nil) {
		t.Error("no error is not answered")
	}
}

// orderTargets is how a request made by its path alone names its operation.
var orderTargets = []string{catalog.DatasetRef("api", "shop", "getOrder").String()}

// TestPromotePublishesWhatARequestSentOnlyWhenAsked: the values go with the
// example when the person who publishes it says so, and nothing that may hold
// one goes otherwise.
func TestPromotePublishesWhatARequestSentOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, operation string
		targets         []string
		with            bool
		published, sent string
	}{
		{"with its values", "getOrder", nil, true, "/orders/10482", `{"call":"call-1"}`},
		{"without them", "getOrder", nil, false, "", ""},
		{"made by its path, with its values", "", orderTargets, true, "/orders/10482", `{"call":"call-1"}`},
		{"made by its path, without them", "", orderTargets, false, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := &promoteStore{rec: &Record{
				ID: "call-1", Kind: KindAPI, Outcome: OutcomeSatisfied, Connection: "shop",
				OperationID: tc.operation, Targets: tc.targets, Method: "GET", Path: "/orders/10482",
			}}
			examples := &exampleWriter{}
			promoter := NewPromoter(store, nil, examples)
			promoter.Sent = func(_ context.Context, rec Record) (string, json.RawMessage, error) {
				return rec.Path, json.RawMessage(`{"call":"` + rec.ID + `"}`), nil
			}
			if _, err := promoter.Promote(context.Background(), Scope{ID: "call-1"}, "sam@example.com", Publishing{WithValues: tc.with}); err != nil {
				t.Fatalf("Promote: %v", err)
			}
			if examples.saved.Name != "getOrder" || examples.saved.OperationID != "getOrder" {
				t.Errorf("named %q on %q", examples.saved.Name, examples.saved.OperationID)
			}
			if examples.saved.Path != tc.published || string(examples.saved.Sent) != tc.sent {
				t.Errorf("published path %q and values %q", examples.saved.Path, examples.saved.Sent)
			}
		})
	}
}

// TestPromoteStopsWhenItCannotReadWhatWasSent: nothing is published in place of
// what the person agreed to.
func TestPromoteStopsWhenItCannotReadWhatWasSent(t *testing.T) {
	t.Parallel()
	store := &promoteStore{rec: &Record{ID: "call-1", Kind: KindAPI, Outcome: OutcomeSatisfied, OperationID: "getOrder"}}
	examples := &exampleWriter{}
	promoter := NewPromoter(store, nil, examples)
	promoter.Sent = func(context.Context, Record) (string, json.RawMessage, error) { return "", nil, errors.New("down") }
	if _, err := promoter.Promote(context.Background(), Scope{ID: "call-1"}, "sam@example.com", Publishing{WithValues: true}); err == nil {
		t.Error("published without the values")
	}
	if store.promotion != nil || examples.saved.OperationID != "" {
		t.Error("something was written")
	}
}
