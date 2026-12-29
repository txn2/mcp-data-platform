package scripthandler

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// dataEvents keeps data event handlers and the files they may watch, by
// reference and by address.
type dataEvents struct {
	w     *world
	files map[string]scriptevents.StoredFile
	byID  map[string]scriptevents.DataHandler
	// fileErr fails StoredFile, listErr DataHandlers, readErr DataHandlerByID
	// and err every write.
	fileErr, listErr, readErr, err error
}

// file adds a file owned by owner and answers its reference.
func (d *dataEvents) file(kind, id, name, owner string) string {
	f := scriptevents.StoredFile{Kind: kind, ID: id, Name: name, Owner: owner}
	d.files[f.Reference()] = f
	return f.Reference()
}

func (d *dataEvents) StoredFile(_ context.Context, ref string) (scriptevents.StoredFile, bool, error) {
	f, ok := d.files[ref]
	return f, ok && d.fileErr == nil, d.fileErr
}

func (d *dataEvents) AddDataHandler(_ context.Context, h *scriptevents.DataHandler, actor string, enabled *bool) (scriptevents.DataHandler, bool, error) {
	if d.err != nil {
		return scriptevents.DataHandler{}, false, d.err
	}
	got, created := *h, true
	for _, x := range d.byID {
		if x.ScriptID == h.ScriptID && x.Reference() == h.Reference() {
			got, created = x, false
		}
	}
	if created {
		got.ID, got.CreatedBy, got.CreatedAt, got.Enabled = d.w.next("de"), actor, d.w.stamp(), true
	}
	got.File = d.files[got.Reference()].Name
	got.Approvers, got.Environment, got.UpdatedBy = h.Approvers, h.Environment, actor
	if enabled != nil {
		got.Enabled = *enabled
	}
	d.byID[got.ID] = got
	return got, created, nil
}

func (d *dataEvents) DataHandlerByID(_ context.Context, id string) (scriptevents.DataHandler, error) {
	if d.readErr != nil {
		return scriptevents.DataHandler{}, d.readErr
	}
	h, ok := d.byID[id]
	if !ok {
		return h, scriptevents.ErrHandlerNotFound
	}
	h.File = d.files[h.Reference()].Name
	return h, nil
}

func (d *dataEvents) DataHandlers(_ context.Context, scriptID string) ([]scriptevents.DataHandler, error) {
	out := []scriptevents.DataHandler{}
	for _, h := range d.byID {
		if h.ScriptID == scriptID {
			out = append(out, h)
		}
	}
	return out, d.listErr
}

func (d *dataEvents) ChangeDataHandler(_ context.Context, h *scriptevents.DataHandler, actor string, enabled *bool) error {
	return d.change(h.ID, func(x *scriptevents.DataHandler) {
		x.Approvers, x.Environment, x.UpdatedBy = h.Approvers, h.Environment, actor
		if enabled != nil {
			x.Enabled = *enabled
		}
	})
}

func (d *dataEvents) EnableDataHandler(_ context.Context, id string, enabled bool, actor string) error {
	return d.change(id, func(x *scriptevents.DataHandler) { x.Enabled, x.UpdatedBy = enabled, actor })
}

func (d *dataEvents) DeleteDataHandler(_ context.Context, id string) error {
	err := d.change(id, func(*scriptevents.DataHandler) {})
	if err == nil {
		delete(d.byID, id)
	}
	return err
}

func (d *dataEvents) change(id string, to func(*scriptevents.DataHandler)) error {
	h, ok := d.byID[id]
	switch {
	case d.err != nil:
		return d.err
	case !ok:
		return scriptevents.ErrHandlerNotFound
	}
	to(&h)
	d.byID[id] = h
	return nil
}

// setFile is a handler_set of kind data for file.
func setFile(c Caller, sc *script.Script, file string, approvers ...string) SetRequest {
	req := SetRequest{Caller: c, Script: sc, Kind: KindData, File: file}
	if len(approvers) > 0 {
		req.Approvers = &approvers
	}
	return req
}

// A script runs for each new version of a file its owner owns: the handler
// says which file, who approves and what its next run executes.
func TestDataHandlers(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	sync := w.add("s1", "sync", "jane@example.com", mainSource)
	locations := w.data.file(approval.FileResource, "r1", "locations.csv", "Jane@example.com")
	svc := w.service()

	out, err := svc.Set(ctx, setFile(jane, sync, " "+locations+" ", "Dana@Example.com", "operations", "jane@example.com"))
	require.NoError(t, err)
	assert.Equal(t, "Each new version of locations.csv runs sync once, with the version on run.data. The versions it has now start nothing."+
		" jane@example.com owns the script, so was left out of its approvers.", out["message"])
	assert.Equal(t, KindData, out[fieldKind])
	assert.Equal(t, "mcp:resource:r1", out["file"])
	assert.Equal(t, approval.FileResource, out["file_kind"])
	assert.Equal(t, "locations.csv", out["file_name"])
	assert.Equal(t, []string{"dana@example.com", "operations"}, out["approvers"], "the script's owner approves nothing for themselves")
	assert.Equal(t, true, out[fieldEnabled])
	assert.NotContains(t, out, "last_version")
	assert.NotContains(t, out, "versions_not_run")
	id, _ := out[fieldHandler].(string)

	t.Run("naming the handler changes its approvers and leaves it off", func(t *testing.T) {
		_, err := svc.Enable(ctx, id, false, jane)
		require.NoError(t, err)
		req := setFile(jane, sync, "", "lee@example.com")
		req.Handler = id
		out, err := svc.Set(ctx, req)
		require.NoError(t, err)
		assert.Equal(t, []string{"lee@example.com"}, out["approvers"])
		assert.Equal(t, false, out[fieldEnabled])
		assert.Contains(t, out["message"], "is saved")

		none := []string{}
		req.Approvers = &none
		out, err = svc.Set(ctx, req)
		require.NoError(t, err)
		assert.Equal(t, []string{}, out["approvers"], "none is the administrators")
	})
	t.Run("adding it again keeps what it names, and turns it on only when asked", func(t *testing.T) {
		h := w.data.byID[id]
		h.Approvers = []string{"lee@example.com"}
		w.data.byID[id] = h
		out, err := svc.Set(ctx, setFile(jane, sync, locations))
		require.NoError(t, err)
		assert.Equal(t, id, out[fieldHandler])
		assert.Equal(t, false, out[fieldEnabled])
		assert.Equal(t, []string{"lee@example.com"}, out["approvers"])
		assert.Equal(t, "sync already runs for locations.csv; the handler is off.", out["message"])

		req := setFile(jane, sync, locations)
		req.Enabled = new(true)
		out, err = svc.Set(ctx, req)
		require.NoError(t, err)
		assert.Equal(t, true, out[fieldEnabled])
		assert.Equal(t, "sync already runs for locations.csv; the handler is on.", out["message"])
	})
	t.Run("a handler's file does not change", func(t *testing.T) {
		req := setFile(jane, sync, w.data.file(approval.FileAsset, "a1", "Store map", "jane@example.com"))
		req.Handler = id
		_, err := svc.Set(ctx, req)
		require.ErrorIs(t, err, ErrInvalid)
		assert.ErrorContains(t, err, "a handler's file does not change")
	})
	t.Run("it says what it last ran and what it could not", func(t *testing.T) {
		h := w.data.byID[id]
		h.Last, h.NotRun = &scriptevents.DataRun{Version: 7, RunID: "sr_1"}, &scriptevents.VersionsNotRun{Count: 1, Version: 8, Reason: "the script is disabled"}
		w.data.byID[id] = h
		out, err := svc.Get(ctx, id, jane)
		require.NoError(t, err)
		assert.Equal(t, h.Last, out["last_version"])
		assert.Equal(t, h.NotRun, out["versions_not_run"])
		assert.NotContains(t, out, "file_deleted")
	})
	t.Run("a deleted file starts nothing", func(t *testing.T) {
		kept := w.data.files[locations]
		delete(w.data.files, locations)
		out, err := svc.Get(ctx, id, jane)
		require.NoError(t, err)
		assert.Equal(t, true, out["file_deleted"])
		assert.Equal(t, "the resource it watched was deleted", out[fieldCannotRun])
		_, err = svc.Enable(ctx, id, true, jane)
		require.ErrorIs(t, err, ErrNotAllowed)
		w.data.files[locations] = kept
	})

	out, err = svc.Delete(ctx, id, jane)
	require.NoError(t, err)
	assert.Equal(t, true, out["deleted"])
	assert.Empty(t, w.data.byID)
}

// Only a file's owner, or an administrator, runs a script from it, and the
// refusal is the same for a file that is not theirs and one that is not there.
func TestDataHandlers_OnlyTheFilesOwnerOrAnAdministrator(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	sync := w.add("s1", "sync", "jane@example.com", mainSource)
	prices := w.data.file(approval.FileResource, "r2", "price-list.xlsx", "sam@example.com")
	unowned := w.data.file(approval.FileResource, "r3", "system.csv", "")
	svc := w.service()

	_, err := svc.Set(ctx, setFile(jane, sync, prices))
	require.ErrorIs(t, err, ErrNotAllowed)
	assert.NotContains(t, err.Error(), "price-list.xlsx", "a file's name is not told to someone who only guessed its id")
	_, gone := svc.Set(ctx, setFile(jane, sync, "mcp:resource:none"))
	require.ErrorIs(t, gone, ErrNotAllowed)
	assert.Equal(t, strings.ReplaceAll(err.Error(), prices, "X"), strings.ReplaceAll(gone.Error(), "mcp:resource:none", "X"))
	_, err = svc.Set(ctx, setFile(jane, sync, unowned))
	require.ErrorIs(t, err, ErrNotAllowed)
	nobody := w.add("s2", "loose", "", mainSource)
	_, err = svc.fileFor(ctx, unowned, Caller{})
	require.ErrorIs(t, err, ErrNotAllowed, "a caller with no address owns nothing")
	_, err = svc.Set(ctx, setFile(jane, nobody, unowned))
	require.ErrorIs(t, err, ErrNotAllowed)

	out, err := svc.Set(ctx, setFile(admin, sync, prices, "dana@example.com"))
	require.NoError(t, err)
	id, _ := out[fieldHandler].(string)
	_, err = svc.Set(ctx, setFile(admin, sync, "mcp:resource:none"))
	require.ErrorIs(t, err, ErrInvalid)
	assert.ErrorContains(t, err, "no resource or asset is named")

	// Its script's owner turns off the handler an administrator added, and
	// neither turns it on again nor changes who approves.
	_, err = svc.Enable(ctx, id, false, jane)
	require.NoError(t, err)
	_, err = svc.Enable(ctx, id, true, jane)
	require.ErrorIs(t, err, ErrNotAllowed)
	req := setFile(jane, sync, "", "jane-friend@example.com")
	req.Handler = id
	_, err = svc.Set(ctx, req)
	require.ErrorIs(t, err, ErrNotAllowed)
	assert.Equal(t, []string{"dana@example.com"}, w.data.byID[id].Approvers)
	_, err = svc.Enable(ctx, id, true, admin)
	require.NoError(t, err)
}

func TestDataHandlers_Refusals(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	sync := w.add("s1", "sync", "jane@example.com", mainSource)
	file := w.data.file(approval.FileAsset, "a1", "Store map", "jane@example.com")
	svc := w.service()

	many := make([]string, approval.MaxApprovers+1)
	for i := range many {
		many[i] = fmt.Sprintf("p%d@example.com", i)
	}
	for name, req := range map[string]SetRequest{
		"no file":             setFile(jane, sync, " "),
		"two in one":          setFile(jane, sync, file, "dana@example.com, lee@example.com"),
		"a sentence":          setFile(jane, sync, file, "the operations team"),
		"too long":            setFile(jane, sync, file, strings.Repeat("a", 255)),
		"too many":            setFile(jane, sync, file, many...),
		"an environment":      {Caller: jane, Script: sync, Kind: KindData, File: file, Environment: "dev"},
		"a handler not its":   {Caller: jane, Script: sync, Kind: KindData, File: file, Handler: "none"},
		"a script turned off": setFile(jane, func() *script.Script { off := *sync; off.Enabled = false; return &off }(), file),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Set(ctx, req)
			require.Error(t, err)
			assert.False(t, Failed(err), err)
			assert.Empty(t, w.data.byID)
		})
	}

	for i := range MaxPerKind {
		_, err := svc.Set(ctx, setFile(jane, sync, w.data.file(approval.FileAsset, fmt.Sprintf("m%d", i), "Map", "jane@example.com")))
		require.NoError(t, err)
	}
	_, err := svc.Set(ctx, setFile(jane, sync, file))
	require.ErrorIs(t, err, ErrNotAllowed)
	assert.ErrorContains(t, err, "the most a script may hold")

	svc.Data = nil
	_, err = svc.Set(ctx, setFile(jane, sync, file))
	require.ErrorIs(t, err, errNoFiles)
}

// A data event handler of an application's script runs in one of its
// environments, and one whose script needs a value an event does not give is
// refused before it is made.
func TestDataHandlers_Environment(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	sync := w.add("s1", "sync", "jane@example.com", mainSource)
	file := w.data.file(approval.FileResource, "r1", "locations.csv", "jane@example.com")
	svc := w.service()
	svc.Environments = envs{}

	req := setFile(jane, sync, file)
	req.Environment = "dev"
	out, err := svc.Set(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, "dev", out[fieldEnvironment])
	id, _ := out[fieldHandler].(string)
	out, err = svc.SetEnvironment(ctx, id, "prod", jane)
	require.NoError(t, err)
	assert.Equal(t, "prod", out[fieldEnvironment])
	req = setFile(jane, sync, "", "dana@example.com")
	req.Handler = id
	out, err = svc.Set(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, "prod", out[fieldEnvironment], "a change that names none keeps the handler's")
	_, err = svc.SetEnvironment(ctx, id, "qa", jane)
	require.ErrorIs(t, err, ErrInvalid)

	svc.Environments, svc.Saved = nil, needing{}
	_, err = svc.Set(ctx, setFile(jane, w.add("s2", "loose", "jane@example.com", mainSource), file))
	require.ErrorIs(t, err, ErrInvalid)
	assert.ErrorContains(t, err, "an event gives it none")
	_, err = svc.SetEnvironment(ctx, id, "dev", jane)
	require.Error(t, err)
}

// needing is every saved version as one with a parameter nothing defaults.
type needing struct{}

func (needing) GetVersion(_ context.Context, id string, n int) (*script.Version, error) {
	return &script.Version{ScriptID: id, Version: n, Params: []script.Param{{Name: "store", Type: "string", Required: true}}}, nil
}

// A store that fails is the platform's failure, not a refusal.
func TestDataHandlers_StoreFailures(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	sync := w.add("s1", "sync", "jane@example.com", mainSource)
	file := w.data.file(approval.FileResource, "r1", "locations.csv", "jane@example.com")
	svc := w.service()
	svc.Environments = envs{}
	out, err := svc.Set(ctx, setFile(jane, sync, file))
	require.NoError(t, err)
	id, _ := out[fieldHandler].(string)
	named := setFile(jane, sync, file)
	named.Handler = id

	set := func(req SetRequest) func() error {
		return func() error { _, err := svc.Set(ctx, req); return err }
	}
	enable := func(on bool) func() error {
		return func() error { _, err := svc.Enable(ctx, id, on, jane); return err }
	}
	move := func() error { _, err := svc.SetEnvironment(ctx, id, "dev", jane); return err }
	get := func() error { _, err := svc.Get(ctx, id, jane); return err }
	for name, fail := range map[string]struct {
		field *error
		calls []func() error
	}{
		"the file":    {&w.data.fileErr, []func() error{set(setFile(jane, sync, file)), enable(true)}},
		"the list":    {&w.data.listErr, []func() error{set(setFile(jane, sync, file))}},
		"the handler": {&w.data.readErr, []func() error{set(named), enable(true), move, get}},
		"the change":  {&w.data.err, []func() error{set(setFile(jane, sync, file)), set(named), enable(false), move}},
	} {
		t.Run(name, func(t *testing.T) {
			*fail.field = errDown
			defer func() { *fail.field = nil }()
			for i, call := range fail.calls {
				err := call()
				assert.True(t, Failed(err), "call %d: %v", i, err)
			}
		})
	}
	_, err = svc.Delete(ctx, id, jane)
	require.NoError(t, err)
	assert.True(t, slices.Contains(Types(), KindData))
}
