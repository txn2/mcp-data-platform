package platformfeedback

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/nojit/nojittest"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

func validImprovement() Post {
	return Post{
		Kind: KindImprovement, Tool: "manage_asset",
		Observed: "twelve calls to fetch and edit each asset in a collection",
		Proposal: "a bulk tag action on manage_asset taking a collection_id",
		Benefit:  "one call instead of twelve", BenefitKind: " Fewer_Calls ",
	}
}

// TestCheckKind: a block needs trying_to and blocked_by, an improvement needs
// observed, proposal and benefit, each refusal naming the field missing; the
// benefit kind is one of four, and an unknown kind is refused.
func TestCheckKind(t *testing.T) {
	for name, tc := range map[string]struct {
		post Post
		want string
	}{
		"blocked":           {validPost(), ""},
		"default kind":      {Post{TryingTo: "x", BlockedBy: "y"}, ""},
		"improvement":       {validImprovement(), ""},
		"no observed":       {Post{Kind: KindImprovement, Proposal: "p", Benefit: "b"}, "observed is required"},
		"no proposal":       {Post{Kind: KindImprovement, Observed: "o", Benefit: "b"}, "proposal is required"},
		"no benefit":        {Post{Kind: KindImprovement, Observed: "o", Proposal: "p"}, "benefit is required"},
		"bad benefit kind":  {Post{Kind: KindImprovement, Observed: "o", Proposal: "p", Benefit: "b", BenefitKind: "faster"}, "benefit_kind: one of possible"},
		"unknown kind":      {Post{Kind: "wish", TryingTo: "x", BlockedBy: "y"}, "kind: blocked or improvement"},
		"block of improver": {Post{Kind: KindBlocked, Observed: "o", Proposal: "p", Benefit: "b"}, "trying_to and blocked_by"},
		"long proposal":     {Post{Kind: KindImprovement, Observed: "o", Proposal: strings.Repeat("p", maxProposal+1), Benefit: "b"}, "proposal"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.post.normalized().check()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			var r *RefusedError
			if !errors.As(err, &r) || r.Code != CodeInvalid || !strings.Contains(r.Msg, tc.want) {
				t.Errorf("err = %v; want %s naming %q", err, CodeInvalid, tc.want)
			}
		})
	}
	if got := validImprovement().normalized(); got.BenefitKind != BenefitFewerCalls || got.Kind != KindImprovement {
		t.Errorf("normalized = %+v", got)
	}
	if got := (Post{}).normalized(); got.Kind != KindBlocked {
		t.Errorf("a post with no kind is %q, want blocked", got.Kind)
	}
}

// TestSubmit_AnImprovementIsStoredWithItsFields: an improvement is compared
// only against improvements, stored with its fields, and sent titled by its
// proposal with the fields in the body and data.
func TestSubmit_AnImprovementIsStoredWithItsFields(t *testing.T) {
	svc, mock, sender := wired(t, []float32{1, 0, 0})
	expectSettings(mock, Settings{Enabled: true, Recipients: notification.Routing{Channels: []string{"ops"}}})
	mock.ExpectQuery(qReportsSince).WillReturnRows(sqlmock.NewRows([]string{"s", "p"}).AddRow(0, 0))
	mock.ExpectQuery(qOpen).WithArgs(KindImprovement, candidatesLimit).WillReturnRows(openRows())
	mock.ExpectBegin()
	mock.ExpectExec(qCreate).WithArgs(sqlmock.AnyArg(), "", "", "manage_asset", "", sqlmock.AnyArg(), KindImprovement,
		"twelve calls to fetch and edit each asset in a collection", "a bulk tag action on manage_asset taking a collection_id",
		"one call instead of twelve", BenefitFewerCalls).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(qReport).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	res, err := svc.Submit(context.Background(), Caller{Persona: "analyst", SessionID: "dps_1"}, validImprovement())
	if err != nil {
		t.Fatal(err)
	}
	if res.Folded || res.Channels != 1 || len(sender.sent) != 1 {
		t.Fatalf("result = %+v, sends %d", res, len(sender.sent))
	}
	doc := sender.sent[0].Document
	if doc.Title != "Platform improvement: a bulk tag action on manage_asset taking a collection_id" ||
		!strings.Contains(doc.Body, "**Proposal:**") || strings.Contains(doc.Body, "**Trying to:**") {
		t.Errorf("document = %q / %q", doc.Title, doc.Body)
	}
	var data map[string]any
	if err := json.Unmarshal(doc.Data, &data); err != nil || data["kind"] != KindImprovement || data[fieldBenefitKind] != BenefitFewerCalls {
		t.Errorf("data = %s (%v)", doc.Data, err)
	}
	met(t, mock)
}

// TestSubmit_ARepeatOfAClosedPostIsAnswered: a near-duplicate of a post the
// operator shipped is refused naming the release, and of a declined one
// naming the reason, recorded as a refusal and never stored or sent; an open
// or planned one is folded.
func TestSubmit_ARepeatOfAClosedPostIsAnswered(t *testing.T) {
	p := validPost()
	for name, tc := range map[string]struct {
		status, release, reason string
		code, says              string
	}{
		"shipped":          {StatusDone, "v1.172.0", "", CodeShipped, "marked shipped in v1.172.0 (pfb_c)"},
		"shipped, no name": {StatusDone, "", "", CodeShipped, "marked shipped (pfb_c)"},
		"declined":         {StatusDeclined, "", "covered by the scope filter", CodeDeclined, "declined (pfb_c): covered by the scope filter"},
		"declined, no why": {StatusDeclined, "", "", CodeDeclined, "declined (pfb_c)"},
	} {
		t.Run(name, func(t *testing.T) {
			svc, mock, sender := wired(t, []float32{1, 0, 0})
			expectSettings(mock, Settings{Enabled: true, Recipients: notification.Routing{Channels: []string{"ops"}}})
			mock.ExpectQuery(qReportsSince).WillReturnRows(sqlmock.NewRows([]string{"s", "p"}).AddRow(0, 0))
			mock.ExpectQuery(qOpen).WithArgs(KindBlocked, candidatesLimit).WillReturnRows(
				openRows().AddRow("pfb_c", "other words", tc.status, tc.release, tc.reason, pq.Float32Array{1, 0, 0}))
			mock.ExpectExec(qRefusal).WithArgs(reasonClosed, "analyst").WillReturnResult(sqlmock.NewResult(1, 1))

			_, err := svc.Submit(context.Background(), Caller{Persona: "analyst"}, p)
			var r *RefusedError
			if !errors.As(err, &r) || r.Code != tc.code || !strings.Contains(r.Msg, tc.says) {
				t.Errorf("err = %v; want %s saying %q", err, tc.code, tc.says)
			}
			if len(sender.sent) != 0 {
				t.Error("a repeat of a closed post was sent")
			}
			met(t, mock)
		})
	}

	svc, mock, _ := wired(t, nil)
	expectSettings(mock, Settings{Enabled: true})
	mock.ExpectQuery(qReportsSince).WillReturnRows(sqlmock.NewRows([]string{"s", "p"}).AddRow(0, 0))
	mock.ExpectQuery(qOpen).WillReturnRows(openRows().AddRow("pfb_p", p.text(), StatusPlanned, "", "", nil))
	mock.ExpectBegin()
	mock.ExpectQuery(qCount).WithArgs("pfb_p").WillReturnRows(sqlmock.NewRows([]string{"report_count"}).AddRow(2))
	mock.ExpectExec(qReport).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if res, err := svc.Submit(context.Background(), Caller{Persona: "analyst"}, p); err != nil || !res.Folded || res.ID != "pfb_p" {
		t.Errorf("a repeat of a planned post = %+v, %v; want folded", res, err)
	}
	met(t, mock)
}

// TestList_RankAndKind: rank=true orders by how wanted a post is and kind
// narrows the list, both reaching the statement.
func TestList_RankAndKind(t *testing.T) {
	if got := listOrder(false); got != "f.last_reported_at DESC" {
		t.Errorf("default order = %q", got)
	}
	ranked := listOrder(true)
	for _, want := range []string{"f.report_count DESC", "r.personas", "r.sessions", "WHEN 'possible' THEN 0"} {
		if !strings.Contains(ranked, want) {
			t.Errorf("ranked order lacks %q: %s", want, ranked)
		}
	}
	svc, mock, _ := wired(t, nil)
	now := time.Now()
	mock.ExpectQuery("ORDER BY f.report_count DESC").WithArgs("", "", "", 50, 0, KindImprovement, false).WillReturnRows(
		sqlmock.NewRows(append(itemCols, "total")).
			AddRow("pfb_i", KindImprovement, "", "", "manage_asset", "", "o", "p", "b", BenefitPossible, StatusDone, "v1.2.0", "", 4, 3, 4, now, now, "admin@example.com", now, 1))
	nojittest.Opens(mock)
	mock.ExpectQuery(qStats).WillReturnRows(sqlmock.NewRows([]string{"o", "i", "r", "f", "d", "bf", "if", "p"}).AddRow(0, 1, 0, 0, 0, 0, 0, 0))
	mock.ExpectCommit()
	mock.ExpectQuery(qFacets).WillReturnRows(sqlmock.NewRows([]string{"o", "p", "d", "x", "t"}).AddRow(1, 2, 3, 4, "{}"))
	rec := serveAdmin(t, svc, http.MethodGet, postsPath+"?kind=improvement&rank=true", "")
	var page ListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != http.StatusOK || len(page.Posts) != 1 {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	if it := page.Posts[0]; it.Kind != KindImprovement || it.Proposal != "p" || it.Personas != 3 || it.Sessions != 4 || it.StatusRelease != "v1.2.0" {
		t.Errorf("item = %+v", it)
	}
	met(t, mock)
}

// TestPrompts: the prompts shown per persona are counted by kind against the
// persona's posts, most prompted first; the data note is left out by the
// statement; a period other than 7, 30 or 90 days is refused.
func TestPrompts(t *testing.T) {
	svc, mock, _ := wired(t, nil)
	nojittest.Opens(mock)
	mock.ExpectQuery("FROM audit_logs").WithArgs(sqlmock.AnyArg(), feedbackprompt.LabelQueryCorrected).WillReturnRows(
		sqlmock.NewRows([]string{"persona", "label", "n"}).
			AddRow("analyst", feedbackprompt.LabelRefusal, 3).
			AddRow("analyst", feedbackprompt.LabelMissing, 1).
			AddRow("analyst", "pattern:similar_calls", 2).
			AddRow("analyst", "pattern:truncated_results", 1).
			AddRow("engineer", feedbackprompt.LabelGate, 1).
			AddRow("engineer", "unknown", 9))
	mock.ExpectCommit()
	mock.ExpectQuery("FROM platform_feedback_reports WHERE reported_at").WillReturnRows(
		sqlmock.NewRows([]string{"persona", "n"}).AddRow("analyst", 2).AddRow("admin", 1))
	rec := serveAdmin(t, svc, http.MethodGet, postsPath+"/prompts?days=30", "")
	var out PromptsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("prompts = %d %s", rec.Code, rec.Body)
	}
	want := []PersonaPrompts{
		{Persona: "analyst", Prompts: PromptKinds{Refusal: 3, Missing: 1, Pattern: 3}, Shown: 7, Posts: 2},
		{Persona: "engineer", Prompts: PromptKinds{Gate: 1}, Shown: 1},
		{Persona: "admin", Posts: 1},
	}
	if out.Days != 30 || len(out.Personas) != len(want) {
		t.Fatalf("prompts = %+v", out)
	}
	for i := range want {
		if out.Personas[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, out.Personas[i], want[i])
		}
	}

	if rec := serveAdmin(t, svc, http.MethodGet, postsPath+"/prompts?days=14", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("14 days = %d", rec.Code)
	}
	nojittest.Opens(mock)
	mock.ExpectQuery("FROM audit_logs").WillReturnError(errDown)
	mock.ExpectRollback()
	if rec := serveAdmin(t, svc, http.MethodGet, postsPath+"/prompts", ""); rec.Code != http.StatusInternalServerError {
		t.Errorf("a failed count = %d", rec.Code)
	}
	nojittest.Opens(mock)
	mock.ExpectQuery("FROM audit_logs").WillReturnRows(sqlmock.NewRows([]string{"persona", "label", "n"}))
	mock.ExpectCommit()
	mock.ExpectQuery("FROM platform_feedback_reports").WillReturnError(errDown)
	if rec := serveAdmin(t, svc, http.MethodGet, postsPath+"/prompts", ""); rec.Code != http.StatusInternalServerError {
		t.Errorf("a failed post count = %d", rec.Code)
	}
	nojittest.Opens(mock)
	mock.ExpectQuery("FROM audit_logs").WillReturnRows(sqlmock.NewRows([]string{"persona"}).AddRow("a"))
	mock.ExpectRollback()
	if _, err := svc.store.promptCounts(context.Background(), time.Now()); err == nil {
		t.Error("a short prompt row was read")
	}
	mock.ExpectQuery("FROM platform_feedback_reports").WillReturnRows(sqlmock.NewRows([]string{"persona"}).AddRow("a"))
	if _, err := svc.store.postCounts(context.Background(), time.Now()); err == nil {
		t.Error("a short post row was read")
	}
	met(t, mock)
}

// TestMayPost: the topic must be on and the persona allowed; the settings are
// read once per TTL, and a save reads them again at once.
func TestMayPost(t *testing.T) {
	var nilSvc *Service
	if nilSvc.MayPost(context.Background(), "analyst") {
		t.Error("a nil service may post")
	}
	svc, mock, _ := wired(t, nil)
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	svc.d.Now = func() time.Time { return now }
	ctx := context.Background()
	expectSettings(mock, Settings{Enabled: true, Personas: []string{"analyst"}})
	if !svc.MayPost(ctx, "analyst") || svc.MayPost(ctx, "engineer") {
		t.Error("analyst may post, engineer may not")
	}
	now = now.Add(settingsTTL)
	expectSettings(mock, Settings{})
	if svc.MayPost(ctx, "analyst") {
		t.Error("the topic is off once the TTL passed")
	}
	mock.ExpectExec(qSaveSettings).WillReturnResult(sqlmock.NewResult(1, 1))
	expectSettings(mock, Settings{Enabled: true})
	if _, err := svc.SaveSettings(ctx, Settings{Enabled: true}, "admin@example.com"); err != nil {
		t.Fatal(err)
	}
	expectSettings(mock, Settings{Enabled: true})
	if !svc.MayPost(ctx, "analyst") {
		t.Error("a save is read at once")
	}
	met(t, mock)
}

// TestEveryFreeTextFieldIsRedactedInTheAuditRow: every string field of a post
// an agent writes in its own words is replaced in the audit row of the
// manage_feedback call that carried it; the enumerated and named fields (kind,
// tool, benefit_kind) and the call references are kept. A field added to Post
// fails this until the audit sanitizer names it (#2820, #2885).
func TestEveryFreeTextFieldIsRedactedInTheAuditRow(t *testing.T) {
	kept := map[string]bool{"kind": true, "tool": true, fieldBenefitKind: true, fieldCalls: true}
	full := Post{
		Kind: KindImprovement, TryingTo: "t", BlockedBy: "b", Tool: "manage_asset", Suggestion: "s",
		Calls: []string{"mcp:call:a"}, Observed: "o", Proposal: "p", Benefit: "n", BenefitKind: BenefitPossible,
	}
	raw, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"action": "report"}
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatal(err)
	}
	got := audit.SanitizeParameters(params)
	for k, v := range params {
		if k == "action" {
			continue
		}
		redacted := !reflect.DeepEqual(got[k], v)
		if kept[k] == redacted {
			t.Errorf("%s: redacted=%v, want %v", k, redacted, !kept[k])
		}
	}
}

// TestDocumentData: a delivery carries its kind's fields and never the other
// kind's, empty or not (#2885).
func TestDocumentData(t *testing.T) {
	c := Caller{Persona: "analyst"}
	blocked := documentData("pfb_1", c, Post{TryingTo: "t", BlockedBy: "b", Tool: "manage_asset"})
	if blocked["kind"] != KindBlocked || blocked[fieldTryingTo] != "t" {
		t.Errorf("a block's data = %v", blocked)
	}
	imp := documentData("pfb_2", c, Post{Kind: KindImprovement, Observed: "o", Proposal: "p", Benefit: "b", BenefitKind: BenefitFewerCalls})
	if imp[fieldProposal] != "p" || imp[fieldBenefitKind] != BenefitFewerCalls {
		t.Errorf("an improvement's data = %v", imp)
	}
	for data, absent := range map[*map[string]any][]string{
		&blocked: {fieldObserved, fieldProposal, fieldBenefit, fieldBenefitKind},
		&imp:     {fieldTryingTo, fieldBlockedBy},
	} {
		for _, k := range absent {
			if _, ok := (*data)[k]; ok {
				t.Errorf("%v carries %s, a field of the other kind", *data, k)
			}
		}
	}
}
