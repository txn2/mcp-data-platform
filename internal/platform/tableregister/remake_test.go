package tableregister

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"
)

// Changing a table that exists (#3430, #3432).

func made(t *testing.T, h *harness, req Request) Registration {
	t.Helper()
	res, err := registerWith(t, h, req)
	require.NoError(t, err)
	return res.Registration
}

func moveHead(h *harness) Source {
	src := testSource()
	src.HeadKey = "artifacts/u1/asset_1/v2/content.csv"
	h.objects.entries = []ObjectEntry{{Key: src.HeadKey, Size: 10}}
	return src
}

// TestRemake_ReadsTheNewestVersionUnderTheSameID: a table kept at one version
// reads the newest one, by its id and for its maker, whoever asked.
func TestRemake_ReadsTheNewestVersionUnderTheSameID(t *testing.T) {
	h := newHarness(t)
	reg := made(t, h, Request{})
	src := moveHead(h)
	admin := Caller{Email: "sam@example.com", UserID: "sam", Persona: "analyst", IsAdmin: true}
	got, err := h.reg.Remake(context.Background(), admin, reg.ID, src, Change{})
	require.NoError(t, err)
	assert.Equal(t, reg.ID, got.ID)
	assert.Equal(t, reg.RegisteredBy, got.RegisteredBy)
	assert.Equal(t, LocationURI(src.Bucket, "artifacts/u1/asset_1/v2/"), got.Location)
	assert.False(t, got.Follow, "it still keeps one version")
	assert.Equal(t, "sam@example.com", got.ChangedBy)
	last := h.audit.events[len(h.audit.events)-1]
	assert.Equal(t, "sam@example.com", last.UserEmail)
	assert.Equal(t, "portal", last.Source)
}

// TestRemake_IsForTheMakerAndAdministrators, and never for the table of a
// webhook.
func TestRemake_IsForTheMakerAndAdministrators(t *testing.T) {
	h := newHarness(t)
	reg := made(t, h, Request{})
	other := Caller{Email: "other@example.com", UserID: "o", Persona: "analyst"}
	_, err := h.reg.Remake(context.Background(), other, reg.ID, testSource(), Change{})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "can change it")
	require.ErrorIs(t, h.reg.SetFollow(context.Background(), other, reg.ID, FollowChoice{Follow: true}), ErrRefused)
	_, err = h.reg.Remake(context.Background(), testCaller(), "reg_gone", testSource(), Change{})
	require.ErrorIs(t, err, ErrNotFound)
}

// TestRemake_ChangesColumns: new names are declared at once, a type converts
// the file, and a value that does not fit is refused with its line and column
// while the table stays as it was.
func TestRemake_ChangesColumns(t *testing.T) {
	h, _ := convertHarness(t, []byte("store,opened\nHarbor,2024-01-02\nStation,soon\n"), 1<<20)
	reg := made(t, h, Request{})
	ctx := context.Background()

	got, err := h.reg.Remake(ctx, testCaller(), reg.ID, testSource(),
		Change{Columns: []Column{{Name: "the store"}, {Name: "opened"}}})
	require.NoError(t, err)
	assert.Equal(t, []Column{{Name: "the store", Type: "VARCHAR"}, {Name: "opened", Type: "VARCHAR"}}, got.Columns)
	assert.True(t, got.ColumnsGiven)

	statements := len(h.trino.statements)
	_, err = h.reg.Remake(ctx, testCaller(), reg.ID, testSource(),
		Change{Columns: []Column{{Name: "store"}, {Name: "opened", Type: "DATE"}}})
	require.ErrorIs(t, err, ErrRefused)
	line, column := PlaceOf(err)
	assert.Equal(t, 3, line)
	assert.Equal(t, "opened", column)
	assert.Contains(t, err.Error(), "soon")
	assert.Len(t, h.trino.statements, statements, "nothing ran")

	h.objects.body = []byte("store,opened\nHarbor,2024-01-02\n")
	got, err = h.reg.Remake(ctx, testCaller(), reg.ID, testSource(),
		Change{Columns: []Column{{Name: "store"}, {Name: "opened", Type: "DATE"}}})
	require.NoError(t, err)
	assert.Equal(t, StateConverting, got.State)
	h.reg.jobs.Wait()
	now, err := h.store.Get(ctx, reg.ID)
	require.NoError(t, err)
	assert.Empty(t, now.State)
	assert.Equal(t, "DATE", now.Columns[1].Type)
	assert.EqualValues(t, 1, now.Rows)

	first := now.ConvertedKey
	got, err = h.reg.Remake(ctx, testCaller(), reg.ID, testSource(),
		Change{Columns: []Column{{Name: "shop"}, {Name: "opened", Type: "DATE"}}})
	require.NoError(t, err)
	assert.Equal(t, StateConverting, got.State)
	h.reg.jobs.Wait()
	now, err = h.store.Get(ctx, reg.ID)
	require.NoError(t, err)
	assert.Equal(t, "shop", now.Columns[0].Name)
	assert.NotEqual(t, first, now.ConvertedKey, "the table read the copy before until the new one was ready")

	_, err = h.reg.Remake(ctx, testCaller(), reg.ID, testSource(), Change{Columns: []Column{{Name: "a,b"}, {Name: "c"}}})
	require.ErrorIs(t, err, ErrRefused)
}

// TestRemake_AFailureLeavesTheTableAsItWas: a statement the coordinator
// refuses puts the table back at its place, with its columns.
func TestRemake_AFailureLeavesTheTableAsItWas(t *testing.T) {
	h := newHarness(t)
	reg := made(t, h, Request{})
	n := 0
	h.trino.errFor = func(string) error {
		n++
		if n == 3 {
			return errors.New("coordinator refused")
		}
		return nil
	}
	_, err := h.reg.Remake(context.Background(), testCaller(), reg.ID, moveHead(h), Change{Columns: []Column{{Name: "a"}, {Name: "b"}, {Name: "c"}}})
	require.Error(t, err)
	assert.Equal(t, "registering the table", StageOf(err))
	assert.Contains(t, h.trino.statements[len(h.trino.statements)-1], `"store_id" VARCHAR`, "put back with the columns it had")
	now, err := h.store.Get(context.Background(), reg.ID)
	require.NoError(t, err)
	assert.Equal(t, reg.Location, now.Location)
	assert.Equal(t, reg.Columns, now.Columns)
	assert.NotEmpty(t, now.FollowError)
}

// TestRemake_TriesAFailedFirstConversionAgain with the columns it was asked
// with, which the table has none of yet.
func TestRemake_TriesAFailedFirstConversionAgain(t *testing.T) {
	h, _ := convertHarness(t, []byte("id,flag\n1,true\nx,false\n"), 0)
	reg := made(t, h, Request{Columns: []string{"id BIGINT", "flag BOOLEAN"}})
	require.Equal(t, StateFailed, reg.State)
	h.objects.body = []byte("id,flag\n1,true\n")
	_, err := h.reg.Remake(context.Background(), testCaller(), reg.ID, testSource(), Change{})
	require.NoError(t, err)
	h.reg.jobs.Wait()
	now, err := h.store.Get(context.Background(), reg.ID)
	require.NoError(t, err)
	assert.True(t, now.Created())
	assert.Equal(t, "BIGINT", now.Columns[0].Type)
}

// TestRemake_CorrectsTheFileWhenAsked: unasked, the refusal offers it; asked,
// the corrected version is written under the person who asked, and the table
// corrects the versions after it too.
func TestRemake_CorrectsTheFileWhenAsked(t *testing.T) {
	h := newHarness(t)
	reg := made(t, h, Request{})
	h.objects.body = []byte("store_id,vendor_code,rebate_pct\n1,\"a\nb\",2\n")
	ctx := context.Background()
	_, err := h.reg.Remake(ctx, testCaller(), reg.ID, testSource(), Change{})
	require.ErrorIs(t, err, ErrNeedsRepair)
	got, err := h.reg.Remake(ctx, testCaller(), reg.ID, testSource(), Change{Repair: new(true)})
	require.NoError(t, err)
	require.NotNil(t, got.Correction)
	assert.True(t, got.Repair)
	assert.Equal(t, 2, got.Correction.Version)
}

// TestRemove_SaysWhenTheTableIsLeftBehind: the record goes though the
// coordinator does not answer, and the caller hears that the table stays.
func TestRemove_SaysWhenTheTableIsLeftBehind(t *testing.T) {
	h := newHarness(t)
	reg := made(t, h, Request{})
	h.trino.errFor = func(string) error { return errors.New("coordinator down") }
	left, err := h.reg.Remove(context.Background(), testCaller(), reg.ID, "portal")
	require.NoError(t, err)
	assert.True(t, left)
	_, err = h.store.Get(context.Background(), reg.ID)
	assert.ErrorIs(t, err, ErrNotFound)
}

// changedFirst has somebody else change the table as the next write begins.
func changedFirst(t *testing.T, h *harness, id string) {
	t.Helper()
	h.store.onWrite = func() {
		h.store.mu.Lock()
		defer h.store.mu.Unlock()
		r := h.store.rows[id]
		r.Columns, r.ChangedBy, r.Revision = []Column{{Name: "theirs", Type: "VARCHAR"}}, "sam@example.com", r.Revision+1
		h.store.rows[id] = r
	}
}

// TestAChangeOfATableIsOverTheVersionItBeganFrom: a change somebody else came
// before is refused with their name, and the table reads what the record says.
func TestAChangeOfATableIsOverTheVersionItBeganFrom(t *testing.T) {
	for name, change := range map[string]func(*harness, string) error{
		"made again": func(h *harness, id string) error {
			_, err := h.reg.Remake(context.Background(), testCaller(), id, testSource(), Change{Columns: []Column{{Name: "a"}, {Name: "b"}, {Name: "c"}}})
			return err
		},
		"removed": func(h *harness, id string) error {
			_, err := h.reg.Remove(context.Background(), testCaller(), id, "portal")
			return err
		},
		"registered again": func(h *harness, _ string) error {
			_, err := registerWith(t, h, Request{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			reg := made(t, h, Request{})
			changedFirst(t, h, reg.ID)
			var stale *basedon.StaleError
			require.ErrorAs(t, change(h, reg.ID), &stale)
			assert.Equal(t, "sam@example.com", stale.By)
			now, err := h.store.Get(context.Background(), reg.ID)
			require.NoError(t, err)
			assert.Equal(t, "theirs", now.Columns[0].Name)
			assert.Empty(t, now.FollowError)
			assert.Contains(t, h.trino.statements[len(h.trino.statements)-1], `"theirs" VARCHAR`)
		})
	}
	h := newHarness(t)
	reg := made(t, h, Request{})
	changedFirst(t, h, reg.ID)
	err := h.reg.SetFollow(context.Background(), testCaller(), reg.ID, FollowChoice{Follow: true})
	assert.True(t, regrecord.Changed(err))

	// The version a page sends is compared before anything runs.
	statements := len(h.trino.statements)
	_, err = h.reg.Remake(basedon.With(context.Background(), "1"), testCaller(), reg.ID, testSource(), Change{})
	assert.True(t, regrecord.Changed(err))
	_, err = h.reg.Remove(basedon.With(context.Background(), "1"), testCaller(), reg.ID, "portal")
	assert.True(t, regrecord.Changed(err))
	assert.Len(t, h.trino.statements, statements)
}

// TestRemake_IsOneWrite: the columns and what the table does when its file
// changes are recorded together, and neither when the table cannot be made.
func TestRemake_IsOneWrite(t *testing.T) {
	h := newHarness(t)
	reg := made(t, h, Request{})
	before, err := h.store.Get(context.Background(), reg.ID)
	require.NoError(t, err)
	ch := Change{Follow: new(true), Repair: new(true), Columns: []Column{{Name: "a"}, {Name: "b"}, {Name: "c"}}}
	n := 0
	h.trino.errFor = func(string) error {
		n++
		if n == 3 {
			return errors.New("coordinator refused")
		}
		return nil
	}
	_, err = h.reg.Remake(context.Background(), testCaller(), reg.ID, testSource(), ch)
	require.Error(t, err)
	now, err := h.store.Get(context.Background(), reg.ID)
	require.NoError(t, err)
	assert.False(t, now.Follow || now.Repair)
	assert.Equal(t, before.Revision, now.Revision)

	h.trino.errFor = nil
	got, err := h.reg.Remake(context.Background(), testCaller(), reg.ID, testSource(), ch)
	require.NoError(t, err)
	assert.True(t, got.Follow && got.Repair)
	assert.Equal(t, before.Revision+1, got.Revision)
}

// TestFollow_FollowsWhatSomebodyChangedMeanwhile: a new version that arrives
// while a person changes the table moves it as they left it.
func TestFollow_FollowsWhatSomebodyChangedMeanwhile(t *testing.T) {
	h := newHarness(t)
	reg := made(t, h, Request{Follow: true})
	h.store.onWrite = func() {
		require.NoError(t, h.store.SetFollow(context.Background(), reg.ID, FollowChoice{Follow: true, Repair: true, By: "sam@example.com", Revision: 1}))
	}
	src := moveHead(h)
	out := h.reg.FollowSource(context.Background(), src, 2)
	require.Len(t, out, 1)
	assert.True(t, out[0].Followed)
	now, err := h.store.Get(context.Background(), reg.ID)
	require.NoError(t, err)
	assert.True(t, now.Repair)
	assert.Equal(t, LocationURI(src.Bucket, "artifacts/u1/asset_1/v2/"), now.Location)
	assert.Contains(t, h.trino.statements[len(h.trino.statements)-1], now.Location)
}

// TestRemake_ATableRemovedMeanwhileStaysRemoved: what was made for it is
// dropped again.
func TestRemake_ATableRemovedMeanwhileStaysRemoved(t *testing.T) {
	h := newHarness(t)
	reg := made(t, h, Request{})
	h.store.onWrite = func() { require.NoError(t, h.store.Delete(context.Background(), reg.ID)) }
	_, err := h.reg.Remake(context.Background(), testCaller(), reg.ID, testSource(), Change{})
	require.ErrorIs(t, err, ErrNotFound)
	assert.Equal(t, regrecord.DropDDL(reg), h.trino.statements[len(h.trino.statements)-1])
}
