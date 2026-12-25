package tableregister

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/convjob"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
)

// A conversion runs apart from the request that asked for it (#3147, board
// T2): the answer is the registration in state converting, and the table is
// made when the conversion is done.

// TestRegister_AnswersWhileTheConversionRuns: the record is written at once,
// waiting on its conversion with the file's size to read, before any table;
// the table and the rows come when it is done.
func TestRegister_AnswersWhileTheConversionRuns(t *testing.T) {
	h, _ := convertHarness(t, []byte(bigCSV), 4)
	res, err := h.reg.Register(context.Background(), testCaller(), testSource(), Request{Connection: "scratch"})
	require.NoError(t, err)
	assert.Equal(t, StateConverting, res.State)
	assert.EqualValues(t, len(bigCSV), res.TotalBytes)
	assert.False(t, res.Created(), "no table until the conversion is done")
	assert.Contains(t, res.Sentence(time.Now()), "The table appears when the conversion finishes.")

	h.reg.jobs.Wait()
	got, err := h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	assert.Empty(t, got.State)
	assert.True(t, got.Created())
	assert.EqualValues(t, 3, got.Rows)
}

// TestRegister_AReplacementKeepsTheTableUntilItsConversionIsDone: the record
// a registration replaces shows the conversion and keeps its table, and is
// replaced only when the new table is in place.
func TestRegister_AReplacementKeepsTheTableUntilItsConversionIsDone(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 4)
	first, err := registerWith(t, h, Request{})
	require.NoError(t, err)

	block := make(chan struct{})
	h.reg.jobs = convjob.New(1, time.Minute, time.Hour)
	h.reg.jobs.Go(context.Background(), func(context.Context, int64, int64) bool { return true },
		func(context.Context, *convjob.Progress) { <-block })
	second, err := h.reg.Register(context.Background(), testCaller(), testSource(), Request{Connection: "scratch"})
	require.NoError(t, err)
	held, err := h.store.Get(context.Background(), first.ID)
	require.NoError(t, err)
	assert.Equal(t, StateConverting, held.State, "the table being replaced shows the conversion")
	assert.True(t, held.Created())
	assert.Contains(t, held.Sentence(time.Now()), "reads the version before")

	close(block)
	h.reg.jobs.Wait()
	assert.Equal(t, first.ID, second.ID, "a table made again from its file keeps its id (#3432)")
	got, err := h.store.Get(context.Background(), second.ID)
	require.NoError(t, err)
	assert.NotEqual(t, first.ConvertedKey, got.ConvertedKey)
	assert.Empty(t, got.State)
	assert.NotContains(t, w.puts, first.ConvertedKey)
}

// TestRegister_RecordingTheWaitFails: a record that cannot be written or
// claimed is the platform's failure, and no conversion starts.
func TestRegister_RecordingTheWaitFails(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 4)
	h.store.insertErr = errors.New("connection reset")
	_, err := registerWith(t, h, Request{})
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrRefused)
	assert.Empty(t, w.puts)

	h2, _ := convertHarness(t, []byte(bigCSV), 4)
	_, err = registerWith(t, h2, Request{})
	require.NoError(t, err)
	h2.store.claimErr = errors.New("connection reset")
	_, err = registerWith(t, h2, Request{})
	require.ErrorContains(t, err, "recording the registration")
}

// TestConverted_ANewerConversionTakesItsPlace: a conversion whose registration
// waits on another by the time it is done, or whose context a newer one
// canceled, writes nothing the table reads and leaves no file; one that
// waited past the bound says so.
func TestConverted_ANewerConversionTakesItsPlace(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 4)
	res, err := registerWith(t, h, Request{})
	require.NoError(t, err)
	require.NoError(t, h.store.ClaimConversion(context.Background(), res.ID, Claim{Token: "newer", Total: 1, Revision: 2}))
	key := "artifacts/u1/asset_1/_tables/old/data.parquet"

	conv, err := h.reg.converted(context.Background(), conversionRun{holder: res.ID, token: "older", prog: &convjob.Progress{}}, testSource(), fileread.Shape{}, key)
	require.NoError(t, err)
	assert.Nil(t, conv)
	assert.NotContains(t, w.puts, key, "the replaced conversion's file is removed")

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	conv, err = h.reg.converted(canceled, conversionRun{holder: res.ID, token: "newer", prog: &convjob.Progress{}}, testSource(), fileread.Shape{}, key)
	require.NoError(t, err)
	assert.Nil(t, conv)

	late, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	_, err = h.reg.converted(late, conversionRun{holder: res.ID, token: "newer", prog: &convjob.Progress{}}, testSource(), fileread.Shape{}, key)
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "waited longer")
}

// TestReporter: a report counts for the conversion the record waits on; one
// the store could not write is not read as a replaced conversion; a failure
// that cannot be recorded is logged.
func TestReporter(t *testing.T) {
	h, _ := convertHarness(t, []byte(bigCSV), 4)
	res, err := registerWith(t, h, Request{})
	require.NoError(t, err)
	require.NoError(t, h.store.ClaimConversion(context.Background(), res.ID, Claim{Token: "tok", Total: 10, Revision: 2}))
	assert.True(t, h.reg.reporter(res.ID, "tok")(context.Background(), 4, 10))
	got, err := h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 4, got.ReadBytes)
	assert.False(t, h.reg.reporter(res.ID, "other")(context.Background(), 4, 10))

	h.store.reportErr = errors.New("connection reset")
	assert.True(t, h.reg.reporter(res.ID, "tok")(context.Background(), 5, 10))
	h.reg.failConversion(context.Background(), res.ID, "tok", errors.New("bad"))
}

// TestFollow_AConversionThatFailsLeavesTheTable: a new version the conversion
// refuses leaves the table on the version before, with the reason on the
// record; a claim the store refuses fails the follow at once.
func TestFollow_AConversionThatFailsLeavesTheTable(t *testing.T) {
	h, _ := convertHarness(t, []byte(bigCSV), 4)
	res, err := registerWith(t, h, Request{Follow: true})
	require.NoError(t, err)

	src := h.moveHead(bigCSV + "104,ACME-N\n")
	out := h.reg.FollowSource(context.Background(), src, 2)
	require.Len(t, out, 1)
	assert.True(t, out[0].Converting)
	h.reg.jobs.Wait()
	got, err := h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	assert.Equal(t, StateFailed, got.State)
	assert.Contains(t, got.Error, "line 5")
	assert.Equal(t, res.ConvertedKey, got.ConvertedKey, "the table reads the version before")
	assert.Contains(t, got.FollowError, "line 5")

	h.store.claimErr = errors.New("connection reset")
	src = h.moveHead(bigCSV + "105,ACME-N,1.0\n")
	src.HeadKey = "artifacts/u1/asset_1/v3/content.csv"
	h.objects.entries = append(h.objects.entries, ObjectEntry{Key: src.HeadKey})
	out = h.reg.FollowSource(context.Background(), src, 3)
	require.Len(t, out, 1)
	assert.False(t, out[0].Converting)
	assert.Contains(t, out[0].Reason, "connection reset")
}

// TestHead_ReadFailureIsThePlatforms: a first record the store could not read
// is the platform's failure, not a refusal of the file.
func TestHead_ReadFailureIsThePlatforms(t *testing.T) {
	h, _ := convertHarness(t, []byte(bigCSV), 4)
	h.objects.getErr = errors.New("connection reset")
	_, err := h.reg.head(context.Background(), testSource())
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrRefused)
}

// TestRegister_AgainOverAFailedConversion: registering the file again under
// the name a failed first conversion holds takes that record's place, which
// is what the panel's Register again does.
func TestRegister_AgainOverAFailedConversion(t *testing.T) {
	h, _ := convertHarness(t, []byte("id,flag\n1,true\nx,false\n"), 0)
	res, err := registerWith(t, h, Request{TableName: "flags", Columns: []string{"id BIGINT", "flag BOOLEAN"}})
	require.NoError(t, err)
	require.Equal(t, StateFailed, res.State)
	failedID := res.ID

	h.objects.body = []byte("id,flag\n1,true\n2,false\n")
	again, err := registerWith(t, h, Request{TableName: "flags", Columns: []string{"id BIGINT", "flag BOOLEAN"}})
	require.NoError(t, err)
	assert.Empty(t, again.State)
	assert.True(t, again.Created())
	assert.Equal(t, failedID, again.ID, "the failed record is completed under its id (#3432)")
	all, err := h.store.BySource(context.Background(), KindAsset, "asset_1")
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

// TestConvert_RefusesWhatItCannotFinish: a store that cannot write converts
// nothing, and a conversion past its time bound is refused saying to split
// the file.
func TestConvert_RefusesWhatItCannotFinish(t *testing.T) {
	plain := newHarness(t)
	_, err := plain.reg.convert(context.Background(), testSource(), fileread.Shape{}, "k", &convjob.Progress{})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "cannot convert")

	h, _ := convertHarness(t, []byte(bigCSV), 4)
	h.objects.getErr = context.DeadlineExceeded
	_, err = h.reg.convert(context.Background(), testSource(), fileread.Shape{}, "k", &convjob.Progress{})
	require.ErrorIs(t, err, ErrRefused)
	assert.Contains(t, err.Error(), "split the file")
}

// TestMoveTable_ASupersededConversionLeavesTheNewerOnes: a conversion whose
// registration a later one claimed while it ran its DDL does not write the
// record, does not record a failure, puts the table back on what the record
// says and removes its own file.
func TestMoveTable_ASupersededConversionLeavesTheNewerOnes(t *testing.T) {
	h, w := convertHarness(t, []byte(bigCSV), 4)
	res, err := registerWith(t, h, Request{Follow: true})
	require.NoError(t, err)
	before, err := h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	require.NoError(t, h.store.ClaimConversion(context.Background(), res.ID, Claim{Token: "newer", Total: 1, Revision: 2}))

	reg := *before
	reg.Token = "older"
	oldKey := "artifacts/u1/asset_1/v2/_tables/" + res.ID + "/data.parquet"
	w.puts[oldKey] = []byte("parquet")
	target := followHead{
		location: "s3://portal/artifacts/u1/asset_1/v2", format: before.Format, columns: before.Columns,
		convertedKey: oldKey, rows: 3,
	}
	out, ran := h.reg.moveTable(context.Background(), reg, target, FollowOutcome{})
	assert.True(t, ran)
	assert.True(t, out.Followed, "a superseded move is no failure of the follow")

	got, err := h.store.Get(context.Background(), res.ID)
	require.NoError(t, err)
	assert.Equal(t, before.Location, got.Location, "the record keeps what it read")
	assert.Equal(t, "newer", got.Token, "the newer conversion still holds the registration")
	assert.Empty(t, got.FollowError)
	last := h.trino.statements[len(h.trino.statements)-1]
	assert.Contains(t, last, before.Location, "the table is put back on the record's location")
	assert.NotContains(t, w.puts, oldKey, "the superseded conversion's file is removed")
}
