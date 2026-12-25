package epsubmit

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

// readings are every way the page reads a form's submissions.
func readings(r *Reader, form string) map[string]func(context.Context) error {
	return map[string]func(context.Context) error{
		"list": func(ctx context.Context) error {
			_, err := r.List(ctx, form, Asked{Words: []string{"sam"}, Page: 1, PerPage: 50})
			return err
		},
		"one": func(ctx context.Context) error {
			_, _, err := r.One(ctx, form, "e1", Asked{Words: []string{"sam"}})
			return err
		},
		"show": func(ctx context.Context) error { _, err := r.Show(ctx, form, "e1", nil, Viewer{}); return err },
		"form": func(ctx context.Context) error { _, err := r.Form(ctx, form); return err },
		"file": func(ctx context.Context) error {
			_, err := r.SentFile(ctx, form, Asked{Words: []string{"sam"}}, FileWish{Format: FormatCSV, Encrypted: true})
			return err
		},
		"latest": func(ctx context.Context) error { _, err := r.Latest(ctx, form); return err },
	}
}

// A storage that is away is told apart from a form nobody published, and from
// a form with nothing in it, by every way of reading.
func TestSent_WhyThereIsNothingToRead(t *testing.T) {
	r, st, a := hours(t)
	for name, read := range readings(r, "scr_never_published") {
		err := read(t.Context())
		if name == "latest" {
			assert.NoError(t, err, "nothing was sent yet")
			continue
		}
		assert.ErrorIs(t, err, ErrNoForm, name)
	}
	assert.Empty(t, st.asked, "nothing was read for a form there is not")

	away := func(name string, err error) {
		t.Helper()
		var gone *UnreachableError
		require.ErrorAs(t, err, &gone, name)
		assert.Equal(t, "scratch", gone.Connection, name)
	}
	st.err = errors.New("dial tcp: refused")
	for name, read := range readings(r, "scr_1") {
		away(name, read(t.Context()))
	}
	// One of two statements is enough: half a page is no page.
	for part, name := range map[string]string{"count_if(": "list", "OFFSET": "list", "lag(": "one", "LIMIT 1": "one", "UNNEST": "form", "SELECT count(*) AS n FROM": "form", "LIMIT 10000": "file"} {
		st.failing = part
		away(name+" "+part, readings(r, "scr_1")[name](t.Context()))
	}
	r.Tables = tables{err: errors.New("no such catalog")}
	for name, read := range readings(r, "scr_1") {
		away(name, read(t.Context()))
	}
	_, err := r.LastEvent(t.Context(), &whsource.Source{Name: "orders", Connection: "scratch"}, sentAt)
	away("last event", err)
	assert.Empty(t, a.events, "nothing was opened")
}

// A stored row that is no submission fails the read, naming the row, and
// nothing counts as opened.
func TestSent_ARowThatIsNoSubmission(t *testing.T) {
	r, st, a := hours(t)
	st.rows[0]["payload"] = `{"values":`
	for name, read := range readings(r, "scr_1") {
		if name == "form" {
			continue // it reads no answers
		}
		assert.ErrorContains(t, read(t.Context()), "submission e1", name)
	}
	_, err := r.LastEvent(t.Context(), &whsource.Source{Name: "orders", Connection: "scratch"}, sentAt)
	assert.ErrorContains(t, err, "orders")
	assert.Empty(t, a.events)
}

// A search by a person's name that could not look for people is no answer:
// it would leave out what that person sent.
func TestSent_PeopleCannotBeLookedFor(t *testing.T) {
	r, _, _ := hours(t)
	r.People = func(context.Context, string) ([]string, error) { return nil, errors.New("directory away") }
	all := readings(r, "scr_1")
	for _, name := range []string{"list", "one", "file"} {
		assert.ErrorContains(t, all[name](t.Context()), "looking for people", name)
	}
}

func TestOne_SaysWhichFilesWereDeleted(t *testing.T) {
	r, st, _ := hours(t)
	photo := epform.Field{Name: "photo", Type: epform.TypeFile}
	st.rows = []map[string]any{row(t, "e1", sentAt, epcollect.Submission{Version: 1, Spec: spec(photo), Values: map[string]any{
		"photo": []any{map[string]any{"resource_id": "r1"}, map[string]any{"resource_id": "r2"}},
	}})}
	r.Files = func(context.Context, []string) (map[string]bool, error) { return map[string]bool{"r1": true}, nil }
	one, _, err := r.One(t.Context(), "scr_1", "e1", Asked{})
	require.NoError(t, err)
	assert.Equal(t, []any{map[string]any{"resource_id": "r1", "deleted": false}, map[string]any{"resource_id": "r2", "deleted": true}}, one.Answers["photo"])

	latest, err := r.Latest(t.Context(), "scr_1")
	require.NoError(t, err)
	assert.Empty(t, latest, "a file is not sent again as an answer")

	r.Files = func(context.Context, []string) (map[string]bool, error) { return nil, errors.New("no resources") }
	_, _, err = r.One(t.Context(), "scr_1", "e1", Asked{})
	assert.ErrorContains(t, err, "looking for the files", "a file is never called deleted because nobody could look")
}

// Submissions of earlier releases and of other writers keep their version as
// text, no questions, and answers that were encrypted for no form.
func TestSent_SubmissionsOfEarlierReleases(t *testing.T) {
	r, st, a := hours(t)
	enc, err := fieldcrypt.NewFieldEncryptor([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	old, err := fieldcrypt.NewRestFieldEncryptor(enc).Seal(`"111-11-1111"`)
	require.NoError(t, err)
	payload, err := json.Marshal(map[string]any{
		"version": "3", "fields": []string{"sizes", "count", "tax"}, "sensitive": []string{"tax"},
		"values":    map[string]any{"sizes": []any{"s", "m", 7}, "count": 4, "tax": old},
		"questions": []map[string]any{{"name": "sizes", "chosen": map[string]string{"s": "Small"}}, {"name": "count", "chosen": map[string]string{"4": "Four"}}},
	})
	require.NoError(t, err)
	st.rows = []map[string]any{{"event_id": "e0", "received_at": sentAt, "payload": string(payload)}}
	got, err := r.List(t.Context(), "scr_1", Asked{Page: 1, PerPage: 50, Times: []listquery.Period{{To: sentAt}, {From: sentAt.Add(time.Hour)}}})
	require.NoError(t, err)
	assert.Equal(t, 3, got.Items[0].Version)
	assert.Equal(t, map[string]any{"sizes": []any{"Small", "m", 7.0}, "count": 4.0}, got.Items[0].Answers, "only a choice has words")
	assert.Empty(t, got.Items[0].By)
	assert.Contains(t, st.statement("OFFSET"),
		"((TRUE AND received_at < TIMESTAMP '2026-12-22 09:30:00.000000') OR (TRUE AND received_at >= TIMESTAMP '2026-12-22 10:30:00.000000'))")

	shown, err := r.Show(t.Context(), "scr_1", "e0", nil, Viewer{})
	require.NoError(t, err)
	assert.Equal(t, Shown{Answers: map[string]any{}, Unreadable: map[string]string{"tax": UnreadableEarlier}}, shown)
	assert.Empty(t, a.events, "nothing was read, so nothing is recorded")

	st.rows = nil
	_, err = r.Show(t.Context(), "scr_1", "gone", nil, Viewer{})
	assert.ErrorIs(t, err, ErrNoSubmission)
}

// The total is of the submissions: when a later version asked other questions,
// none is in all of them.
func TestForm_CountsTheSubmissionsAndSaysHowLongTheyAreKept(t *testing.T) {
	r, st, _ := hours(t)
	days := 400
	src := applySource()
	src.Config.CompactedRetentionDays = &days
	r.Sources = sources{list: []whsource.Source{src}}
	st.total = 15
	st.questions = []map[string]any{
		{"name": "a_1", "first_version": int32(1), "last_version": 1, "last_at": sentAt.Add(-time.Hour), "n": int64(10), "fields": `["a_1"]`},
		{"name": "_", "first_version": int32(2), "last_version": "2", "last_at": sentAt, "n": int64(5), "fields": `["_"]`},
	}
	got, err := r.Form(t.Context(), "scr_1")
	require.NoError(t, err)
	assert.Equal(t, 15, got.Total)
	assert.Equal(t, 400, got.KeptDays)
	assert.Equal(t, []Question{
		{Name: "_", Label: "_", Now: true, FromVersion: 2, ToVersion: 2}, {Name: "a_1", Label: "A 1", FromVersion: 1, ToVersion: 1},
	}, got.Questions)
}

// A download with the encrypted answers says of one that cannot be read that
// it cannot, and the record names only what was opened.
func TestSentFile_TheEncryptedAnswers(t *testing.T) {
	r, st, a := hours(t)
	for _, name := range []string{"store", "bank", "pin"} {
		st.questions = append(st.questions, map[string]any{"name": name, "last_at": sentAt, "fields": `["store","bank","pin"]`, "sealed": name != "store"})
	}
	got, err := r.SentFile(t.Context(), "scr_1", Asked{}, FileWish{Format: FormatCSV, Encrypted: true, Viewer: Viewer{Email: "owner@example.com"}})
	require.NoError(t, err)
	assert.Equal(t, "apply.csv", got.Name)
	assert.Equal(t, "Received (UTC),Sent by,Store,Bank,Pin\n2026-12-22 09:30:00,sam@example.com,North Mall,DE89 3704,(cannot be read)\n", string(got.Data))
	require.Len(t, a.events, 1)
	assert.Equal(t, []string{"bank"}, a.events[0].Parameters["fields"])
	assert.Equal(t, 1, a.events[0].Parameters["submissions"])

	got, err = r.SentFile(t.Context(), "scr_1", Asked{}, FileWish{Format: FormatCSV})
	require.NoError(t, err)
	assert.Equal(t, "Received (UTC),Sent by,Store\n2026-12-22 09:30:00,sam@example.com,North Mall\n", string(got.Data))
	assert.Len(t, a.events, 1, "nothing encrypted was in it")
}

// An answer longer than a cell of Excel holds is refused, and CSV takes it.
func TestSentFile_TooLargeForExcel(t *testing.T) {
	r, st, _ := hours(t)
	long := strings.Repeat("x", 40_000)
	st.rows = []map[string]any{row(t, "e1", sentAt, epcollect.Submission{Version: 1, Spec: spec(name), Values: map[string]any{"name": long}})}
	st.questions = []map[string]any{{"name": "name", "last_at": sentAt, "fields": `["name"]`}}
	_, err := r.SentFile(t.Context(), "scr_1", Asked{}, FileWish{Format: FormatXLSX})
	require.ErrorIs(t, err, ErrTooLarge)
	got, err := r.SentFile(t.Context(), "scr_1", Asked{}, FileWish{Format: FormatCSV})
	require.NoError(t, err)
	assert.Contains(t, string(got.Data), long)
}
