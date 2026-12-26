package approval

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// FileRequests implements fileStore over the memory store, in its order.
func (m *memStore) FileRequests(_ context.Context, kind, id string, version int) ([]Request, error) {
	if m.failList != nil {
		return nil, m.failList
	}
	out := []Request{}
	for _, r := range m.rows {
		if r.File != nil && r.File.Kind == kind && r.File.ID == id && (version == 0 || r.Version == version) {
			out = append(out, *r)
		}
	}
	slices.SortFunc(out, func(a, b Request) int {
		switch {
		case a.Status == StatusPending:
			return -1
		case b.Status == StatusPending:
			return 1
		}
		return b.DecidedAt.Compare(*a.DecidedAt)
	})
	return out, nil
}

// locations is version n of a resource, kept.
func locations(n int) File {
	return File{Kind: FileResource, ID: "res1", Reference: "mcp:resource:res1", Name: "locations.csv", Version: n, SHA256: "abc", Kept: true}
}

func fileService(t *testing.T) (*Service, *memStore, *notices) {
	t.Helper()
	store := newMem()
	n := &notices{}
	return &Service{
		Store: store, Notifier: n, Now: func() time.Time { return at },
		Approvers: func(context.Context) []string { return []string{"admin@example.com"} },
		Members: func(_ context.Context, persona string) []string {
			if persona == "operations" {
				return []string{"Olga@example.com", "sam@example.com"}
			}
			return nil
		},
	}, store, n
}

func ask(owner string, version int, approvers ...string) SubmitFile {
	return SubmitFile{Script: "sync-locations", Owner: owner, File: locations(version), Approvers: approvers}
}

func TestFileOf(t *testing.T) {
	kind, id, ok := FileOf("mcp:resource:res1")
	assert.Equal(t, []any{FileResource, "res1", true}, []any{kind, id, ok})
	kind, id, ok = FileOf("mcp:asset:as1")
	assert.Equal(t, []any{FileAsset, "as1", true}, []any{kind, id, ok})
	for _, ref := range []string{"mcp:asset:", "mcp:dataset:(urn)", "", "mcp://global/x"} {
		_, _, ok = FileOf(ref)
		assert.False(t, ok, ref)
	}
}

// TestFileApprovers takes the owner out of who they named, and puts the rest
// in one order.
func TestFileApprovers(t *testing.T) {
	assert.Equal(t, []string{"dana@example.com", "operations"},
		FileApprovers([]string{" operations", "Dana@example.com", "dana@example.com", "", "Sam@example.com"}, "sam@example.com"))
	assert.Equal(t, []string{}, FileApprovers([]string{"sam@example.com"}, "sam@example.com"), "naming only yourself names the administrators")
}

// TestOneRequestForAVersion files a version once for one set of approvers,
// however often it is asked for, and tells each approver once.
func TestOneRequestForAVersion(t *testing.T) {
	s, store, told := fileService(t)
	ctx := context.Background()
	first, err := s.SubmitFile(ctx, ask("sam@example.com", 7, "dana@example.com", "operations"))
	require.NoError(t, err)
	assert.Equal(t, KindFile, kindOf(first.SubjectKind, first.Purpose))
	assert.Equal(t, at.Add(PlanLife), *first.ExpiresAt)
	for range 5 {
		again, err := s.SubmitFile(ctx, ask("sam@example.com", 7, "operations", "Dana@example.com"))
		require.NoError(t, err)
		assert.Equal(t, first.ID, again.ID)
	}
	assert.Equal(t, [][]string{{"dana@example.com", "olga@example.com"}}, told.requested,
		"each person and each of the persona's people, once, and never the person asking")

	other, err := s.SubmitFile(ctx, ask("sam@example.com", 8, "dana@example.com", "operations"))
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, other.ID, "another version is another question")

	_, err = s.SubmitFile(ctx, SubmitFile{File: locations(7)})
	require.ErrorContains(t, err, "no owner")
	store.failIns = errors.New("down")
	_, err = s.SubmitFile(ctx, ask("sam@example.com", 9))
	require.ErrorContains(t, err, "filing the request")
}

// TestTwoRunsThatAskAtOnce is the run whose request another run filed a moment
// before: it waits on that one, and on none when the store has it no longer.
func TestTwoRunsThatAskAtOnce(t *testing.T) {
	s, store, _ := fileService(t)
	ctx := context.Background()
	first, err := s.SubmitFile(ctx, ask("sam@example.com", 7, "dana@example.com"))
	require.NoError(t, err)
	second := *first
	second.ID = "apr_second"
	got, err := s.pendingFile(ctx, &second)
	require.NoError(t, err)
	assert.Equal(t, first.ID, got.ID)

	second.Approvers = []string{"operations"}
	_, err = s.pendingFile(ctx, &second)
	require.ErrorIs(t, err, ErrPending, "other people's request is not theirs")

	_, err = s.Decide(ctx, Actor{Email: "dana@example.com"}, first.ID, DecisionApprove, "")
	require.NoError(t, err)
	second.Approvers = first.Approvers
	got, err = s.pendingFile(ctx, &second)
	require.NoError(t, err)
	assert.Equal(t, []string{first.ID, StatusApproved}, []string{got.ID, got.Status}, "decided since the insert found it waiting")
	store.failList = errors.New("down")
	_, err = s.pendingFile(ctx, &second)
	require.ErrorContains(t, err, "down")
}

// TestWhoAVersionIsAskedOf falls back to the administrators.
func TestWhoAVersionIsAskedOf(t *testing.T) {
	s, _, _ := fileService(t)
	ctx := context.Background()
	for _, tt := range []struct{ named, want []string }{
		{nil, []string{"admin@example.com"}},
		{[]string{"nobody-has-this"}, []string{"admin@example.com"}},
		{[]string{Administrators, "dana@example.com"}, []string{"dana@example.com", "admin@example.com"}},
		{[]string{"operations"}, []string{"olga@example.com", "sam@example.com"}},
	} {
		assert.Equal(t, tt.want, s.fileApprovers(ctx, &Request{Approvers: tt.named}), "%v", tt.named)
	}
	s.Members, s.Approvers = nil, nil
	assert.Equal(t, []string{}, s.fileApprovers(ctx, &Request{Approvers: []string{"operations"}}))
}

// TestAnApprovalHoldsForOneVersion is who a decision answers for: the version
// decided and no other, and a script whose approvers could have made it.
func TestAnApprovalHoldsForOneVersion(t *testing.T) {
	s, _, _ := fileService(t)
	ctx := context.Background()
	dana := Actor{Email: "dana@example.com"}
	r, err := s.SubmitFile(ctx, ask("sam@example.com", 7, "dana@example.com"))
	require.NoError(t, err)
	decided := func(version int, owner string, approvers ...string) string {
		t.Helper()
		got, err := s.FileDecision(ctx, ask(owner, version, approvers...))
		require.NoError(t, err)
		if got == nil {
			return ""
		}
		return got.Status
	}
	assert.Empty(t, decided(7, "sam@example.com", "dana@example.com"), "nobody has decided it")
	_, err = s.Decide(ctx, dana, r.ID, DecisionApprove, "")
	require.NoError(t, err)

	assert.Equal(t, StatusApproved, decided(7, "sam@example.com", "dana@example.com"))
	assert.Empty(t, decided(8, "sam@example.com", "dana@example.com"), "a newer version needs its own approval")
	assert.Empty(t, decided(6, "sam@example.com", "dana@example.com"))
	assert.Equal(t, StatusApproved, decided(7, "lee@example.com", "dana@example.com", "operations"), "she is named there too")
	assert.Empty(t, decided(7, "lee@example.com", "operations"), "she is not one of theirs")
	assert.Empty(t, decided(7, "lee@example.com"), "administrators alone decide for a script that names nobody")
	assert.Empty(t, decided(7, "dana@example.com", "dana@example.com", "operations"), "nobody approves for their own script")

	// An administrator's decision holds for every script, and the last one
	// that holds is the one that counts.
	admin := Actor{Email: "admin@example.com", Admin: true}
	r, err = s.SubmitFile(ctx, ask("lee@example.com", 7))
	require.NoError(t, err)
	s.Now = func() time.Time { return at.Add(PlanLife / 2) }
	_, err = s.Decide(ctx, admin, r.ID, DecisionDeny, "the west region is missing")
	require.NoError(t, err)
	assert.Equal(t, StatusDenied, decided(7, "sam@example.com", "dana@example.com"))
	assert.Equal(t, StatusDenied, decided(7, "dana@example.com"))
}

// TestWhoDecidesAVersion refuses the automation's own owner, whoever named
// them, unless they are an administrator.
func TestWhoDecidesAVersion(t *testing.T) {
	s, store, told := fileService(t)
	ctx := context.Background()
	r, err := s.SubmitFile(ctx, ask("sam@example.com", 7, "sam@example.com", "operations", "dana@example.com"))
	require.NoError(t, err)
	assert.Equal(t, []string{"dana@example.com", "operations"}, r.Approvers)

	sam := Actor{Email: "Sam@example.com", Persona: "operations"}
	_, err = s.Decide(ctx, sam, r.ID, DecisionApprove, "")
	require.ErrorIs(t, err, ErrNotAllowed, "the owner holds a persona named, and still does not approve")
	assert.False(t, MayDecide(sam, r))

	// Lee's automation needs it too, so Lee does not decide it either.
	store.rows[r.ID].File.NeededBy = []FileNeed{{Script: "report", Owner: "lee@example.com", Runs: 1, Waiting: 1}, {Script: "sync-locations", Owner: "sam@example.com", Runs: 1, Waiting: 1}}
	lee := Actor{Email: "lee@example.com", Persona: "operations"}
	got, err := s.Get(ctx, lee, r.ID)
	require.NoError(t, err, "and reads what their run waits on")
	assert.Equal(t, r.ID, got.ID)
	_, err = s.Decide(ctx, lee, r.ID, DecisionApprove, "")
	require.ErrorIs(t, err, ErrNotAllowed)

	_, err = s.Decide(ctx, Actor{Email: "max@example.com", Persona: "sales"}, r.ID, DecisionApprove, "")
	require.ErrorIs(t, err, ErrNotFound, "a stranger is not told there is one")
	require.ErrorContains(t, mayDecideFile(Actor{Email: "max@example.com"}, r), "only dana@example.com or operations or an administrator decide")
	_, err = s.Decide(ctx, Actor{Email: "olga@example.com", Persona: "operations"}, r.ID, "maybe", "")
	require.ErrorContains(t, err, "approve or deny")

	// Only the person who asked takes it back, and not while another's run
	// waits on it.
	_, err = s.Decide(ctx, Actor{Email: "dana@example.com"}, r.ID, DecisionWithdraw, "")
	require.ErrorIs(t, err, ErrNotAllowed)
	_, err = s.Decide(ctx, sam, r.ID, DecisionWithdraw, "")
	require.ErrorContains(t, err, "another person's automation")

	// A version that is gone cannot be approved, and can be declined.
	store.rows[r.ID].File.Kept = false
	olga := Actor{Email: "olga@example.com", Persona: "operations"}
	_, err = s.Decide(ctx, olga, r.ID, DecisionApprove, "")
	require.ErrorContains(t, err, "no longer exists")
	runs := &waiting{}
	s.Runs = runs
	done, err := s.Decide(ctx, olga, r.ID, DecisionDeny, "wrong file")
	require.NoError(t, err)
	assert.Equal(t, []string{r.ID}, runs.settled, "the runs waiting are moved on at once")
	assert.Equal(t, "olga@example.com declined it. The version was not used. wrong file", Decided(done))
	assert.Len(t, told.decided, 1)

	mine, err := s.SubmitFile(ctx, ask("admin@example.com", 7))
	require.NoError(t, err)
	done, err = s.Decide(ctx, Actor{Email: "admin@example.com", Admin: true}, mine.ID, DecisionApprove, "")
	require.NoError(t, err)
	assert.True(t, done.SelfApproved, "an administrator may, and the record says so")
	assert.Contains(t, Decided(done), "are starting now")
	assert.Equal(t, "version 7 of locations.csv to be read by the automation sync-locations", Describe(done))
	assert.Equal(t, "version 7 of a file to be read by the automation x", describeFile(&Request{Version: 7, ScriptName: "x"}))
}

// TestAnExpiredVersionRequest says what did not happen.
func TestAnExpiredVersionRequest(t *testing.T) {
	s, _, _ := fileService(t)
	r, err := s.SubmitFile(context.Background(), ask("sam@example.com", 7, "dana@example.com"))
	require.NoError(t, err)
	s.Now = func() time.Time { return at.Add(PlanLife + 1) }
	_, err = s.Decide(context.Background(), Actor{Email: "dana@example.com"}, r.ID, DecisionApprove, "")
	require.ErrorContains(t, err, "The version was not used.")
	assert.Equal(t, "The request expired after 7 days. The version was not used.", Decided(&Request{SubjectKind: SubjectFile, Status: StatusExpired}))
}

// TestFileStates is where each version stands, with the request for whoever
// may open it, for somebody who may read the file and of the versions they may.
func TestFileStates(t *testing.T) {
	s, store, _ := fileService(t)
	ctx := context.Background()
	dana := Actor{Email: "dana@example.com"}
	const ref = "mcp:resource:res1"
	for _, v := range []int{4, 5, 6, 7} {
		r, err := s.SubmitFile(ctx, ask("sam@example.com", v, "dana@example.com"))
		require.NoError(t, err)
		switch v {
		case 5:
			_, err = s.Decide(ctx, Actor{Email: "sam@example.com"}, r.ID, DecisionWithdraw, "")
		case 4, 6:
			_, err = s.Decide(ctx, dana, r.ID, DecisionApprove, "")
		}
		require.NoError(t, err)
	}
	_, err := s.FileStates(ctx, dana, ref)
	require.ErrorIs(t, err, ErrNotFound, "nothing says who may read a file")

	var broken error
	s.Opens = func(_ context.Context, reference string, version int) (string, error) {
		switch {
		case broken != nil && version > 0:
			return "", broken
		case reference == "mcp://global/data/locations.csv", reference == ref && version != 4:
			return ref, nil
		}
		return "", ErrNotFound
	}
	got, err := s.FileStates(ctx, dana, "mcp://global/data/locations.csv")
	require.NoError(t, err)
	require.Len(t, got, 2, "neither a version whose request was taken back nor one they may not read")
	assert.Equal(t, []any{7, StatusPending, ""}, []any{got[0].Version, got[0].Status, got[0].DecidedBy})
	assert.Equal(t, []any{6, StatusApproved, "dana@example.com"}, []any{got[1].Version, got[1].Status, got[1].DecidedBy})
	assert.NotEmpty(t, got[0].RequestID)
	got, err = s.FileStates(ctx, Actor{Email: "max@example.com"}, ref)
	require.NoError(t, err)
	assert.Empty(t, got[0].RequestID, "a reader of the file who may not open the request is given no link to it")
	for _, other := range []string{"mcp:resource:other", "mcp:dataset:x", ""} {
		_, err = s.FileStates(ctx, dana, other)
		require.ErrorIs(t, err, ErrNotFound, other)
	}

	broken = errors.New("down")
	_, err = s.FileStates(ctx, dana, ref)
	require.ErrorIs(t, err, broken)
	broken, store.failList = nil, errors.New("down")
	_, err = s.FileStates(ctx, dana, ref)
	require.ErrorIs(t, err, store.failList)
	_, err = s.FileDecision(ctx, ask("", 7))
	require.ErrorIs(t, err, store.failList)
	s.Store = struct{ Store }{store}
	got, err = s.FileStates(ctx, dana, ref)
	require.NoError(t, err)
	assert.Equal(t, []FileState{}, got, "a store that keeps no file requests has none, and an empty list is [], never null")
}

// TestSubmitFile_AVersionDecidedMeanwhile is not asked about again: a run that
// stopped while somebody was deciding waits on that decision.
func TestSubmitFile_AVersionDecidedMeanwhile(t *testing.T) {
	s, store, n := fileService(t)
	ctx := context.Background()
	first, err := s.SubmitFile(ctx, ask("sam@example.com", 7, "dana@example.com"))
	require.NoError(t, err)
	_, err = s.Decide(ctx, Actor{Email: "dana@example.com"}, first.ID, DecisionApprove, "")
	require.NoError(t, err)
	told := len(n.requested)

	again, err := s.SubmitFile(ctx, ask("sam@example.com", 7, "dana@example.com"))
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	assert.Equal(t, StatusApproved, again.Status)
	assert.Len(t, store.rows, 1)
	assert.Len(t, n.requested, told, "and nobody is told again")

	other, err := s.SubmitFile(ctx, ask("sam@example.com", 8, "dana@example.com"))
	require.NoError(t, err)
	assert.Equal(t, StatusPending, other.Status, "a newer version is a question of its own")
	store.failList = errors.New("down")
	_, err = s.SubmitFile(ctx, ask("sam@example.com", 9, "dana@example.com"))
	require.ErrorIs(t, err, store.failList)
}

// aroundRow is one request's surroundings as the statement answers them.
func aroundRow(kept bool, before any, older, needed string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "kept", "before", "older", "needed"}).AddRow("apr_5", kept, before, older, []byte(needed))
}

// fileRow is a stored request for version 7.
func fileRow() *sqlmock.Rows {
	return sqlmock.NewRows(columns).AddRow(
		"apr_5", SubjectFile, PurposeFileRead, "s1", "sync-locations", 7, "abc", "sam@example.com", "", "", []byte(`{}`), StatusPending, "", nil,
		"", false, at, "", "", "", "", "{}", "", "", "", nil, "", []byte(`[]`), `{"dana@example.com"}`, 0, 0, 0, nil, "", "", "", nil, at,
		[]byte(`{"kind":"resource","id":"res1","reference":"mcp:resource:res1","name":"locations.csv","version":7}`), true, false)
}

func TestStoreReadsAFileRequest(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	mock.ExpectQuery(regexp.QuoteMeta("WHERE r.id = $1")).WillReturnRows(fileRow())
	mock.ExpectQuery("SELECT a.id").WillReturnRows(aroundRow(true, []byte(`{"version":4,"by":"dana@example.com","at":"2026-12-18T10:00:00Z"}`), "{6,5,4}",
		`[{"script_id":"s1","script":"sync-locations","owner":"sam@example.com","runs":3,"waiting":2}]`))
	r, err := s.Get(ctx, "apr_5")
	require.NoError(t, err)
	assert.True(t, r.decidedAsAdmin)
	assert.True(t, r.File.Kept)
	assert.Equal(t, 4, r.File.CompareWith, "the version approved before, while it is kept")
	assert.Equal(t, "dana@example.com", r.File.ApprovedBefore.By)
	assert.Equal(t, []FileNeed{{ScriptID: "s1", Script: "sync-locations", Owner: "sam@example.com", Runs: 3, Waiting: 2}}, r.File.NeededBy)

	mock.ExpectQuery(regexp.QuoteMeta("r.file->>'kind' = $1")).WithArgs(FileResource, "res1", 7).WillReturnRows(fileRow())
	mock.ExpectQuery("SELECT a.id").WillReturnRows(aroundRow(false, []byte(`{"version":2,"by":"dana@example.com"}`), "{6}", `[]`))
	rs, err := s.FileRequests(ctx, FileResource, "res1", 7)
	require.NoError(t, err)
	require.Len(t, rs, 1)
	assert.Equal(t, 6, rs[0].File.CompareWith, "else the one before it")
	assert.Equal(t, []FileNeed{}, rs[0].File.NeededBy)

	for name, rows := range map[string]*sqlmock.Rows{
		"who needs it":        aroundRow(true, nil, "{}", `{`),
		"the approved before": aroundRow(true, []byte(`{`), "{}", `[]`),
		"the row":             sqlmock.NewRows([]string{"id"}).AddRow("apr_5"),
		"the rest of it":      aroundRow(true, nil, "{}", `[]`).RowError(0, errors.New("cut off")),
	} {
		mock.ExpectQuery(regexp.QuoteMeta("WHERE r.id = $1")).WillReturnRows(fileRow())
		mock.ExpectQuery("SELECT a.id").WillReturnRows(rows)
		_, err = s.Get(ctx, "apr_5")
		require.Error(t, err, name)
	}
	mock.ExpectQuery(regexp.QuoteMeta("WHERE r.id = $1")).WillReturnRows(fileRow())
	mock.ExpectQuery("SELECT a.id").WillReturnError(errors.New("down"))
	_, err = s.Get(ctx, "apr_5")
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStoreKeepsAFileRequest(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectQuery(regexp.QuoteMeta("run_id, plan, expires_at, file")).WillReturnRows(sqlmock.NewRows([]string{"status", "created_at"}).AddRow(StatusPending, at))
	f := locations(7)
	r := &Request{ID: "apr_5", SubjectKind: SubjectFile, Purpose: PurposeFileRead, Version: 7}
	r.File = &f
	require.NoError(t, s.Insert(context.Background(), r))
	assert.Equal(t, KindFile, r.Kind)
	require.NoError(t, mock.ExpectationsWereMet())
}
