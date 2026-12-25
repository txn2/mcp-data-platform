//go:build integration

package approval

import (
	"context"
	"slices"
	"testing"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TestRealDB_AListHoldsWhatOneRequestAnswers: the conditions a list reads by
// name the same requests, for everybody, as the rules a single request is read,
// decided and taken back by.
func TestRealDB_AListHoldsWhatOneRequestAnswers(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	const jane, sam, dana = "jane@example.com", "sam@example.com", "Dana@Example.com"
	owned := map[string]*script.Script{}
	for _, who := range []string{jane, sam} {
		sc := &script.Script{Name: "load-" + who[:3], Source: "def main():\n    return 1\n", OwnerEmail: who, Enabled: true}
		require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: who}))
		owned[who] = sc
	}
	st := NewPostgresStore(db)
	past, soon := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	file := func(id string) FileSubject {
		return FileSubject{File: &File{Kind: "asset", ID: id, Reference: "mcp:asset:" + id, Name: id, Version: 1}}
	}
	for _, r := range []Request{
		{ID: "call", SubjectKind: SubjectCall, Purpose: PurposeCallAllowance, RequesterEmail: jane, CallSubject: CallSubject{CallTool: "x", CallConnection: "billing", CallsAsked: 1, Approvers: []string{"dana@example.com"}}},
		{ID: "call-persona", SubjectKind: SubjectCall, Purpose: PurposeCallAllowance, RequesterEmail: jane, CallSubject: CallSubject{CallTool: "y", CallConnection: "billing", CallsAsked: 1, Approvers: []string{"finance"}}},
		{ID: "call-nobody", SubjectKind: SubjectCall, Purpose: PurposeCallAllowance, RequesterEmail: "Sam@Example.com", CallSubject: CallSubject{CallTool: "z", CallConnection: "billing", CallsAsked: 1}},
		{ID: "version", SubjectKind: SubjectScriptVersion, Purpose: PurposeCallHandler, ScriptID: owned[jane].ID, Version: 1, RequesterEmail: jane, CallSubject: CallSubject{Approvers: []string{dana}}},
		{ID: "plan", SubjectKind: SubjectPlan, Version: 1, Purpose: PurposePlanSend, ScriptID: owned[jane].ID, RequesterEmail: jane, CallSubject: CallSubject{Approvers: []string{jane, "finance"}}},
		{ID: "file-own", SubjectKind: SubjectFile, Purpose: PurposeFileRead, Version: 1, RequesterEmail: jane, FileSubject: file("f1"), CallSubject: CallSubject{Approvers: []string{dana}}},
		{ID: "file-shared", SubjectKind: SubjectFile, Purpose: PurposeFileRead, Version: 1, RequesterEmail: jane, FileSubject: file("f2"), CallSubject: CallSubject{Approvers: []string{dana, sam}}},
	} {
		if r.holdsRuns() {
			r.ExpiresAt = &soon
		}
		if r.SubjectKind == SubjectPlan {
			r.Plan, r.RunID = &Plan{}, "r0"
		}
		require.NoError(t, st.Insert(ctx, &r), r.ID)
	}
	for run, of := range map[string]struct{ who, request string }{"r1": {jane, "file-own"}, "r2": {jane, "file-shared"}, "r3": {sam, "file-shared"}} {
		_, err := db.ExecContext(ctx, `INSERT INTO script_runs (id, script_id, script_version_id, version, status, request_id)
			SELECT $1, v.script_id, v.id, v.version, 'waiting', $3 FROM script_versions v WHERE v.script_id = $2::uuid AND v.version = 1`, run, owned[of.who].ID, of.request)
		require.NoError(t, err)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO approval_requests (id, subject_kind, purpose, requester_email, version, source_sha256, call_tool, call_connection, calls_asked, approvers, expires_at)
		VALUES ('call-over', 'call', 'call_allowance', $1, 0, '', 'w', 'billing', 1, '{dana@example.com}', $2)`, jane, past)
	require.NoError(t, err)

	listed := func(cond sq.Sqlizer) []string {
		rows, err := sq.Select("r.id").From(ListFrom).Where(cond).OrderBy("r.id").PlaceholderFormat(sq.Dollar).RunWith(db).QueryContext(ctx)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		out := []string{}
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			out = append(out, id)
		}
		require.NoError(t, rows.Err())
		return out
	}
	all := listed(sq.Expr("TRUE"))
	require.Len(t, all, 8)
	for name, actor := range map[string]Actor{
		"the requester":             {Email: jane, Persona: "analyst"},
		"written otherwise":         {Email: "JANE@example.com"},
		"another owner":             {Email: sam},
		"named by address":          {Email: "dana@example.com"},
		"named by a persona":        {Email: "kim@example.com", Persona: "analyst+finance"},
		"a persona alike":           {Email: "kim@example.com", Persona: "finance-two"},
		"the requester, by persona": {Email: jane, Persona: "finance"},
		"nobody":                    {Email: "bob@example.com"},
		"an administrator":          {Email: "admin@example.com", Admin: true},
		"an administrator who asks": {Email: jane, Admin: true},
	} {
		reads, decides, withdraws := []string{}, []string{}, []string{}
		for _, id := range all {
			r, err := st.Get(ctx, id)
			require.NoError(t, err)
			waits := r.Status == StatusPending && (r.ExpiresAt == nil || r.ExpiresAt.After(time.Now()))
			if mayRead(actor, r) {
				reads = append(reads, id)
			}
			if waits && MayDecide(actor, r) {
				decides = append(decides, id)
			}
			_, refused := waitedStatus(Actor{Email: actor.Email, Admin: actor.Admin}, r, DecisionWithdraw)
			if waits && r.holdsRuns() && slices.Contains([]string{jane, "JANE@example.com"}, actor.Email) && refused == nil {
				withdraws = append(withdraws, id)
			}
		}
		assert.Equal(t, reads, listed(Reads(actor)), "%s reads", name)
		assert.Equal(t, decides, listed(Decides(actor)), "%s decides", name)
		assert.Equal(t, withdraws, listed(Withdraws(actor)), "%s takes back", name)
	}
	// The rules themselves, so that both sides being wrong alike is noticed.
	assert.Equal(t, []string{"file-own", "plan"}, listed(Withdraws(Actor{Email: jane})), "sam's run waits for the other file too")
	assert.Equal(t, []string{"call", "file-own", "file-shared"}, listed(Decides(Actor{Email: "dana@example.com"})))
	assert.Equal(t, []string{"call-nobody", "file-shared"}, listed(Reads(Actor{Email: sam})))
	assert.Empty(t, listed(Decides(Actor{Email: sam})), "whose own run needs the file")
	assert.Empty(t, listed(Reads(Actor{Email: "bob@example.com"})))
}

// TestRealDB_AnApprovalOfAnOlderVersion is refused with who saved the newer
// one, which the approver has not read.
func TestRealDB_AnApprovalOfAnOlderVersion(t *testing.T) {
	ctx, scripts := t.Context(), scriptstore.New(testdb.New(t))
	sc := &script.Script{Name: "load", Source: "def main():\n    return 1\n", OwnerEmail: "jane@example.com", Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: "jane@example.com"}))
	sc.Source, sc.Version = "def main():\n    return 2\n", sc.Version+1
	require.NoError(t, scripts.UpdateWithVersion(ctx, sc, script.Author{Email: "sam@example.com"}))
	svc := &Service{Scripts: scripts}
	require.NoError(t, svc.Looked(ctx, sc, 2))
	require.NoError(t, svc.Looked(ctx, sc, 0), "one that does not say which it read")
	var newer *basedon.NewerError
	require.ErrorAs(t, svc.Looked(ctx, sc, 1), &newer)
	assert.Equal(t, 2, newer.Current)
	assert.Equal(t, "sam@example.com", newer.By)
}
