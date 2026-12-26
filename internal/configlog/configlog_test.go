package configlog

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type embedded struct {
	Inner string `json:"inner"`
}

func TestJSONFields(t *testing.T) {
	type named struct {
		Plain    string
		Tagged   string `json:"tagged,omitempty"`
		Skipped  string `json:"-"`
		private  string
		embedded // its fields are this one's
	}
	assert.Equal(t, []string{"Plain", "tagged", "inner"}, jsonFields(reflect.TypeFor[*named]()), named{}.private)
	assert.Empty(t, jsonFields(reflect.TypeFor[map[string]string]()), "a map's keys are data")
}

func TestConnectionFields(t *testing.T) {
	was := WithDescription(map[string]any{"base_url": "https://a", "credential": "one", "static_headers": map[string]any{"X-Key": "v"}, "gone_key": "sk-live"}, "CRM")
	now := WithDescription(map[string]any{"base_url": "https://a", "credential": "two", "static_headers": map[string]any{"X-Key": "w"}, "auth_mode": ""}, "CRM")
	got := ConnectionFields("api", was, now)
	assert.Contains(t, got, "credential")
	assert.Contains(t, got, OtherFields, "a key the kind does not have is not named")
	for _, never := range []string{"base_url", "description", "auth_mode", "gone_key", "X-Key", "sk-live"} {
		assert.NotContains(t, got, never)
	}
	assert.Equal(t, []string{"description"}, ConnectionFields("api", was, WithDescription(was, "")))
	assert.Equal(t, []string{}, ConnectionFields("api", was, was))
	assert.Equal(t, []string{OtherFields}, ConnectionFields("nosuch", nil, map[string]any{"host": "a", "bad": func() {}}))
}

func TestWrites(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	down := errors.New("down")
	at := time.Unix(1, 0)

	mock.ExpectExec("INSERT INTO platform_settings.*INSERT INTO config_changelog").
		WithArgs("s", []byte(`{"inner":"v"}`), "ana", `{"inner"}`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, SaveSection(t.Context(), db, "s", embedded{Inner: "v"}, "ana"))
	mock.ExpectExec("INSERT INTO platform_settings").WillReturnError(down)
	require.ErrorIs(t, SaveSection(t.Context(), db, "s", embedded{}, "ana"), down)
	require.Error(t, SaveSection(t.Context(), db, "s", func() {}, "ana"))

	c := Connection{Kind: "api", Name: "crm", Config: []byte("{}"), By: "ana", At: at}
	mock.ExpectExec("INSERT INTO connection_instances.*INSERT INTO config_changelog").
		WithArgs("api", "crm", []byte("{}"), "", "ana", at, `{"credential"}`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, SaveConnection(t.Context(), db, c, []string{"credential"}))
	mock.ExpectExec("INSERT INTO connection_instances").WillReturnError(down)
	require.ErrorIs(t, SaveConnection(t.Context(), db, c, nil), down)

	mock.ExpectExec("DELETE FROM connection_instances.*INSERT INTO config_changelog").
		WithArgs("api", "crm", "bo", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	res, err := DeleteConnection(WithAuthor(t.Context(), "bo"), db, "api", "crm")
	require.NoError(t, err)
	n, _ := res.RowsAffected()
	assert.EqualValues(t, 1, n)
	mock.ExpectExec("DELETE FROM connection_instances").WithArgs("api", "crm", "", sqlmock.AnyArg()).WillReturnError(down)
	_, err = DeleteConnection(t.Context(), db, "api", "crm")
	require.ErrorIs(t, err, down)
	require.NoError(t, mock.ExpectationsWereMet())
}

// Every write of what the Change Log covers is one it records: a statement
// that changes one of these tables is built into a Change (#3563).
func TestEveryWriteIsRecorded(t *testing.T) {
	tables := []string{"platform_settings", "connection_instances", "persona_definitions", "notification_channels", "bot_checks"}
	write := regexp.MustCompile(`(?i)(INSERT INTO|UPDATE|DELETE FROM)\s+(` + strings.Join(tables, "|") + `)\b`)
	// Rows the platform adds for connections its own file declares, by no one.
	const exempt = "internal/platform/connbackfill/connbackfill.go"
	repo := os.DirFS(filepath.Join("..", ".."))
	found := 0
	for _, dir := range []string{"cmd", "internal", "pkg"} {
		require.NoError(t, fs.WalkDir(repo, dir, func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || path == exempt {
				return err
			}
			src, err := fs.ReadFile(repo, path)
			if err != nil {
				return fmt.Errorf("reading %s: %w", path, err)
			}
			// The names first: the expression over every file of the tree took two
			// minutes with the race detector.
			if !slices.ContainsFunc(tables, func(name string) bool {
				return bytes.Contains(src, []byte(name)) || bytes.Contains(src, []byte(strings.ToUpper(name)))
			}) {
				return nil
			}
			for _, at := range write.FindAllIndex(src, -1) {
				found++
				before := string(src[:at[0]])
				field, change := strings.LastIndex(before, "Write: `"), strings.LastIndex(before, "`")
				assert.True(t, field >= 0 && field+len("Write: ") == change, "%s: %q is not recorded in the Change Log", path, src[at[0]:at[1]])
			}
			return nil
		}))
	}
	assert.GreaterOrEqual(t, found, 9)
}

func TestKinds(t *testing.T) {
	assert.Equal(t, []string{"platform", "setting", "connection", "persona"}, Kinds())
}

// A change of a part that fails at any step says so and is not committed.
func TestChangeSection_Failures(t *testing.T) {
	down := errors.New("down")
	same := func(v embedded, _ bool) (embedded, error) { return v, nil }
	row := func(v string) *sqlmock.Rows { return sqlmock.NewRows([]string{"value"}).AddRow([]byte(v)) }
	for name, prepare := range map[string]func(sqlmock.Sqlmock){
		"begin": func(m sqlmock.Sqlmock) { m.ExpectBegin().WillReturnError(down) },
		"hold": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec("pg_advisory_xact_lock").WillReturnError(down)
			m.ExpectRollback()
		},
		"read": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
			m.ExpectQuery("FOR UPDATE").WillReturnError(down)
			m.ExpectRollback()
		},
		"decode": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
			m.ExpectQuery("FOR UPDATE").WillReturnRows(row("[]"))
			m.ExpectRollback()
		},
		"write": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
			m.ExpectQuery("FOR UPDATE").WillReturnRows(row("{}"))
			m.ExpectExec("INSERT INTO platform_settings").WillReturnError(down)
			m.ExpectRollback()
		},
		"commit": func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
			m.ExpectQuery("FOR UPDATE").WillReturnRows(row("{}"))
			m.ExpectExec("INSERT INTO platform_settings").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit().WillReturnError(down)
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			prepare(mock)
			require.Error(t, ChangeSection(t.Context(), db, "s", "ana", same))
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
