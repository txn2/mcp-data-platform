package library

import (
	"context"
	"strconv"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sections is an Opener whose person has some sections and opens some items.
type sections struct {
	reaches map[Kind]bool
	opens   func(id string) bool
	err     error
	asked   map[Kind][]string
}

func (s *sections) Reaches(_ context.Context, kind Kind) bool { return s.reaches[kind] }

func (s *sections) Open(_ context.Context, kind Kind, ids []string) (map[string]Item, error) {
	if s.asked == nil {
		s.asked = map[Kind][]string{}
	}
	s.asked[kind] = append(s.asked[kind], ids...)
	out := map[string]Item{}
	for _, id := range ids {
		if s.opens(id) {
			out[id] = Item{Name: "Now " + id, OwnerEmail: "ann@example.com"}
		}
	}
	return out, s.err
}

func (*sections) Describe(_ context.Context, items []Item) error {
	for i := range items {
		items[i].Address = "described"
	}
	return nil
}

func entryRows(kind Kind, from, to int) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"kind", "id", "name", "content_type", "owner_email", "at", "updated_at"})
	for i := from; i < to; i++ {
		rows.AddRow(string(kind), strconv.Itoa(i), "Was "+strconv.Itoa(i), "", "", time.Unix(int64(1000-i), 0), time.Unix(0, 0))
	}
	return rows
}

// The items a person can no longer open leave no gap: the next ones are read
// until the list is as long as asked, and it says the name the rule's own
// read gave.
func TestEntriesReadOnPastWhatDoesNotOpen(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM portal_opens l JOIN sites").WithArgs("site", "u1", 3, 0).WillReturnRows(entryRows(KindSite, 0, 3))
	mock.ExpectQuery("FROM portal_opens l JOIN sites").WithArgs("site", "u1", 12, 3).WillReturnRows(entryRows(KindSite, 2, 14))
	by := &sections{reaches: map[Kind]bool{KindSite: true}, opens: func(id string) bool { return id != "0" && id != "1" }}
	got, err := s.RecentEntries(t.Context(), "u1", reach(), Query{Kinds: []Kind{KindSite, KindPrompt}, Limit: 3}, by)
	require.NoError(t, err)
	require.Len(t, got, 3)
	for i, want := range []string{"2", "3", "4"} {
		assert.Equal(t, want, got[i].ID, "an entry that two reads have is listed once")
		assert.Equal(t, "Now "+want, got[i].Name)
		assert.Equal(t, KindSite, got[i].Kind)
		assert.Equal(t, "described", got[i].Address)
		assert.False(t, got[i].At.IsZero())
	}
	assert.NotContains(t, by.asked, KindPrompt, "nothing is read of a section the person does not have")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestEntriesOfNoSectionReadNothing(t *testing.T) {
	s, mock := newMock(t)
	got, err := s.FavoriteEntries(t.Context(), "u1", reach(), Query{Kinds: []Kind{KindProject}, Sort: ByName}, &sections{})
	require.NoError(t, err)
	assert.Equal(t, []Item{}, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A rule that cannot be read is a failure, never a shorter list.
func TestEntriesFailWithTheirRule(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectQuery("FROM portal_favorites l JOIN prompts").WillReturnRows(entryRows(KindPrompt, 0, 1))
	by := &sections{reaches: map[Kind]bool{KindPrompt: true}, opens: func(string) bool { return true }, err: errBoom}
	_, err := s.FavoriteEntries(t.Context(), "u1", reach(), Query{Kinds: []Kind{KindPrompt}}, by)
	require.ErrorIs(t, err, errBoom)
}

func TestTheKindsAreStoredAsLinksNameThem(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectExec("INSERT INTO portal_opens").WithArgs("u1", "knowledge_page", "k1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.RecordOpen(t.Context(), "u1", KindPage, "k1"))
	mock.ExpectExec("INSERT INTO portal_opens").WithArgs("u1", "resource", "r1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.RecordOpen(t.Context(), "u1", KindFile, "r1"))
	mock.ExpectExec("INSERT INTO portal_favorites").WithArgs("u1", "knowledge_page", "k1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Star(t.Context(), "u1", KindPage, "k1"))
	require.NoError(t, mock.ExpectationsWereMet())
}

// Every star of a kind is named, past the most entries a list has, and an
// application the person can no longer open is not.
func TestEveryStarOfAKindIsNamed(t *testing.T) {
	s, mock := newMock(t)
	rows := sqlmock.NewRows([]string{"target_id"})
	for i := range MaxLimit + 50 {
		rows.AddRow(strconv.Itoa(i))
	}
	mock.ExpectQuery("SELECT target_id FROM portal_favorites").WithArgs("u1", "application").WillReturnRows(rows)
	by := &sections{reaches: map[Kind]bool{KindApplication: true}, opens: func(id string) bool { return id != "7" }}
	got, err := s.StarredIDs(t.Context(), "u1", KindApplication, by)
	require.NoError(t, err)
	assert.Len(t, got, MaxLimit+49)
	assert.NotContains(t, got, "7")

	mock.ExpectQuery("SELECT target_id FROM portal_favorites").WithArgs("u1", "asset").WillReturnRows(sqlmock.NewRows([]string{"target_id"}).AddRow("a2").AddRow("a1"))
	got, err = s.StarredIDs(t.Context(), "u1", KindAsset, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"a1", "a2"}, got)

	got, err = s.StarredIDs(t.Context(), "u1", KindSite, by)
	require.NoError(t, err)
	assert.Empty(t, got, "a section the person does not have is not read")

	mock.ExpectQuery("SELECT target_id FROM portal_favorites").WillReturnRows(sqlmock.NewRows([]string{"target_id"}).AddRow("a1"))
	by.err = errBoom
	_, err = s.StarredIDs(t.Context(), "u1", KindApplication, by)
	require.ErrorIs(t, err, errBoom)
	mock.ExpectQuery("SELECT target_id FROM portal_favorites").WillReturnError(errBoom)
	_, err = s.StarredIDs(t.Context(), "u1", KindAsset, by)
	require.ErrorIs(t, err, errBoom)
	require.NoError(t, mock.ExpectationsWereMet())
}
