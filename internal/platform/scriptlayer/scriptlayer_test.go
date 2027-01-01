package scriptlayer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptcontract"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptexamples"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer/handlercmd"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrec"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// memStore is an in-memory script.Store + script.VersionStore, modeled on the
// PostgreSQL store's contracts: a miss is nil, nil; an edit that changes a
// versioned field snapshots a new applied version and advances the live row.
type memStore struct {
	scripts  map[string]*script.Script
	versions map[string][]script.Version
	// schedules is the schedule half of the store, implemented in
	// schedules_test.go and keyed by schedule id (a script holds several,
	// #2434); scheduleErr makes it fail on demand.
	schedules   map[string]*script.Schedule
	scheduleErr error
	// scheduleReadErr fails only the read-back, so a write that landed can be
	// distinguished from one that did not.
	scheduleReadErr error
	// versionErr fails the current-version lookup, enabledErr the
	// enable/disable write.
	versionErr error
	enabledErr error
	// getByIDErr fails the read of a script by id.
	getByIDErr error
	nextID     int
	// states is the state half of the store (#1537), keyed by script id; a
	// missing entry is revision 0 and {}, as the real store answers. stateErr
	// fails both reads and writes on demand.
	states   map[string]*script.State
	stateErr error
	// hasRuns marks the scripts the paired run store holds history for, which
	// only a delete needs to know: the run queue is a separate fake, and the
	// real store reads all three halves in the delete's own transaction.
	hasRuns map[string]bool
}

func newMemStore() *memStore {
	return &memStore{
		scripts:   map[string]*script.Script{},
		versions:  map[string][]script.Version{},
		schedules: map[string]*script.Schedule{},
		states:    map[string]*script.State{},
		hasRuns:   map[string]bool{},
	}
}

func (m *memStore) GetState(_ context.Context, scriptID string) (*script.State, error) {
	if m.stateErr != nil {
		return nil, m.stateErr
	}
	if st, ok := m.states[scriptID]; ok {
		out := *st
		return &out, nil
	}
	return script.EmptyState(scriptID), nil
}

func (m *memStore) SetState(_ context.Context, scriptID string, value map[string]any, by string) (*script.State, error) {
	if m.stateErr != nil {
		return nil, m.stateErr
	}
	if value == nil {
		value = map[string]any{}
	}
	next := int64(1)
	if prior, ok := m.states[scriptID]; ok {
		next = prior.Revision + 1
	}
	st := &script.State{ScriptID: scriptID, Value: value, Revision: next, UpdatedBy: by, UpdatedAt: time.Now().UTC()}
	m.states[scriptID] = st
	out := *st
	return &out, nil
}

// writeRunState applies one run's state write under the compare-and-set the
// real store's Finish applies, so the integration tests exercise the same
// contract the database enforces.
func (m *memStore) writeRunState(scriptID, runID string, read int64, value map[string]any) (int64, error) {
	current, ok := m.states[scriptID]
	var revision int64
	if ok {
		revision = current.Revision
	}
	if revision != read {
		return 0, &script.StateConflictError{Read: read, Current: revision, WrittenBy: current.WrittenBy()}
	}
	if value == nil {
		value = map[string]any{}
	}
	m.states[scriptID] = &script.State{ScriptID: scriptID, Value: value, Revision: revision + 1, RunID: runID, UpdatedAt: time.Now().UTC()}
	return revision + 1, nil
}

func (m *memStore) Create(_ context.Context, sc *script.Script, author script.Author) error {
	m.nextID++
	sc.ID = fmt.Sprintf("script_%d", m.nextID)
	sc.Version = 1
	if sc.Status == "" {
		// The real store's Create defaults the status: every script starts in
		// service.
		sc.Status = script.StatusActive
	}
	// The real store decides whether a script is a library once, from the
	// source it is created with (#1941).
	sc.Library = scriptlib.SourceIsLibrary(sc.Source)
	stored := *sc
	m.scripts[sc.ID] = &stored
	m.snapshot(sc, author, script.VersionStatusApplied)
	return nil
}

// LibrarySource answers as the real store does: one saved version of a
// library, by name.
func (m *memStore) LibrarySource(_ context.Context, name string, version int) (string, error) {
	for id, sc := range m.scripts {
		if sc.Name != name || !sc.Library {
			continue
		}
		for _, v := range m.versions[id] {
			if v.Version == version {
				return v.Source, nil
			}
		}
	}
	return "", scriptlib.ErrNotFound
}

func (m *memStore) snapshot(sc *script.Script, author script.Author, status string) {
	m.versions[sc.ID] = append(m.versions[sc.ID], script.Version{
		ID: fmt.Sprintf("sver_%s_%d", sc.ID, sc.Version), ScriptID: sc.ID, Version: sc.Version,
		DisplayName: sc.DisplayName, Description: sc.Description, Category: sc.Category,
		Source: sc.Source,
		Params: sc.Params, Tags: sc.Tags, Author: author.Email, AuthorRoles: author.Roles,
		Status: status, CreatedAt: time.Now().UTC(),
		ChangeSummary: sc.ChangeSummary, ChangeAgreedBy: sc.ChangeAgreedBy,
	})
	if sc.ChangeSummary != "" {
		// The real store stamps the agreement with the time of the save.
		at := time.Now().UTC()
		m.versions[sc.ID][len(m.versions[sc.ID])-1].ChangeAgreedAt = &at
	}
}

func (m *memStore) GetByName(_ context.Context, owner, name string) (*script.Script, error) {
	if owner == "" {
		return nil, nil //nolint:nilnil // Store contract: nil, nil means not found
	}
	for _, sc := range m.scripts {
		if sc.Name == name && sc.OwnerEmail == owner {
			out := *sc
			return &out, nil
		}
	}
	return nil, nil //nolint:nilnil // Store contract: nil, nil means not found
}

func (m *memStore) GetByID(_ context.Context, id string) (*script.Script, error) {
	if m.getByIDErr != nil {
		return nil, m.getByIDErr
	}
	sc, ok := m.scripts[id]
	if !ok {
		return nil, nil //nolint:nilnil // Store contract: nil, nil means not found
	}
	out := *sc
	return &out, nil
}

func (m *memStore) Update(_ context.Context, sc *script.Script) error {
	if _, ok := m.scripts[sc.ID]; !ok {
		return fmt.Errorf("script %s not found", sc.ID)
	}
	stored := *sc
	m.scripts[sc.ID] = &stored
	return nil
}

// Delete models the real store's cascade and its report of it: everything
// keyed by the script goes, and what was there is what the answer names.
func (m *memStore) Delete(_ context.Context, id string) (script.Removed, error) {
	if _, ok := m.scripts[id]; !ok {
		return script.Removed{}, fmt.Errorf("delete script %s: %w", id, script.ErrNotFound)
	}
	hadSchedule := false
	for sid, sched := range m.schedules {
		if sched.ScriptID == id {
			hadSchedule = true
			delete(m.schedules, sid)
		}
	}
	_, hadState := m.states[id]
	rm := script.Removed{Handlers: hadSchedule, Runs: m.hasRuns[id], State: hadState}
	delete(m.scripts, id)
	delete(m.versions, id)
	delete(m.states, id)
	return rm, nil
}

func (m *memStore) List(_ context.Context, filter script.ListFilter) ([]script.Script, error) {
	out := []script.Script{}
	for _, sc := range slices.SortedFunc(maps.Values(m.scripts), func(a, b *script.Script) int {
		return strings.Compare(a.Name, b.Name)
	}) {
		if filter.OwnerEmail != "" && sc.OwnerEmail != filter.OwnerEmail {
			continue
		}
		// The facet axes model the real store's operators: the category is an
		// equality and the tags are an OVERLAP, so naming two tags asks for the
		// scripts carrying either (#1369).
		if filter.Category != "" && sc.Category != filter.Category {
			continue
		}
		if filter.IDs != nil && !slices.Contains(filter.IDs, sc.ID) {
			continue
		}
		if len(filter.Tags) > 0 && !slices.ContainsFunc(filter.Tags, func(t string) bool {
			return slices.Contains(sc.Tags, t)
		}) {
			continue
		}
		out = append(out, *sc)
	}
	if filter.Limit > 0 && len(out) > filter.Limit {
		out = out[:filter.Limit]
	}
	return out, nil
}

// Count models the real store's contract: the same predicate as List, with no
// limit applied.
func (m *memStore) Count(ctx context.Context, filter script.ListFilter) (int, error) {
	filter.Limit = 0
	rows, err := m.List(ctx, filter)
	return len(rows), err
}

func (*memStore) CountScheduled(context.Context, script.ListFilter) (int, error) {
	return 0, nil
}

// Transfer models the real store: the owner moves and the move is snapshotted
// unconditionally, because the roles captured on that version are what the
// script now runs with.
func (m *memStore) Transfer(_ context.Context, req script.TransferRequest, author script.Author) (script.Transferred, error) {
	stored, ok := m.scripts[req.ID]
	if !ok {
		return script.Transferred{}, fmt.Errorf("script %s not found", req.ID)
	}
	moved := *stored
	if err := moved.Transfer(req.NewOwnerEmail); err != nil {
		return script.Transferred{}, err
	}
	for _, other := range m.scripts {
		if other.ID != req.ID && other.Name == moved.Name && other.OwnerEmail == moved.OwnerEmail {
			return script.Transferred{}, fmt.Errorf("a script named %q already belongs to %s: %w",
				moved.Name, moved.OwnerEmail, script.ErrNameTaken)
		}
	}
	moved.Version++
	m.scripts[req.ID] = &moved
	m.snapshot(&moved, author, script.VersionStatusApplied)
	return script.Transferred{}, nil
}

func (m *memStore) UpdateWithVersion(ctx context.Context, sc *script.Script, author script.Author) error {
	before, ok := m.scripts[sc.ID]
	if !ok {
		return fmt.Errorf("script %s not found", sc.ID)
	}
	if script.SnapshotChanged(before, sc) {
		sc.Version = len(m.versions[sc.ID]) + 1
		m.snapshot(sc, author, script.VersionStatusApplied)
	}
	return m.Update(ctx, sc)
}

// UpdateTogether models the real store: a script that moved since it was read
// refuses every edit, and none is written before all are checked.
func (m *memStore) UpdateTogether(ctx context.Context, edits []script.Edit) error {
	for _, e := range edits {
		if live, ok := m.scripts[e.After.ID]; !ok || live.Version != e.Before.Version {
			return fmt.Errorf("script %q changed after this call read it: %w", e.Before.Name, script.ErrVersionConflict)
		}
	}
	for _, e := range edits {
		if err := m.UpdateWithVersion(ctx, e.After, e.Author); err != nil {
			return err
		}
	}
	return nil
}

// ListVersions answers newest first, as the PostgreSQL store's ORDER BY
// version DESC does. The fake appends in save order, so it reverses on the way
// out rather than leaving the ordering half of the contract to the caller.
func (m *memStore) ListVersions(_ context.Context, scriptID string) ([]script.Version, error) {
	history := slices.Clone(m.versions[scriptID])
	slices.Reverse(history)
	return history, nil
}

func (m *memStore) GetVersionByID(_ context.Context, id string) (*script.Version, error) {
	for _, versions := range m.versions {
		for _, v := range versions {
			if v.ID == id {
				out := v
				return &out, nil
			}
		}
	}
	return nil, nil //nolint:nilnil // VersionStore contract: nil, nil means not found
}

func (m *memStore) GetVersion(_ context.Context, scriptID string, version int) (*script.Version, error) {
	if m.versionErr != nil {
		return nil, m.versionErr
	}
	for _, v := range m.versions[scriptID] {
		if v.Version == version {
			out := v
			return &out, nil
		}
	}
	return nil, nil //nolint:nilnil // VersionStore contract: nil, nil means not found
}

// callerCtx returns a context carrying an authenticated caller. The roles are
// part of the identity rather than decoration: every version an author writes
// records the roles they held, and a run of that version presents exactly
// those roles.
func callerCtx(email, persona string) context.Context {
	pc := middleware.NewPlatformContext("req_1")
	pc.UserID, pc.UserEmail, pc.PersonaName = "user-"+email, email, persona
	pc.IsAdmin = persona == "admin"
	pc.Roles = []string{persona}
	return middleware.WithPlatformContext(context.Background(), pc)
}

func authorCtx() context.Context { return callerCtx("jane@example.com", "analyst") }
func adminCtx() context.Context  { return callerCtx("admin@example.com", "admin") }

// newHandle builds a Handle over an in-memory store.
func newHandle() (*Handle, *memStore) {
	store := newMemStore()
	return New(Config{Store: store}), store
}

// resultText returns a tool result's first text block.
func resultText(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}

// resultFields decodes a JSON tool result.
func resultFields(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(resultText(res)), &out), resultText(res))
	return out
}

// call runs one manage_script command.
func call(t *testing.T, h *Handle, ctx context.Context, input manageScriptInput) *mcp.CallToolResult { //nolint:revive // t first is the testing convention this file follows throughout
	t.Helper()
	res, _, err := h.handleManageScript(ctx, input)
	require.NoError(t, err)
	return res
}

// inMain puts a fixture's statements in the main() a script created since #1944
// keeps its work in, so the fixture reads as the work it does.
func inMain(body string) string {
	lines := []string{"def main():", `    """Runs the fixture."""`}
	for l := range strings.SplitSeq(strings.Trim(body, "\n"), "\n") {
		if strings.TrimSpace(l) != "" {
			l = "    " + l
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, "\n") + "\n"
}

// tested gives a fixture the test a script created since #1939 is saved with:
// one that calls main() with no recording and asserts it called no tool, which
// a fixture making no host call passes with every statement reached.
func tested(source string) string {
	return source + "\ndef test_main():\n    \"\"\"Runs main, which calls no tool.\"\"\"\n    main()\n    assert.eq(testing.outputs().calls, [])\n"
}

// createDaily creates a working script owned by the author.
func createDaily(t *testing.T, h *Handle) *mcp.CallToolResult {
	t.Helper()
	return call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "daily", DisplayName: "Daily",
		Source: tested(inMain("print(\"hello\")\n")),
	})
}

// createAdmins creates a script an administrator wrote and owns.
func createAdmins(t *testing.T, h *Handle) *mcp.CallToolResult {
	t.Helper()
	return call(t, h, adminCtx(), manageScriptInput{
		Command: cmdCreate, Name: "shared", DisplayName: "Shared",
		Source: tested(inMain("print(\"hello\")\n")),
	})
}

// TestCreate_StartsActiveAndRuns pins that a saved script is a runnable script:
// there is no draft state and nothing to approve, so create lands version 1 as
// the version run_script executes.
func TestCreate_StartsActiveAndRuns(t *testing.T) {
	h, store := newHandle()
	res := createDaily(t, h)
	require.False(t, res.IsError, resultText(res))

	fields := resultFields(t, res)
	assert.Equal(t, "created", fields["status"])
	assert.EqualValues(t, 1, fields["version"])
	assert.Contains(t, fields["next"], "run_script")
	require.Len(t, store.scripts, 1)
	for _, sc := range store.scripts {
		assert.Equal(t, script.StatusActive, sc.Status)
		assert.Equal(t, "jane@example.com", sc.OwnerEmail)

		v, err := store.GetVersion(context.Background(), sc.ID, sc.Version)
		require.NoError(t, err)
		require.NotNil(t, v, "the version run_script loads exists from the first save")
		assert.Equal(t, script.VersionStatusApplied, v.Status)
		assert.Equal(t, []string{"analyst"}, v.AuthorRoles,
			"the version records the authority its runs present")
	}
}

// TestCreate_SharedScriptStartsActiveToo pins that scope does not change the
// lifecycle: a global script an administrator saves is in service on save.
func TestCreate_SharedScriptStartsActiveToo(t *testing.T) {
	h, store := newHandle()
	res := createAdmins(t, h)
	require.False(t, res.IsError, resultText(res))

	require.Len(t, store.scripts, 1)
	for _, sc := range store.scripts {
		assert.Equal(t, script.StatusActive, sc.Status)
		assert.NoError(t, script.RefuseRun(sc), "nothing gates a freshly saved script")
	}
}

// TestCreate_RefusesSourceThatDoesNotParse pins the rule that an unparseable
// script never reaches the store, so every stored version is one a reviewer
// could read.
func TestCreate_RefusesSourceThatDoesNotParse(t *testing.T) {
	h, store := newHandle()
	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "broken", Source: "import os\n",
	})
	fields := resultFields(t, res)
	assert.Equal(t, "invalid", fields["status"])
	assert.Contains(t, resultText(res), "import")
	assert.Empty(t, store.scripts)
}

func TestCreate_Refusals(t *testing.T) {
	cases := []struct {
		name    string
		ctx     context.Context
		input   manageScriptInput
		wantErr string
	}{
		{"no name", authorCtx(), manageScriptInput{Command: cmdCreate, Source: tested(inMain("print(1)\n"))}, "name is required"},
		{"no source", authorCtx(), manageScriptInput{Command: cmdCreate, Name: "a"}, "source is required"},
		{"bad params", authorCtx(), manageScriptInput{Command: cmdCreate, Name: "a", Source: tested(inMain("print(1)\n")), Params: []script.Param{{Name: "A"}}}, "lowercase letter"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newHandle()
			res := call(t, h, tc.ctx, tc.input)
			assert.True(t, res.IsError, resultText(res))
			assert.Contains(t, resultText(res), tc.wantErr)
		})
	}
}

// TestCreate_NamesAreUniquePerOwner proves two people may each keep a script
// under the same name, which is what makes a name their own to choose.
func TestCreate_NamesAreUniquePerOwner(t *testing.T) {
	h, store := newHandle()
	createDaily(t, h)

	res := call(t, h, callerCtx("bob@example.com", "analyst"), manageScriptInput{
		Command: cmdCreate, Name: "daily", Source: tested(inMain("print(1)\n")),
	})

	require.False(t, res.IsError, resultText(res))
	assert.Len(t, store.scripts, 2)
}

// partEnvironments is the application holding every script of a test: dev
// runs version 1 of it, prod none yet.
type partEnvironments struct{ appenv.DraftResolver }

func (partEnvironments) EnvironmentsOf(context.Context, string) ([]appenv.Script, error) {
	return []appenv.Script{{OK: true, Environment: "dev", Version: 1}, {OK: true, Environment: "prod", Last: true, ReleasedOnly: true}}, nil
}

// TestUpdate_APartSaysWhatEachEnvironmentRuns is #3105: an update of an
// application part answers that the saved version does not run, naming the
// version each environment runs.
func TestUpdate_APartSaysWhatEachEnvironmentRuns(t *testing.T) {
	store := newMemStore()
	h := New(Config{Store: store, Environments: partEnvironments{}})
	createDaily(t, h)

	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Source: tested(inMain("print(\"changed\")\n")),
	})
	require.False(t, res.IsError, resultText(res))
	msg, _ := resultFields(t, res)["message"].(string)
	assert.Contains(t, msg, "Saved as version 2, which is not running")
	assert.Contains(t, msg, "dev runs version 1 and prod runs none of its versions")
}

// TestUpdate_AppliesToTheLiveRowAndAdvancesTheVersion pins the one-edit-path
// rule: an edit lands on the live record, the version advances to it, and the
// saved source is the source a run executes.
func TestUpdate_AppliesToTheLiveRowAndAdvancesTheVersion(t *testing.T) {
	h, store := newHandle()
	createDaily(t, h)

	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Source: tested(inMain("print(\"changed\")\n")),
	})
	require.False(t, res.IsError, resultText(res))
	fields := resultFields(t, res)
	assert.Equal(t, "updated", fields["status"])
	assert.EqualValues(t, 2, fields["version"])
	assert.Contains(t, fields["message"], "this version is what runs now")
	for _, sc := range store.scripts {
		assert.Equal(t, tested(inMain("print(\"changed\")\n")), sc.Source)
		assert.Equal(t, 2, sc.Version)

		v, err := store.GetVersion(context.Background(), sc.ID, sc.Version)
		require.NoError(t, err)
		require.NotNil(t, v)
		assert.Equal(t, tested(inMain("print(\"changed\")\n")), v.Source,
			"the version the run gate points at carries the edited source")
	}
}

// TestUpdate_AppliesDirectlyToASharedScript pins that an admin's edit of a
// shared script lands live rather than waiting on anything: there is no review
// state between a save and the version that runs.
func TestUpdate_AppliesDirectlyToASharedScript(t *testing.T) {
	h, store := newHandle()
	createAdmins(t, h)

	res := call(t, h, adminCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "shared", Source: tested(inMain("print(\"changed\")\n")),
	})
	require.False(t, res.IsError, resultText(res))
	fields := resultFields(t, res)
	assert.Equal(t, "updated", fields["status"])
	assert.EqualValues(t, 2, fields["version"])
	for _, sc := range store.scripts {
		assert.Equal(t, tested(inMain("print(\"changed\")\n")), sc.Source, "the live row serves the edited source")
	}
}

// TestUpdate_DoesNotClaimADisabledScriptRuns keeps the tool's answer honest:
// the run gate refuses a disabled script whatever was just saved, so a save
// that said it runs would be a false statement an author acts on.
func TestUpdate_DoesNotClaimADisabledScriptRuns(t *testing.T) {
	h, _ := newHandle()
	createDaily(t, h)

	no := false
	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Description: "quieter", Enabled: &no,
	})
	require.False(t, res.IsError, resultText(res))

	message, _ := resultFields(t, res)["message"].(string)
	assert.Contains(t, message, "Nothing executes this script: the script is disabled")
	assert.NotContains(t, message, "runs now")
}

// TestUpdate_DoesNotClaimADeprecatedScriptRuns is the other state the run gate
// refuses whatever was just saved.
func TestUpdate_DoesNotClaimADeprecatedScriptRuns(t *testing.T) {
	h, _ := newHandle()
	createDaily(t, h)
	res := call(t, h, adminCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", OwnerEmail: "jane@example.com",
		Status: script.StatusDeprecated,
	})
	require.False(t, res.IsError, resultText(res))

	res = call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Source: tested(inMain("print(\"changed\")\n")),
	})
	require.False(t, res.IsError, resultText(res))
	message, _ := resultFields(t, res)["message"].(string)
	assert.Contains(t, message, "is deprecated")
}

func TestUpdate_Authorization(t *testing.T) {
	h, _ := newHandle()
	createDaily(t, h)

	other := callerCtx("bob@example.com", "analyst")
	res := call(t, h, other, manageScriptInput{Command: cmdUpdate, Name: "daily", DisplayName: "x"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "not found", "another user's personal script is not even visible")

	res = call(t, h, other, manageScriptInput{
		Command: cmdUpdate, Name: "daily", OwnerEmail: "jane@example.com", DisplayName: "x",
	})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "only a script's owner or an administrator can run, schedule, change")

	// The lifecycle status is admin-only even for the owner.
	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdUpdate, Name: "daily", Status: script.StatusDeprecated})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "only admins can change a script's lifecycle status")
}

func TestUpdate_FieldsAndFlags(t *testing.T) {
	h, store := newHandle()
	createDaily(t, h)

	no := false
	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", DisplayName: "New", Description: "d",
		Tags: []string{"sales"}, Enabled: &no,
		Params: []script.Param{{Name: "day", Type: script.ParamTypeDate, Required: true}},
	})
	require.False(t, res.IsError, resultText(res))
	for _, sc := range store.scripts {
		assert.Equal(t, "New", sc.DisplayName)
		assert.Equal(t, "d", sc.Description)
		assert.Equal(t, []string{"sales"}, sc.Tags)
		assert.False(t, sc.Enabled, "enabled is a pointer so false is distinguishable from unsent")
		assert.Len(t, sc.Params, 1)
	}

	res = call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Params: []script.Param{{Name: "Day"}},
	})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "lowercase letter")

	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdUpdate, Name: "daily", Source: "import os\n"})
	assert.Equal(t, "invalid", resultFields(t, res)["status"])
}

func TestUpdate_AdminStatusTransition(t *testing.T) {
	h, store := newHandle()
	createAdmins(t, h)

	res := call(t, h, adminCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "shared", Status: script.StatusDeprecated,
	})
	require.False(t, res.IsError, resultText(res))
	for _, sc := range store.scripts {
		assert.Equal(t, script.StatusDeprecated, sc.Status)
	}

	// Deprecation is an operational judgement an operator can reverse.
	res = call(t, h, adminCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "shared", Status: script.StatusActive,
	})
	require.False(t, res.IsError, resultText(res))
	for _, sc := range store.scripts {
		assert.Equal(t, script.StatusActive, sc.Status)
	}
}

// TestDelete_AnOwnerDeletesTheirOwnPersonalScript: nobody else could see it,
// run it, or notice it go, so it takes its schedule and history with it.
func TestDelete_AnOwnerDeletesTheirOwnPersonalScript(t *testing.T) {
	h, store := newHandle()
	createDaily(t, h)

	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdDelete, Name: "daily"})
	require.False(t, res.IsError, resultText(res))
	assert.Empty(t, store.scripts)
}

// TestDelete_TakesTheScriptAndItsHistory: a script is one person's, so its
// owner deleting it costs nobody else a schedule or a history.
func TestDelete_TakesTheScriptAndItsHistory(t *testing.T) {
	h, store := newHandle()
	createDaily(t, h)

	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdDelete, Name: "daily"})

	require.False(t, res.IsError, resultText(res))
	assert.Empty(t, store.scripts)
}

// TestDelete_ReportsWhatWentAndWhatStayed is the tool half of #1593. The
// portal route explained the cascade while this surface answered a bare
// status, so an agent deleting a script for somebody had nothing to tell them
// about the schedule and history it destroyed. Both surfaces now answer the
// sentence script.DeleteMessage composes, over what the store reports the
// removal actually took.
func TestDelete_ReportsWhatWentAndWhatStayed(t *testing.T) {
	h, store := newHandle()
	createDaily(t, h)
	id := onlyScriptID(t, store)
	store.schedules["sched_1"] = &script.Schedule{ID: "sched_1", ScriptID: id, CronSpec: "0 * * * *", Enabled: true}
	store.states[id] = &script.State{ScriptID: id, Value: map[string]any{"cursor": 1}, Revision: 1}
	store.hasRuns[id] = true

	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdDelete, Name: "daily"})

	require.False(t, res.IsError, resultText(res))
	message, _ := resultFields(t, res)["message"].(string)
	assert.Equal(t, script.DeleteMessage("daily", script.Removed{
		Handlers: true, Runs: true, State: true,
	}), message)
	assert.Contains(t, message, "remain",
		"an agent relaying the delete has to be able to say what survived it")
}

// TestDelete_DoesNotNameASchedulelessScriptsSchedule holds criterion 3 on this
// surface: what the script never had is not reported as destroyed.
func TestDelete_DoesNotNameASchedulelessScriptsSchedule(t *testing.T) {
	h, _ := newHandle()
	createDaily(t, h)

	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdDelete, Name: "daily"})

	require.False(t, res.IsError, resultText(res))
	message, _ := resultFields(t, res)["message"].(string)
	assert.Equal(t, script.DeleteMessage("daily", script.Removed{}), message)
	assert.NotContains(t, message, "schedule")
	assert.NotContains(t, message, "state it carried")
}

// onlyScriptID names the single script the fake holds, for a test that has to
// address it by the id the store assigned.
func onlyScriptID(t *testing.T, store *memStore) string {
	t.Helper()
	require.Len(t, store.scripts, 1)
	for id := range store.scripts {
		return id
	}
	return ""
}

// TestDelete_RefusedForAnotherPersonsScript: somebody who does not own a script
// is not told it is there, while an administrator is unrestricted.
func TestDelete_RefusedForAnotherPersonsScript(t *testing.T) {
	h, store := newHandle()
	createDaily(t, h)

	res := call(t, h, callerCtx("bob@example.com", "analyst"),
		manageScriptInput{Command: cmdDelete, Name: "daily"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "not found")
	assert.Len(t, store.scripts, 1)

	res = call(t, h, adminCtx(), manageScriptInput{
		Command: cmdDelete, Name: "daily", OwnerEmail: "jane@example.com",
	})
	require.False(t, res.IsError, resultText(res))
	assert.Empty(t, store.scripts)
}

// TestGet_ReportsTheExecutionGate pins the executable_note: it answers with
// the run gate's own reading, so a reader learns whether run_script would
// execute the script and why not when it would refuse.
func TestGet_ReportsTheExecutionGate(t *testing.T) {
	h, store := newHandle()
	createAdmins(t, h)

	fields := resultFields(t, call(t, h, adminCtx(), manageScriptInput{Command: cmdGet, Name: "shared"}))
	assert.Contains(t, fields["executable_note"], "run_script",
		"a saved script runs, and the note says with what")

	for _, sc := range store.scripts {
		sc.Enabled = false
	}
	fields = resultFields(t, call(t, h, adminCtx(), manageScriptInput{Command: cmdGet, Name: "shared"}))
	assert.Contains(t, fields["executable_note"], "disabled",
		"the note carries the run gate's refusal in its own words")
}

// TestGet_ResolvesABuiltInExample covers the seeded examples: an author reads a
// worked script with the same command they read their own with.
func TestGet_ResolvesABuiltInExample(t *testing.T) {
	h, _ := newHandle()
	for _, ex := range scriptexamples.All {
		fields := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdGet, Name: ex.Name}))
		assert.Equal(t, true, fields["builtin"])
		assert.NotEmpty(t, fields["source"])
	}
}

func TestGet_NotFound(t *testing.T) {
	h, _ := newHandle()
	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdGet, Name: "nope"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "not found")

	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdGet})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "name is required")
}

// TestList_ShowsEveryScript proves the listing is the platform's, not the
// caller's (#1795): an agent asked to write a weekly report can see that one
// already exists rather than writing a second copy of it.
//
// What makes that safe is the projection, which is asserted here beside it: a
// row says a script exists, who owns it and what it says about itself, and
// carries no source. The read path is unchanged and still refuses somebody
// else's script (TestRead_HidesAnotherPersonsScript), so this widens what can
// be discovered without widening what can be read.
func TestList_ShowsEveryScript(t *testing.T) {
	h, _ := newHandle()
	createDaily(t, h) // jane's
	call(t, h, adminCtx(), manageScriptInput{Command: cmdCreate, Name: "admin-private", Source: tested(inMain("print(1)\n"))})
	call(t, h, callerCtx("bob@example.com", "analyst"), manageScriptInput{
		Command: cmdCreate, Name: "bobs-report", Source: tested(inMain("print(1)\n")),
	})

	fields := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdList}))
	assert.ElementsMatch(t, []string{"daily", "admin-private", "bobs-report"}, listedNames(t, fields),
		"a caller lists every script on the platform, not only their own")

	items, ok := fields["scripts"].([]any)
	require.True(t, ok)
	for _, item := range items {
		row, ok := item.(map[string]any)
		require.True(t, ok)
		_, hasSource := row["source"]
		assert.False(t, hasSource, "a listed row never carries the script's source")
	}

	fields = resultFields(t, call(t, h, adminCtx(), manageScriptInput{Command: cmdList}))
	assert.EqualValues(t, 3, fields["count"], "an admin sees the same three")
}

// listedNames extracts the script names from a list response.
func listedNames(t *testing.T, fields map[string]any) []string {
	t.Helper()
	items, ok := fields["scripts"].([]any)
	require.True(t, ok)
	names := make([]string, 0, len(items))
	for _, item := range items {
		row, ok := item.(map[string]any)
		require.True(t, ok)
		name, _ := row["name"].(string)
		names = append(names, name)
	}
	return names
}

// TestRead_AnotherPersonsDefinitionIsReadable holds #1866: a script's
// definition, its source and history included, is readable by every caller
// who names its owner, and what it did and does -- its runs, its state, a run
// of it, an edit -- stays with the owner and an administrator.
func TestRead_AnotherPersonsDefinitionIsReadable(t *testing.T) {
	h, store := newHandle()
	withHandlers(h, store, nil, nil)
	bob := callerCtx("bob@example.com", "data-engineer")
	call(t, h, bob, manageScriptInput{Command: cmdCreate, Name: "bobs-report", Source: tested(inMain("print(1)\n"))})
	call(t, h, bob, manageScriptInput{Command: cmdUpdate, Name: "bobs-report", Source: tested(inMain("print(2)\n"))})

	// A name is its owner's; without owner_email the caller's own is meant.
	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdGet, Name: "bobs-report"})
	require.True(t, res.IsError)
	assert.Contains(t, resultText(res), "not found")

	named := manageScriptInput{Name: "bobs-report", OwnerEmail: "bob@example.com"}
	read := func(command string) map[string]any {
		t.Helper()
		in := named
		in.Command = command
		res := call(t, h, authorCtx(), in)
		require.False(t, res.IsError, "%s: %s", command, resultText(res))
		return resultFields(t, res)
	}
	got := read(cmdGet)
	assert.Equal(t, tested(inMain("print(2)\n")), got[fieldSource])
	assert.NotContains(t, got, "live_runs", "the runs are the owner's")
	assert.Contains(t, read(cmdGetContent)["content"], "print(2)")
	assert.Contains(t, fmt.Sprint(read(cmdDiff)), "print(1)")
	versions, _ := read(cmdVersions)["versions"].([]any)
	require.Len(t, versions, 2)
	for _, v := range versions {
		assert.NotContains(t, v, "author_roles", "the roles a version was saved with are its author's")
	}

	// A run's reads are held the same way, where a deployment keeps runs
	// (TestRunReads_AreTheOwnersAndTheAdmins).
	for _, command := range []string{cmdState, cmdUpdate, cmdDelete, handlercmd.Set, handlercmd.List} {
		in := named
		in.Command, in.DisplayName = command, "x"
		res := call(t, h, authorCtx(), in)
		require.True(t, res.IsError, command)
		assert.Contains(t, resultText(res), "only a script's owner or an administrator", command)
	}

	// The owner and an administrator see the runs and the roles.
	for _, ctx := range []context.Context{bob, adminCtx()} {
		in := named
		in.Command = cmdGet
		assert.Contains(t, resultFields(t, call(t, h, ctx, in)), "live_runs")
		in.Command = cmdVersions
		owned, _ := resultFields(t, call(t, h, ctx, in))["versions"].([]any)
		require.NotEmpty(t, owned)
		assert.Contains(t, owned[0], "author_roles")
	}
}

func TestUnknownCommand(t *testing.T) {
	h, _ := newHandle()
	res := call(t, h, authorCtx(), manageScriptInput{Command: "frobnicate"})
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "unknown command")
}

func TestHelp_StatesTheDialectAndTheExamples(t *testing.T) {
	h, _ := newHandle()
	fields := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdHelp}))

	dialect, ok := fields["dialect"].(string)
	require.True(t, ok)
	for _, want := range []string{"platform.query", "run.fire_time", "There is no module system", "while", "deterministic"} {
		assert.Contains(t, strings.ToLower(dialect), strings.ToLower(want))
	}
	assert.Len(t, fields["examples"], len(scriptexamples.All))
}

// Help carries the built-in authoring pages, so the tool an agent is told to
// call before writing its first script is the tool that names the reading
// (#1476). The references are slugs: a built-in page's row id is generated per
// deployment, so an id here would resolve nowhere but the deployment it was
// read from.
func TestHelp_PointsAtTheBuiltInPages(t *testing.T) {
	h, _ := newHandle()
	fields := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdHelp}))

	seeAlso, ok := fields["see_also"].([]any)
	require.True(t, ok, "help returned no see_also list: %+v", fields["see_also"])
	require.Len(t, seeAlso, len(scriptcontract.KnowledgePages))

	for i, raw := range seeAlso {
		entry, ok := raw.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, scriptcontract.KnowledgePages[i].Slug, entry["slug"])
		assert.Equal(t, "mcp:knowledge_page:"+scriptcontract.KnowledgePages[i].Slug, entry["reference"])
		assert.NotEmpty(t, entry["summary"])
	}
	assert.Contains(t, fields["read_a_page"], "fetch")
}

// TestHelp_SaysWhoAFailedRunAlerts: an agent reads before it writes a script
// that the platform tells people of a failed run (#3762), and gets each of the
// texts that are the same everywhere.
func TestHelp_SaysWhoAFailedRunAlerts(t *testing.T) {
	h, _ := newHandle()
	fields := resultFields(t, call(t, h, authorCtx(), manageScriptInput{Command: cmdHelp}))

	assert.Contains(t, fields["failed_runs"], "alerts the script's owner")
	assert.Contains(t, fields["failed_runs"], "Admin, Settings, Failed runs")
	for name := range scriptcontract.Guidance() {
		assert.NotEmpty(t, fields[name], name)
	}
}

// TestNilHandleIsSafe covers the deployment shapes that register nothing: no
// handle at all, and a handle with no database to keep a script in.
func TestNilHandleIsSafe(t *testing.T) {
	var h *Handle
	h.RegisterTool(nil)

	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "v0"}, nil)
	New(Config{}).RegisterTool(server)

	tools := listToolNames(t, server)
	assert.NotContains(t, tools, ToolNameManageScript,
		"a deployment with no database registers no script tool")
}

// listToolNames returns the tools a server advertises.
func listToolNames(t *testing.T, server *mcp.Server) []string {
	t.Helper()
	ctx := context.Background()
	t1, t2 := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, t1, nil)
	require.NoError(t, err)
	defer func() { _ = serverSession.Close() }()
	client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "v0"}, nil)
	session, err := client.Connect(ctx, t2, nil)
	require.NoError(t, err)
	defer func() { _ = session.Close() }()

	res, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestResolveEmail_Anonymous(t *testing.T) {
	assert.Equal(t, "anonymous", resolveEmail(context.Background()))
}

// TestCreate_CarriesTheCategory proves the axis reaches the record from the
// tool, alongside the tags it has always carried (#1369).
func TestCreate_CarriesTheCategory(t *testing.T) {
	h, store := newHandle()

	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "daily", Source: tested(inMain("print(1)\n")),
		Category: new("reporting"), Tags: []string{"sales"},
	})

	require.False(t, res.IsError, resultText(res))
	for _, sc := range store.scripts {
		assert.Equal(t, "reporting", sc.Category)
		assert.Equal(t, []string{"sales"}, sc.Tags)
	}
}

// TestCreate_RefusesACategoryThatIsNotASlug keeps one category from being
// filed three ways. The check is the domain's, applied to the whole record, so
// the tool and the portal refuse the same input.
func TestCreate_RefusesACategoryThatIsNotASlug(t *testing.T) {
	h, _ := newHandle()

	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "daily", Source: tested(inMain("print(1)\n")), Category: new("Sales Reports"),
	})

	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "category must be at most 31 characters")
}

// TestUpdate_CarriesTheCategory proves the filing axis reaches the record from
// the tool: filing a script applies directly, as every edit does (#1369).
func TestUpdate_CarriesTheCategory(t *testing.T) {
	h, store := newHandle()
	createAdmins(t, h)

	res := call(t, h, adminCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "shared", Category: new("reporting"),
	})

	require.False(t, res.IsError, resultText(res))
	fields := resultFields(t, res)
	assert.Equal(t, "updated", fields["status"])
	for _, sc := range store.scripts {
		assert.Equal(t, "reporting", sc.Category)
	}
}

// TestUpdate_ClearsACategoryWhenAskedTo proves the axis can be UNSET through
// the tool, not only set. An agent told to unfile a script must not be answered
// "updated" over a record that still carries the category: the field is a
// pointer for exactly this, as the tag list beside it has always been a nil-able
// slice.
func TestUpdate_ClearsACategoryWhenAskedTo(t *testing.T) {
	h, store := newHandle()
	call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "daily", Source: tested(inMain("print(1)\n")),
		Category: new("reporting"), Tags: []string{"sales"},
	})

	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Category: new(""), Tags: []string{},
	})

	require.False(t, res.IsError, resultText(res))
	for _, sc := range store.scripts {
		assert.Empty(t, sc.Category)
		assert.Empty(t, sc.Tags)
	}

	// And an update that does not mention the category leaves it alone.
	call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Category: new("finance"),
	})
	res = call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", DisplayName: "Daily",
	})
	require.False(t, res.IsError, resultText(res))
	for _, sc := range store.scripts {
		assert.Equal(t, "finance", sc.Category)
	}
}

// TestUpdate_CarriesTheLongDescriptionAdvisory proves the signal travels with a
// SUCCESSFUL write: the description is stored and the response suggests where
// the prose might live better.
func TestUpdate_CarriesTheLongDescriptionAdvisory(t *testing.T) {
	h, store := newHandle()
	createDaily(t, h)
	long := strings.Repeat("x", 20_000)

	res := call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Description: long,
	})

	require.False(t, res.IsError, resultText(res))
	notice, _ := resultFields(t, res)["description_notice"].(string)
	assert.Contains(t, notice, "knowledge page")
	for _, sc := range store.scripts {
		assert.Equal(t, long, sc.Description, "the advisory must not have blocked the write")
	}

	// An ordinary description carries no advisory at all.
	res = call(t, h, authorCtx(), manageScriptInput{
		Command: cmdUpdate, Name: "daily", Description: "By region, every weekday.",
	})
	require.False(t, res.IsError, resultText(res))
	assert.NotContains(t, resultFields(t, res), "description_notice")
}

// TestList_NarrowsByCategoryAndTag proves the two axes reach the store's filter
// from the tool, so an agent and the portal narrow a listing the same way.
func TestList_NarrowsByCategoryAndTag(t *testing.T) {
	h, _ := newHandle()
	call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "daily-sales", Source: tested(inMain("print(1)\n")),
		Category: new("reporting"), Tags: []string{"sales"},
	})
	call(t, h, authorCtx(), manageScriptInput{
		Command: cmdCreate, Name: "margin-check", Source: tested(inMain("print(1)\n")),
		Category: new("finance"), Tags: []string{"margins"},
	})

	fields := resultFields(t, call(t, h, authorCtx(), manageScriptInput{
		Command: cmdList, Category: new("reporting"),
	}))
	assert.Equal(t, []string{"daily-sales"}, listedNames(t, fields))

	fields = resultFields(t, call(t, h, authorCtx(), manageScriptInput{
		Command: cmdList, Tags: []string{"margins"},
	}))
	assert.Equal(t, []string{"margin-check"}, listedNames(t, fields))

	// The listing reports the axes it filters on, so a reader can see how a row
	// is filed without opening it.
	items, ok := fields["scripts"].([]any)
	require.True(t, ok)
	row, ok := items[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "finance", row["category"])
}

// TestList_NarrowsToAProject holds #2990: list narrows to the automations a
// project holds, and refuses a project the caller cannot open.
func TestList_NarrowsToAProject(t *testing.T) {
	t.Cleanup(func() { linkfilter.Install(nil) })
	h, store := newHandle()
	call(t, h, authorCtx(), manageScriptInput{Command: cmdCreate, Name: "daily-sales", Source: tested(inMain("print(1)\n"))})
	call(t, h, authorCtx(), manageScriptInput{Command: cmdCreate, Name: "margin-check", Source: tested(inMain("print(1)\n"))})
	var filed string
	for _, sc := range store.scripts {
		if sc.Name == "margin-check" {
			filed = sc.ID
		}
	}
	require.NotEmpty(t, filed)
	linkfilter.Install(func(_ context.Context, project, kind string, _ bool) ([]string, error) {
		if project == "prj_x" {
			return nil, errors.New(`no project "prj_x" that you are on the team of`)
		}
		assert.Equal(t, "automation", kind)
		return []string{filed}, nil
	})
	in := manageScriptInput{Command: cmdList, Project: "prj_1"}
	assert.Equal(t, []string{"margin-check"}, listedNames(t, resultFields(t, call(t, h, authorCtx(), in))))
	in.Project = "prj_x"
	res := call(t, h, authorCtx(), in)
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), "that you are on the team of")
}

// TestHasStore covers the condition PlatformTools reads to decide whether this
// deployment registers manage_script and run_script: the same
// condition RegisterTool applies, so the two cannot disagree about whether the
// tools exist.
func TestHasStore(t *testing.T) {
	assert.True(t, New(Config{Store: newMemStore()}).HasStore(),
		"an injected store is a store")

	assert.False(t, New(Config{}).HasStore(),
		"a deployment with no database has no script store, and no script tools")

	var nilHandle *Handle
	assert.False(t, nilHandle.HasStore(), "a nil layer registers nothing")
}

// TestToolDescriptions_SayTheyBuildAutomations pins what tools/list tells an
// agent (#1912): a request to automate work is a manage_script request, and
// run_script runs an automation on request.
func TestToolDescriptions_SayTheyBuildAutomations(t *testing.T) {
	assert.True(t, strings.HasPrefix(scriptcontract.ManageScriptDescription, "Build and change automations."))
	assert.Contains(t, scriptcontract.ManageScriptDescription, "managed script")
	assert.True(t, strings.HasPrefix(runScriptDescription, "Run an automation on request"))
}

// memRecordings is an in-memory scriptrec.Store, modeling the Postgres one:
// Save replaces by run id, Recent is a script's replayable successful runs
// newest first, and Keep attaches a caller's unsaved drafts to the script.
type memRecordings struct {
	mu   sync.Mutex
	recs []scriptrec.Stored
}

func newMemRecordings() *memRecordings { return &memRecordings{} }

func (m *memRecordings) Save(_ context.Context, rec scriptrec.Stored) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec.Bytes = len(rec.Data)
	rec.CreatedAt = time.Now()
	for i := range m.recs {
		if m.recs[i].RunID == rec.RunID {
			m.recs[i] = rec
			return nil
		}
	}
	m.recs = append(m.recs, rec)
	return nil
}

func (m *memRecordings) Get(_ context.Context, runID string) (*scriptrec.Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.recs {
		if r.RunID == runID {
			out := r
			return &out, nil
		}
	}
	return nil, scriptrec.ErrNotFound
}

func (m *memRecordings) Recent(_ context.Context, scriptID string, limit int) ([]scriptrec.Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []scriptrec.Stored{}
	for i := len(m.recs) - 1; i >= 0 && len(out) < limit; i-- {
		r := m.recs[i]
		if r.ScriptID == scriptID && r.Kind == scriptrec.KindRun && r.Succeeded && r.Data != nil {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memRecordings) Keep(_ context.Context, scriptID, author string, runIDs []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.recs {
		named := slices.Contains(runIDs, m.recs[i].RunID)
		if named && m.recs[i].ScriptID == "" && m.recs[i].RecordedBy == author {
			m.recs[i].ScriptID = scriptID
		}
		if m.recs[i].ScriptID == scriptID {
			m.recs[i].Kept = named
		}
	}
	return nil
}

func (*memRecordings) Purge(context.Context, time.Duration) (int64, error) { return 0, nil }

// replaying is the test a fixture saved through the real loop carries: it
// replays the recording runID, runs main(), and makes the assertion given.
func replaying(source, runID, assertion string) string {
	return source + "\ndef test_recorded_run():\n    \"\"\"The recorded run replays.\"\"\"\n    testing.replay(\"" +
		runID + "\")\n    main()\n    " + assertion + "\n"
}

// A version records who the saving session authenticated as (#2450), so a
// run of it files in that session's library; a save with no caller records
// nobody and authors with no roles.
func TestCallerAuthor_RecordsTheSavingSessionsSubject(t *testing.T) {
	got := callerAuthor(authorCtx())
	assert.Equal(t, script.Author{Email: "jane@example.com", Roles: []string{"analyst"}, Subject: "user-jane@example.com"}, got)

	none := callerAuthor(context.Background())
	assert.Empty(t, none.Subject)
	assert.Equal(t, []string{}, none.Roles)
}

// TestUpdate_ReportsTheFindingsTheSaveIntroduced is #2540: a save of an
// application's script returns what it newly gives the application's diagram
// to find, and a save introducing nothing carries no field.
func TestUpdate_ReportsTheFindingsTheSaveIntroduced(t *testing.T) {
	h, _ := newHandle()
	createDaily(t, h)
	var asked int
	h.SetPartFindings(func(_ context.Context, _ string, before int) []string {
		asked = before
		return []string{"application shop: script daily loads library helpers at version 1"}
	})
	res := call(t, h, authorCtx(), manageScriptInput{Command: cmdUpdate, Name: "daily", Source: tested(inMain("print(\"changed\")\n"))})
	require.False(t, res.IsError, resultText(res))
	assert.Equal(t, 1, asked, "the findings are read against the version saved over")
	assert.Contains(t, resultText(res), "application_findings")
	assert.Contains(t, resultText(res), "loads library helpers")

	h.SetPartFindings(func(context.Context, string, int) []string { return nil })
	res = call(t, h, authorCtx(), manageScriptInput{Command: cmdUpdate, Name: "daily", Source: tested(inMain("print(\"again\")\n"))})
	require.False(t, res.IsError, resultText(res))
	assert.NotContains(t, resultText(res), "application_findings")
}
