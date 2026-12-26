package scriptrename

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// store is a Store in memory.
type store struct {
	scripts  map[string]*script.Script
	loaders  map[string][]Loader
	outputs  int
	released map[string]string
	running  map[string]bool
	renamed  []string
	fail     error
}

func (s *store) GetByID(_ context.Context, id string) (*script.Script, error) {
	if s.fail != nil {
		return nil, s.fail
	}
	sc, ok := s.scripts[id]
	if !ok {
		return nil, nil //nolint:nilnil // the store's contract: nil, nil is not found
	}
	c := *sc
	return &c, nil
}

func (s *store) NameHeld(_ context.Context, name, exceptID string) (bool, error) {
	for id, sc := range s.scripts {
		if id != exceptID && sc.Name == name {
			return true, nil
		}
	}
	return false, nil
}

func (s *store) Loaders(_ context.Context, library, _ string) ([]Loader, error) {
	return s.loaders[library], nil
}

func (s *store) Outputs(context.Context, string, string) (int, error) { return s.outputs, nil }

func (s *store) ReleasedIn(_ context.Context, id string) (string, error) { return s.released[id], nil }

func (s *store) Running(_ context.Context, id string) (bool, error) { return s.running[id], nil }

func (s *store) Rename(_ context.Context, sc *script.Script, to string) error {
	cur := s.scripts[sc.ID]
	if cur.Name != sc.Name {
		return &RefusedError{Msg: "renamed meanwhile"}
	}
	cur.Name, cur.UpdatedAt = to, cur.UpdatedAt.Add(time.Second)
	s.renamed = append(s.renamed, to)
	return nil
}

type toKey struct{}

func (*store) WithSave(ctx context.Context, to string) context.Context {
	return context.WithValue(ctx, toKey{}, to)
}

// A rename made together with another change is audited once both are saved,
// and refused before the save when the name cannot be given.
func TestRenameWith(t *testing.T) {
	w := fixture()
	aud, r := w.log, w.r
	sc := get(t, r, owner, "sc-1")
	down := errors.New("down")
	_, err := r.RenameWith(t.Context(), owner, sc, "invoices-sync", func(context.Context) error { return down })
	require.ErrorIs(t, err, down)
	assert.Empty(t, aud.events)

	var asked any
	done, err := r.RenameWith(t.Context(), owner, sc, " invoices-sync ", func(ctx context.Context) error { asked = ctx.Value(toKey{}); return nil })
	require.NoError(t, err)
	assert.Equal(t, "invoices-sync", asked)
	assert.Equal(t, "invoices-sync", done.Name)
	assert.Len(t, aud.events, 1)

	var refused *RefusedError
	_, err = r.RenameWith(t.Context(), owner, sc, "Not A Name", func(context.Context) error { t.Error("saved"); return nil })
	require.ErrorAs(t, err, &refused)
}

type approvals struct {
	approved map[string]bool
	filed    []approval.SubmitRename
}

func (a *approvals) RenameApproved(_ context.Context, purpose, id, stamp string) bool {
	return a.approved[purpose+id+stamp]
}

func (a *approvals) SubmitRename(_ context.Context, _ approval.Actor, in approval.SubmitRename) (*approval.Request, error) {
	a.filed = append(a.filed, in)
	return &approval.Request{ID: "apr_9"}, nil
}

type auditLog struct{ events []middleware.AuditEvent }

func (l *auditLog) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

var (
	owner = Actor{Email: "sam@example.com"}
	other = Actor{Email: "lee@example.com"}
	admin = Actor{Email: "admin@example.com", Admin: true}
	agent = Actor{Email: "sam@example.com", Agent: true}
)

// world is a fixture's renamer and what it renames through.
type world struct {
	r    *Renamer
	s    *store
	appr *approvals
	log  *auditLog
}

func fixture() world {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	s := &store{
		scripts: map[string]*script.Script{
			"sc-1":  {ID: "sc-1", Name: "sync-invoices-dev", OwnerEmail: "sam@example.com", UpdatedAt: at},
			"sc-2":  {ID: "sc-2", Name: "sync-invoices", OwnerEmail: "lee@example.com", UpdatedAt: at},
			"lib-1": {ID: "lib-1", Name: "fmt-helpers-dev", OwnerEmail: "sam@example.com", Library: true, UpdatedAt: at},
		},
		loaders:  map[string][]Loader{},
		released: map[string]string{},
		running:  map[string]bool{},
		outputs:  4,
	}
	appr := &approvals{approved: map[string]bool{}}
	log := &auditLog{}
	return world{r: &Renamer{Store: s, Approvals: appr, Audit: log, Now: func() time.Time { return at }}, s: s, appr: appr, log: log}
}

func get(t *testing.T, r *Renamer, actor Actor, id string) *script.Script {
	t.Helper()
	sc, err := r.Script(context.Background(), actor, id)
	require.NoError(t, err)
	return sc
}

func TestScript_OnlyTheOwnerAndAdministrators(t *testing.T) {
	w := fixture()
	r, s, _, _ := w.r, w.s, w.appr, w.log
	_, err := r.Script(context.Background(), other, "sc-1")
	require.ErrorIs(t, err, ErrNotAllowed)
	_, err = r.Script(context.Background(), owner, "missing")
	require.ErrorIs(t, err, ErrNotFound)
	assert.NotNil(t, get(t, r, admin, "sc-1"))
	s.fail = errors.New("down")
	_, err = r.Script(context.Background(), owner, "sc-1")
	assert.Error(t, err)
}

func TestPreview_SaysWhatStaysAndChanges(t *testing.T) {
	w := fixture()
	r, s, _, _ := w.r, w.s, w.appr, w.log
	p, err := r.Preview(context.Background(), owner, get(t, r, owner, "sc-1"), " invoices-sync ")
	require.NoError(t, err)
	assert.Empty(t, p.Problem)
	assert.Equal(t, "invoices-sync", p.To)
	assert.Equal(t, 4, p.Outputs)
	assert.False(t, p.WaitsOnPerson)
	assert.Contains(t, strings.Join(p.Stays, "\n"), "Its 4 output files. The next run adds versions to them")
	assert.Contains(t, strings.Join(p.Changes, "\n"), "Its runs are recorded as script:invoices-sync from now on.")
	assert.Contains(t, strings.Join(p.Unchanged, "\n"), "imports sync-invoices-dev as a new automation")

	s.outputs = 1
	s.released["sc-1"] = "orders-portal"
	p, err = r.Preview(context.Background(), agent, get(t, r, owner, "sc-1"), "invoices-sync")
	require.NoError(t, err)
	assert.True(t, p.WaitsOnPerson, "an agent's rename of a released application's part waits")
	assert.Contains(t, strings.Join(p.Stays, "\n"), "the version orders-portal's release pins")
	assert.Contains(t, strings.Join(p.Stays, "\n"), "Its output file. The next run adds versions to it")

	s.outputs = 0
	p, err = r.Preview(context.Background(), owner, get(t, r, owner, "lib-1"), "fmt-helpers")
	require.NoError(t, err)
	assert.Len(t, p.Stays, 2)
	assert.Contains(t, strings.Join(p.Changes, "\n"), "Scripts load it as lib:fmt-helpers@<version> from now on.")
}

func TestPreview_ProblemsAreAnswersNotErrors(t *testing.T) {
	w := fixture()
	r, s, _, _ := w.r, w.s, w.appr, w.log
	s.running["sc-1"] = true
	for to, want := range map[string]string{
		"sync-invoices-dev": "already named",
		"Bad Name":          "lowercase letters, digits, hyphens and underscores",
		"sync-invoices":     "Another automation is named sync-invoices",
		"fresh-name":        "A run of sync-invoices-dev is running",
	} {
		p, err := r.Preview(context.Background(), owner, get(t, r, owner, "sc-1"), to)
		require.NoError(t, err, to)
		assert.Contains(t, p.Problem, want, to)
		assert.Empty(t, p.Changes, to)
	}
}

func TestRename_ALibraryAVersionThatCanRunLoadsIsRefused(t *testing.T) {
	w := fixture()
	r, s, _, _ := w.r, w.s, w.appr, w.log
	s.loaders["fmt-helpers-dev"] = []Loader{
		{ScriptID: "sc-1", Script: "sync-invoices-dev", Owner: "sam@example.com", Version: 12, Why: WhyRelease, Application: "orders-portal"},
		{ScriptID: "sc-3", Script: "month-end", Owner: "dana@example.com", Version: 6, Why: WhyApproved},
	}
	lib := get(t, r, owner, "lib-1")
	p, err := r.Preview(context.Background(), owner, lib, "fmt-helpers")
	require.NoError(t, err)
	assert.Contains(t, p.Problem, "fmt-helpers-dev isn't renamed.")
	assert.Contains(t, p.Problem, "Save a version of each that no longer loads it")
	assert.Len(t, p.Loaders, 2)

	_, err = r.Rename(context.Background(), owner, lib, "fmt-helpers", "")
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
	assert.Len(t, refused.Loaders, 2)
	assert.Empty(t, s.renamed)
	msg := Message(err)
	assert.Contains(t, msg, "sync-invoices-dev (owner sam@example.com): v12, pinned by a release of orders-portal")
	assert.Contains(t, msg, "month-end (owner dana@example.com): v6, the approved version")
}

func TestRename_RenamesAndRecords(t *testing.T) {
	w := fixture()
	r, s, _, log := w.r, w.s, w.appr, w.log
	done, err := r.Rename(context.Background(), owner, get(t, r, owner, "sc-1"), "invoices-sync", "")
	require.NoError(t, err)
	assert.Equal(t, "sc-1", done.ID)
	assert.Equal(t, "invoices-sync", done.Name)
	assert.Equal(t, "sync-invoices-dev", done.RenamedFrom)
	assert.Equal(t, 4, done.Outputs)
	assert.Equal(t, []string{"invoices-sync"}, s.renamed)
	require.Len(t, log.events, 1)
	e := log.events[0]
	assert.Equal(t, "manage_script", e.ToolName)
	assert.Equal(t, "portal", e.Source)
	assert.Equal(t, "sync-invoices-dev", e.Parameters["renamed_from"])
	assert.Equal(t, "invoices-sync", e.Parameters["rename_to"])
	assert.Equal(t, "sc-1", e.Parameters["script_id"])
}

func TestRename_AnAgentsRenameOfAReleasedPartWaitsOnAPerson(t *testing.T) {
	w := fixture()
	r, s, appr, log := w.r, w.s, w.appr, w.log
	ctx := context.Background()
	s.released["sc-1"] = "orders-portal"
	sc := get(t, r, owner, "sc-1")
	_, err := r.Rename(ctx, agent, sc, "invoices-sync", "")
	var wait *WaitingError
	require.ErrorAs(t, err, &wait)
	assert.Empty(t, s.renamed)
	assert.Contains(t, wait.Move.Question(), "An agent asks to rename automation sync-invoices-dev, a part of a released application, to invoices-sync.")
	assert.Equal(t, wait.Move, wait.Waiting())
	assert.Contains(t, wait.Error(), "APPROVAL_REQUIRED")

	filed, err := r.RequestRename(ctx, Actor{Email: "sam@example.com", Agent: true, Persona: "builder"}, wait.Move, "names match now")
	require.NoError(t, err)
	assert.Equal(t, "apr_9", filed.ID)
	assert.Equal(t, approval.PurposeScriptRename, appr.filed[0].Purpose)
	assert.Equal(t, "names match now", appr.filed[0].Reason)

	appr.approved[approval.PurposeScriptRename+"sc-1"+wait.Move.Stamp] = true
	_, err = r.Rename(ctx, agent, sc, "invoices-sync", "")
	require.NoError(t, err, "an approved rename goes through on the agent's next call")
	assert.Equal(t, middleware.SourceMCP, log.events[0].Source)

	_, err = r.Rename(ctx, agent, get(t, r, owner, "sc-1"), "sync-invoices-dev", "")
	require.ErrorAs(t, err, &wait, "renaming back is another rename")
}

func TestRequestRename_WithNoQueue(t *testing.T) {
	w := fixture()
	r, _, _, _ := w.r, w.s, w.appr, w.log
	r.Approvals = nil
	r.PersonaOf = func([]string) string { return "builder" }
	_, err := r.RequestRename(context.Background(), agent, Move{}, "")
	var refused *RefusedError
	require.ErrorAs(t, err, &refused)
}

func TestTool_RenamesThroughTheFlow(t *testing.T) {
	w := fixture()
	r, s, appr, _ := w.r, w.s, w.appr, w.log
	ctx := context.Background()
	res := r.Tool(ctx, nil, owner, get(t, r, owner, "sc-1"), Fields{RenameTo: "invoices-sync"})
	require.False(t, res.IsError, resultText(res))
	assert.Contains(t, resultText(res), `"renamed_from":"sync-invoices-dev"`)

	s.released["sc-1"] = "orders-portal"
	res = r.Tool(ctx, nil, agent, get(t, r, owner, "sc-1"), Fields{RenameTo: "again", Reason: "why"})
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), "APPROVAL_REQUIRED: not done.")
	assert.Contains(t, resultText(res), "Approval request apr_9 is filed")
	require.Len(t, appr.filed, 1)

	res = r.Tool(ctx, nil, owner, get(t, r, owner, "sc-1"), Fields{RenameTo: "sync-invoices"})
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), "Another automation is named sync-invoices")
}

func TestMessageAndDescribe(t *testing.T) {
	assert.Equal(t, "plain", Message(errors.New("plain")))
	assert.Equal(t, "refused", Message(&RefusedError{Msg: "refused"}))
	for why, want := range map[string]string{
		WhyLatest: "the latest saved version", WhyRelease: "pinned by a release", WhyApproved: "the approved version", WhyRun: "a queued or running run",
	} {
		assert.Equal(t, want, Loader{Why: why}.describe())
	}
	assert.Equal(t, []Loader{}, nonNil(nil))
}

func resultText(res *mcp.CallToolResult) string {
	if len(res.Content) == 0 {
		return ""
	}
	tc, _ := res.Content[0].(*mcp.TextContent)
	return tc.Text
}
