package epsubmit

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

var sentAt = time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)

// storage answers each kind of statement the reader sends, and keeps them.
type storage struct {
	mu                   sync.Mutex
	rows, counts, around []map[string]any
	questions            []map[string]any
	total                int64
	asked                []string
	err                  error
	// failing is a part of the one statement that err is the answer to, empty
	// for every statement.
	failing string
}

func (s *storage) query(_ context.Context, _, sql string) ([]map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, sql)
	switch {
	case s.err != nil && strings.Contains(sql, s.failing):
		return nil, s.err
	case strings.Contains(sql, "UNNEST"):
		return s.questions, nil
	case strings.Contains(sql, "count_if("):
		return s.counts, nil
	case strings.Contains(sql, "lag("):
		return s.around, nil
	case strings.HasPrefix(sql, "SELECT count(*)"):
		return []map[string]any{{"n": s.total}}, nil
	}
	return s.rows, nil
}

func (s *storage) statement(part string) string {
	for _, q := range s.asked {
		if strings.Contains(q, part) {
			return q
		}
	}
	return ""
}

func hours(t *testing.T) (*Reader, *storage, *audits) {
	t.Helper()
	store := epform.Field{Name: "store", Label: "Store", Type: epform.TypeSingleChoice, Choices: []epform.Choice{{Value: "n1", Label: "North Mall"}, {Value: "h1", Label: "Harbor"}}}
	bank := epform.Field{Name: "bank", Label: "Bank account", Type: epform.TypeText, Sensitive: true}
	pin := epform.Field{Name: "pin", Label: "PIN", Type: epform.TypeText, Sensitive: true}
	one := row(t, "e1", sentAt, epcollect.Submission{
		Version: 4, Spec: spec(store, bank, pin), Submitter: &epcollect.Submitter{Email: "sam@example.com"},
		Values: map[string]any{"store": "n1", "bank": "DE89 3704", "pin": "1234"},
	})
	// An answer somebody wrote into the table, sealed by nothing.
	spoil(t, one, "pin", "xx")
	st := &storage{
		rows: []map[string]any{one}, counts: []map[string]any{{"n": int64(37), "fits": int64(12), "sealed": int64(1)}},
		around: []map[string]any{{"previous_id": nil, "next_id": "e0", "n": int64(1), "fits": int64(12)}},
	}
	r, a := reader(t, nil, nil)
	r.Query = st.query
	r.People = func(_ context.Context, word string) ([]string, error) {
		if word == "sam" {
			return []string{"Sam@example.com"}, nil
		}
		return nil, nil
	}
	return r, st, a
}

func spoil(t *testing.T, row map[string]any, name, with string) {
	t.Helper()
	var p map[string]any
	require.NoError(t, json.Unmarshal([]byte(text(row["payload"])), &p))
	values, ok := p["values"].(map[string]any)
	require.True(t, ok)
	values[name] = with
	b, err := json.Marshal(p)
	require.NoError(t, err)
	row["payload"] = string(b)
}

func TestList_NamesEncryptedAnswersAndNeverGivesThem(t *testing.T) {
	r, st, a := hours(t)
	got, err := r.List(t.Context(), "scr_1", Asked{
		Words: []string{"sam", `O'Neil"s`}, Times: []listquery.Period{{From: sentAt.Add(-time.Hour), To: sentAt}}, Page: 2, PerPage: 50,
	})
	require.NoError(t, err)
	assert.Equal(t, 12, got.Total)
	assert.Equal(t, 37, got.All)
	assert.True(t, got.Encrypted)
	require.Len(t, got.Items, 1)
	one := got.Items[0]
	assert.Equal(t, map[string]any{"store": "North Mall"}, one.Answers, "a choice reads as the form showed it")
	assert.Equal(t, []string{"bank", "pin"}, one.Encrypted)
	assert.Equal(t, "sam@example.com", one.By)
	assert.Equal(t, 4, one.Version)
	all, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(all), "DE89")
	assert.NotContains(t, string(all), "enc:")
	assert.Empty(t, a.events, "nothing was decrypted")

	sql := st.statement("OFFSET")
	assert.Contains(t, sql, "ORDER BY received_at DESC, event_id DESC OFFSET 50 LIMIT 50")
	assert.Contains(t, sql, "received_at >= TIMESTAMP '2026-12-22 08:30:00.000000' AND received_at < TIMESTAMP '2026-12-22 09:30:00.000000'")
	assert.Contains(t, sql, "IN ('sam@example.com')")
	assert.Contains(t, sql, `'o''neil\"s'`, "a word is quoted for SQL and as JSON holds it")
	assert.Contains(t, sql, "NOT contains(", "an encrypted answer is not searched")
}

func TestLatest(t *testing.T) {
	r, st, _ := hours(t)
	got, err := r.Latest(t.Context(), "scr_1")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"store": "n1"}, got, "the values the form sends, no encrypted one")
	st.rows = nil
	got, err = r.Latest(t.Context(), "scr_1")
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = r.Latest(t.Context(), "scr_never_published")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestOne_AndItsPlace(t *testing.T) {
	r, st, _ := hours(t)
	one, place, err := r.One(t.Context(), "scr_1", "e'1", Asked{Oldest: true})
	require.NoError(t, err)
	assert.Equal(t, "e1", one.ID)
	assert.Equal(t, listquery.Place{Next: "e0", Position: 1, Total: 12}, place)
	assert.Contains(t, st.statement("lag("), "event_id = 'e''1'")
	assert.Contains(t, st.statement("lag("), "OVER (ORDER BY received_at, event_id)")
	st.rows = nil
	_, _, err = r.One(t.Context(), "scr_1", "gone", Asked{})
	assert.ErrorIs(t, err, ErrNoSubmission)
}

func TestShow_OneUnreadableAnswerDoesNotHideTheOthers(t *testing.T) {
	r, _, a := hours(t)
	got, err := r.Show(t.Context(), "scr_1", "e1", nil, Viewer{Email: "owner@example.com"})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"bank": "DE89 3704"}, got.Answers)
	assert.Equal(t, map[string]string{"pin": UnreadableKey}, got.Unreadable)
	require.Len(t, a.events, 1)
	assert.Equal(t, "owner@example.com", a.events[0].UserEmail)
	assert.Equal(t, []string{"bank"}, a.events[0].Parameters["fields"])

	got, err = r.Show(t.Context(), "scr_1", "e1", []string{"store"}, Viewer{})
	require.NoError(t, err)
	assert.Empty(t, got.Answers, "only an encrypted answer is shown here")
	assert.Len(t, a.events, 1)
}

func TestForm_TheQuestionsAsPeopleReadThem(t *testing.T) {
	r, st, _ := hours(t)
	st.questions = []map[string]any{
		{"name": "opens_at", "first_version": int64(1), "last_version": int64(3), "last_at": sentAt.Add(-time.Hour), "n": int64(9), "questions": nil, "fields": `["opens_at"]`, "sealed": false},
		{"name": "bank", "first_version": int64(4), "last_version": int64(4), "last_at": sentAt, "n": int64(2), "questions": `[{"name":"bank","label":"Bank account","type":"text"}]`, "fields": `["store","bank"]`, "sealed": true},
		{"name": "store", "first_version": int64(1), "last_version": int64(4), "last_at": sentAt, "n": int64(11), "questions": `[{"name":"store","label":"Store","type":"single_choice"}]`, "fields": `["store","bank"]`, "sealed": false},
	}
	got, err := r.Form(t.Context(), "scr_1")
	require.NoError(t, err)
	assert.Equal(t, []Question{
		{Name: "store", Label: "Store", Type: "single_choice", Now: true, FromVersion: 1, ToVersion: 4},
		{Name: "bank", Label: "Bank account", Type: "text", Encrypted: true, Now: true, FromVersion: 4, ToVersion: 4},
		{Name: "opens_at", Label: "Opens at", FromVersion: 1, ToVersion: 3},
	}, got.Questions)
	assert.Equal(t, "webhook_form_apply", got.Table)

	without, err := r.SentFile(t.Context(), "scr_1", Asked{}, FileWish{Format: FormatCSV})
	require.NoError(t, err)
	assert.Equal(t, "Received (UTC),Sent by,Store,Opens at\n2026-12-22 09:30:00,sam@example.com,North Mall,\n", string(without.Data))
	with, err := r.SentFile(t.Context(), "scr_1", Asked{}, FileWish{Format: FormatXLSX, Encrypted: true})
	require.NoError(t, err)
	f, err := excelize.OpenReader(strings.NewReader(string(with.Data)))
	require.NoError(t, err)
	rows, err := f.GetRows("Submissions")
	require.NoError(t, err)
	assert.Equal(t, "DE89 3704", rows[1][3])
}

func TestSent_TheStorageDoesNotAnswer(t *testing.T) {
	r, st, _ := hours(t)
	st.err = errors.New("dial tcp 10.0.0.1: refused")
	_, err := r.List(t.Context(), "scr_1", Asked{Page: 1, PerPage: 50})
	var away *UnreachableError
	require.ErrorAs(t, err, &away)
	assert.Equal(t, "scratch", away.Connection)
	_, err = r.List(t.Context(), "scr_2", Asked{})
	assert.ErrorIs(t, err, ErrNoForm)
}

func TestMarkGone(t *testing.T) {
	r, _, _ := hours(t)
	r.Files = func(_ context.Context, ids []string) (map[string]bool, error) {
		assert.ElementsMatch(t, []string{"r1", "r2"}, ids)
		return map[string]bool{"r1": true}, nil
	}
	there, gone := map[string]any{"resource_id": "r1"}, map[string]any{"resource_id": "r2"}
	answers := map[string]any{"photo": []any{there, gone}, "x": "r3"}
	require.NoError(t, r.markGone(t.Context(), answers))
	assert.Equal(t, false, there["deleted"])
	assert.Equal(t, true, gone["deleted"])
}
