package resource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseTimes(t *testing.T) {
	noon := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	for name, tt := range map[string]struct {
		had     *time.Time
		asked   siteTimes
		refused string
		from    string // after the change, "" for none
		until   string
	}{
		"neither":                          {had: &noon, from: "2027-03-01T12:00:00Z"},
		"an offset":                        {asked: siteTimes{From: new("2027-03-01T04:00:00-08:00")}, from: "2027-03-01T12:00:00Z"},
		"no seconds":                       {asked: siteTimes{From: new(" 2027-03-01T12:00Z ")}, from: "2027-03-01T12:00:00Z"},
		"cleared":                          {had: &noon, asked: siteTimes{From: new("")}},
		"until keeps from":                 {had: &noon, asked: siteTimes{Until: new("2027-03-02T00:00:00Z")}, from: "2027-03-01T12:00:00Z", until: "2027-03-02T00:00:00Z"},
		"until at from":                    {had: &noon, asked: siteTimes{Until: new("2027-03-01T12:00:00Z")}, refused: "visible_until (2027-03-01T12:00:00Z) must be after visible_from"},
		"until before from, both sent":     {asked: siteTimes{From: new("2027-03-02T00:00:00Z"), Until: new("2027-03-01T00:00:00Z")}, refused: "must be after"},
		"from cleared as until goes first": {had: &noon, asked: siteTimes{From: new(""), Until: new("2027-02-01T00:00:00Z")}, until: "2027-02-01T00:00:00Z"},
		"no zone":                          {asked: siteTimes{From: new("2027-03-01T12:00:00")}, refused: `visible_from "2027-03-01T12:00:00" names no time zone`},
		"no zone, as a form writes it":     {asked: siteTimes{Until: new("2027-03-01 12:00")}, refused: "visible_until"},
		"a date":                           {asked: siteTimes{From: new("2027-03-01")}, refused: "is not a time"},
		"a word":                           {asked: siteTimes{Until: new("tomorrow")}, refused: "is not a time"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := parseTimes(&Resource{VisibleFrom: tt.had}, tt.asked)
			if tt.refused != "" {
				require.Error(t, err)
				assert.True(t, isInvalid(err))
				assert.Contains(t, err.Error(), tt.refused)
				assert.False(t, got.Named())
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.asked.Named(), got.Named())
			from, until := got.Over(tt.had, nil)
			for _, p := range []struct {
				at   *time.Time
				want string
			}{{from, tt.from}, {until, tt.until}} {
				if p.want == "" {
					assert.Nil(t, p.at)
					continue
				}
				require.NotNil(t, p.at)
				assert.Equal(t, p.want, p.at.Format(time.RFC3339Nano))
			}
		})
	}
}

func TestFormTimes(t *testing.T) {
	assert.False(t, formTimes(url.Values{"visible_from": {" "}}).Named(), "an empty field names no time")
	assert.Equal(t, siteTimes{Until: new("2027-03-01T12:00Z")}, formTimes(url.Values{"visible_until": {"2027-03-01T12:00Z"}}))
}

func TestTimesSetClauses(t *testing.T) {
	change, err := parseTimes(nil, siteTimes{Until: new("2027-03-02T00:00:00Z")})
	require.NoError(t, err)
	set, args := change.setClauses(4)
	assert.Equal(t, []string{"visible_until = $4"}, set)
	require.Len(t, args, 1)
	set, args = timesChange{}.setClauses(1)
	assert.Empty(t, set)
	assert.Empty(t, args)
}

func TestWriteTimes(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE resources SET`).WithArgs("r1", true, sql.NullTime{}, false, sql.NullTime{}).WillReturnError(errors.New("db down"))
	mock.ExpectExec(`UPDATE resources SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	tx, err := db.BeginTx(context.Background(), nil)
	require.NoError(t, err)
	require.NoError(t, timesChange{}.write(context.Background(), tx, "r1"), "no change writes nothing")
	change, err := parseTimes(nil, siteTimes{From: new("")})
	require.NoError(t, err)
	require.ErrorContains(t, change.write(context.Background(), tx, "r1"), "db down")
	require.NoError(t, change.write(context.Background(), tx, "r1"))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestTimesError(t *testing.T) {
	refused := timesError(fmt.Errorf("writing: %w", &pq.Error{Code: checkViolationCode, Constraint: timesConstraint}))
	assert.True(t, isInvalid(refused))
	assert.Contains(t, refused.Error(), "read the file and try again")
	for _, err := range []error{errors.New("db down"), &pq.Error{Code: checkViolationCode, Constraint: "other"}} {
		assert.Equal(t, err, timesError(err))
	}
}

func TestStoredTimes(t *testing.T) {
	assert.Nil(t, utcTime(sql.NullTime{}))
	at := time.Date(2027, 3, 1, 4, 0, 0, 0, time.FixedZone("", -8*3600))
	assert.Equal(t, "2027-03-01T12:00:00Z", utcTime(nullTime(&at)).Format(time.RFC3339))
}

// A change of times alone leaves what search indexed alone, and writes only
// the time named.
func TestBuildUpdate_TimesAlone(t *testing.T) {
	times, err := parseTimes(nil, siteTimes{Until: new("2027-03-02T00:00:00Z")})
	require.NoError(t, err)
	query, args := buildUpdate("r1", "", Update{Times: times})
	assert.Equal(t, "UPDATE resources SET updated_at = now(), updated_by = $1, visible_until = $2 WHERE id = $3 AND deleted_at IS NULL RETURNING index_policy, scope, COALESCE(scope_id, ''), path", query)
	assert.Equal(t, "r1", args[2])

	query, args = buildUpdate("r1", "", Update{Times: times, DisplayName: new("n")})
	assert.Contains(t, query, "embedding = NULL")
	assert.Contains(t, query, "visible_until = $3 WHERE id = $4")
	assert.Len(t, args, 4)
}

func TestUpdateTimes_AConcurrentChangeIsRefused(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("UPDATE resources SET").WillReturnError(&pq.Error{Code: "23514", Constraint: "resources_visible_order_check"})
	err = UpdateFields(context.Background(), Deps{Store: NewPostgresStore(db)}, &Claims{}, &Resource{ID: "r1"}, Update{VisibleFrom: new("2027-03-02T00:00:00Z")})
	require.Error(t, err)
	assert.True(t, isInvalid(err), "a pair another writer moved is the caller's to retry: %v", err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func patchTimes(t *testing.T, h *Handler, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodPatch, "/api/v1/resources/"+id, strings.NewReader(body)))
	return w
}

func TestHandleUpdate_Times(t *testing.T) {
	f := newVersionedHandler(t, okExtractor)
	res := seedResource(f.store, f.s3, "r1", ScopeGlobal, "", "someone")

	w := patchTimes(t, f.handler, "r1", `{"visible_from":"2027-03-01T08:00:00-08:00"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "2027-03-01T16:00:00Z", decodeJSON(t, w.Body)["visible_from"])

	for _, body := range []string{`{"visible_until":"2027-03-01T16:00:00Z"}`, `{"visible_until":"2028-01-01T00:00:00"}`, `{"visible_until":"2027-01-01T00:00:00Z","path":"elsewhere"}`} {
		w = patchTimes(t, f.handler, "r1", body)
		assert.Equal(t, http.StatusBadRequest, w.Code, body)
		assert.Contains(t, w.Body.String(), "visible_until")
	}
	assert.Equal(t, "samples", res.Path, "a refused time moves nothing")
	assert.Nil(t, res.VisibleUntil)

	// A move and its times are one write.
	w = patchTimes(t, f.handler, "r1", `{"path":"elsewhere","visible_from":"","visible_until":"2027-05-01T00:00:00Z"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, res.VisibleFrom)
	require.NotNil(t, res.VisibleUntil)
	assert.Equal(t, "elsewhere", res.Path)

	// Named where the file already is, the times are written without a move.
	w = patchTimes(t, f.handler, "r1", `{"path":"elsewhere","visible_until":""}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Nil(t, res.VisibleUntil)
}

// Someone an editor share lets describe a file does not decide when sites
// show it.
func TestHandleUpdate_TimesNeedTheAuthorityToChangeTheFile(t *testing.T) {
	store, s3 := newMockStore(), newMockS3()
	seedResource(store, s3, "res-1", ScopeUser, "owner", "owner")
	w := patchTimes(t, newTestHandler(store, s3, sharedCaller("editor")), "res-1", `{"visible_from":""}`)
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
}

func upload(t *testing.T, h *Handler, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	all := map[string]string{"scope": "global", "path": "posts", "display_name": "Post", "description": "A post"}
	maps.Copy(all, fields)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, buildMultipartRequest(t, all, []byte(`{"title":"x"}`), "post.json"))
	return w
}

func TestHandleCreate_Times(t *testing.T) {
	f := newVersionedHandler(t, okExtractor)
	w := upload(t, f.handler, map[string]string{"visible_from": "2027-03-01T08:00"})
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "visible_from")
	assert.Empty(t, f.s3.objects, "a refused time stores nothing")

	w = upload(t, f.handler, map[string]string{"visible_from": "2027-03-01T08:00Z", "visible_until": ""})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	got := decodeJSON(t, w.Body)
	assert.Equal(t, "2027-03-01T08:00:00Z", got["visible_from"])
	assert.NotContains(t, got, "visible_until")

	// The same bytes again, to an address already taken: no version, and the
	// time it names is kept.
	w = upload(t, f.handler, map[string]string{"if_exists": "skip_unchanged", "visible_until": "2027-04-01T08:00Z"})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	got = decodeJSON(t, w.Body)
	assert.Equal(t, "unchanged", got["outcome"])
	assert.Equal(t, "2027-04-01T08:00:00Z", got["visible_until"])
	assert.Equal(t, "2027-03-01T08:00:00Z", got["visible_from"])
	w = upload(t, f.handler, map[string]string{"if_exists": "skip_unchanged", "visible_until": "2027-01-01T08:00Z"})
	assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

// New content keeps the times; a revision that names them moves them with it,
// and a pair out of order stores nothing.
func TestReviseContent_Times(t *testing.T) {
	f := newVersionedHandler(t, okExtractor)
	res := seedResource(f.store, f.s3, "r1", ScopeGlobal, "", "someone")
	from := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	res.VisibleFrom = &from
	stored := len(f.s3.objects)
	_, _, err := ReviseContent(context.Background(), f.handler.deps, res, &Claims{Sub: "u"}, RevisionUpload{Content: strings.NewReader("a"), VisibleUntil: new("2027-01-01T00:00:00Z")})
	require.Error(t, err)
	assert.Len(t, f.s3.objects, stored)

	got, _, err := ReviseContent(context.Background(), f.handler.deps, res, &Claims{Sub: "u"}, RevisionUpload{Content: strings.NewReader("a")})
	require.NoError(t, err)
	assert.Equal(t, &from, got.VisibleFrom)
	got, _, err = ReviseContent(context.Background(), f.handler.deps, res, &Claims{Sub: "u"}, RevisionUpload{Content: strings.NewReader("b"), VisibleFrom: new("")})
	require.NoError(t, err)
	assert.Nil(t, got.VisibleFrom)
}

func TestHandleGet_OnSites(t *testing.T) {
	store, s3 := newMockStore(), newMockS3()
	seedResource(store, s3, "r1", ScopeGlobal, "", "someone")
	h := newTestHandler(store, s3, okExtractor)
	get := func() map[string]any {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/resources/r1", http.NoBody))
		require.Equal(t, http.StatusOK, w.Code)
		return decodeJSON(t, w.Body)
	}
	assert.NotContains(t, get(), "on_sites")
	h.deps.OnSites = func(context.Context, *Claims, *Resource) ([]string, bool, error) {
		return nil, false, errors.New("db down")
	}
	assert.NotContains(t, get(), "on_sites", "a failed lookup leaves the file readable")
	h.deps.OnSites = func(_ context.Context, c *Claims, r *Resource) ([]string, bool, error) {
		assert.NotNil(t, c)
		assert.Equal(t, "r1", r.ID)
		return []string{"fair"}, true, nil
	}
	assert.Equal(t, map[string]any{"names": []any{"fair"}, "others": true}, get()["on_sites"])
}

// unreadStore cannot read a resource back.
type unreadStore struct{ *mockStore }

func (unreadStore) Get(context.Context, string) (*Resource, error) { return nil, errors.New("db down") }

func TestKeepOccupant_AFailedReadBackIsReported(t *testing.T) {
	f := newVersionedHandler(t, okExtractor)
	seedVersionedResource(t, f.store, f.s3, f.versions)
	f.handler.deps.Store = unreadStore{f.store}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/resources", http.NoBody)
	claims, err := okExtractor(r)
	require.NoError(t, err)
	until := time.Date(2027, 4, 1, 8, 0, 0, 0, time.UTC)
	w := httptest.NewRecorder()
	f.handler.keepOccupant(w, r, claims, f.store.resources[seedResourceID], siteTimes{Until: new(until.Format(time.RFC3339))})
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "reading updated resource")
	assert.NotContains(t, w.Body.String(), "db down")
}
