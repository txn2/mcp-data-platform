package duplicates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetsimilar"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalnoop"
	"github.com/txn2/mcp-data-platform/internal/portal/whocan"
)

var (
	ann   = &access.User{UserID: "u-ann", Email: "ann@example.com"}
	admin = &access.User{UserID: "u-ad", Email: "ad@example.com", Roles: []string{"admin"}}
)

// assets are ann's, all but theirs.
type assets struct {
	portaldomain.AssetStore
	err error
}

func (a assets) GetByIDs(_ context.Context, ids []string) (map[string]*portaldomain.Asset, error) {
	out, at := map[string]*portaldomain.Asset{}, time.Now()
	for _, id := range ids {
		switch id {
		case "gone":
		case "theirs":
			out[id] = &portaldomain.Asset{ID: id, OwnerID: "u-bob", OwnerEmail: "bob@example.com"}
		case "trashed":
			out[id] = &portaldomain.Asset{ID: id, OwnerID: ann.UserID, OwnerEmail: ann.Email, DeletedAt: &at}
		default:
			out[id] = &portaldomain.Asset{ID: id, OwnerID: ann.UserID, OwnerEmail: ann.Email}
		}
	}
	return out, a.err
}

// groups counts what was looked at and records whose assets it was asked for.
type groups struct {
	asked assetsimilar.GroupsQuery
	err   error
}

func (g *groups) Looked(_ context.Context, q assetsimilar.GroupsQuery) (all, compared int, err error) {
	g.asked = q
	return 2400, 2000, g.err
}

func (*groups) Groups(context.Context, assetsimilar.GroupsQuery) ([]assetsimilar.Group, error) {
	return nil, nil
}

type page struct {
	mock   sqlmock.Sqlmock
	groups *groups
	assets assets
	mux    *http.ServeMux
}

func newPage(t *testing.T, store assets) *page {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	mock.MatchExpectationsInOrder(false)
	p := &page{mock: mock, groups: &groups{}, assets: store, mux: http.NewServeMux()}
	Mount(Config{Library: library.New(db, p.groups), Assets: store, DB: db, Who: whocan.Reader{DB: db}})(p.mux,
		access.New(access.Config{Assets: store, Shares: portalnoop.NewShareStore(), AdminRoles: []string{"admin"}}))
	return p
}

func (p *page) get(t *testing.T, target string, user *access.User) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/duplicates/"+target, http.NoBody)
	if user != nil {
		r = r.WithContext(access.ContextWithUser(r.Context(), user))
	}
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, r)
	return w
}

func TestListOfNoDuplicates(t *testing.T) {
	p := newPage(t, assets{})
	w := p.get(t, "list?per_page=1000", ann)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.JSONEq(t, `{"groups":[],"total":0,"members":0,"dismissed":0,"assets":2400,"compared":2000,"page":1,"per_page":100}`, w.Body.String())
	require.NotNil(t, p.groups.asked.Owner, "a member's own assets are compared")
	assert.Equal(t, "u-ann", p.groups.asked.Owner.UserID)

	require.Equal(t, http.StatusOK, p.get(t, "list?everyone=true", admin).Code)
	assert.Nil(t, p.groups.asked.Owner, "an administrator can ask for everybody's")
}

func TestListRefusals(t *testing.T) {
	p := newPage(t, assets{})
	assert.Equal(t, http.StatusUnauthorized, p.get(t, "list", nil).Code)
	assert.Equal(t, http.StatusForbidden, p.get(t, "list?everyone=true", ann).Code)
	for _, q := range []string{"page=0", "page=x", "per_page=-1", "per_page=many"} {
		w := p.get(t, "list?"+q, ann)
		assert.Equal(t, http.StatusBadRequest, w.Code, q)
		assert.Contains(t, w.Body.String(), "page and per_page are numbers from 1", q)
	}
	p.groups.err = errors.New("relation secret")
	w := p.get(t, "list", ann)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "The possible duplicates could not be loaded. Try again.")
	assert.NotContains(t, w.Body.String(), "secret")
}

// opens says who can open an asset besides its owner: addresses, everyone or
// link.
func (p *page) opens(id string, by ...string) {
	rows := sqlmock.NewRows([]string{"email", "user", "persona", "mode", "via"})
	for _, who := range by {
		switch who {
		case "everyone":
			rows.AddRow("", "", "", "authenticated", "")
		case "link":
			rows.AddRow("", "", "", "public", "")
		default:
			rows.AddRow(who, "", "", "restricted", "")
		}
	}
	p.mock.ExpectQuery("FROM portal_shares").WithArgs(id, "ann@example.com").WillReturnRows(rows)
	p.mock.ExpectQuery("no_access").WillReturnRows(sqlmock.NewRows([]string{"email"}))
}

func (p *page) users(id string, kindAndID ...string) {
	rows := sqlmock.NewRows([]string{"kind", "id"})
	for _, u := range kindAndID {
		kind, one, _ := strings.Cut(u, " ")
		rows.AddRow(kind, one)
	}
	p.mock.ExpectQuery("portal_collection_items").WithArgs(id).WillReturnRows(rows)
}

func TestEffect(t *testing.T) {
	for name, tc := range map[string]struct {
		keep, one, two []string
		want           Effect
	}{
		"people of a copy alone": {[]string{"bob@example.com"}, []string{"bob@example.com", "cy@example.com"}, []string{"cy@example.com", "di@example.com"}, Effect{People: 2, Links: 2}},
		"a copy for everyone":    {nil, []string{"everyone"}, nil, Effect{Everyone: true, Links: 2}},
		"a copy with a link":     {nil, nil, []string{"link"}, Effect{Everyone: true, Links: 2}},
		"the kept one is open":   {[]string{"everyone"}, []string{"cy@example.com", "everyone"}, []string{"link"}, Effect{Links: 2}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPage(t, assets{})
			p.opens("k", tc.keep...)
			p.opens("c1", tc.one...)
			p.opens("c2", tc.two...)
			// c1 links c2, which goes too; the collection holds both.
			p.users("c1", "collection col")
			p.users("c2", "asset c1", "collection col", "prompt p")
			w := p.get(t, "effect?keep=k&id=c1&id=c2", ann)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var got Effect
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			assert.Equal(t, tc.want, got)
			assert.NoError(t, p.mock.ExpectationsWereMet())
		})
	}
}

func TestEffectRefusals(t *testing.T) {
	p := newPage(t, assets{})
	assert.Equal(t, http.StatusUnauthorized, p.get(t, "effect?keep=k&id=c", nil).Code)
	for name, q := range map[string]string{
		"nothing kept": "id=c", "no copy": "keep=k", "the kept one among them": "keep=k&id=c&id=k", "too many": "keep=k" + strings.Repeat("&id=c", maxCopies+1),
	} {
		w := p.get(t, "effect?"+q, ann)
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
		assert.Contains(t, w.Body.String(), "name the asset to keep and up to 50 others", name)
	}
	for _, q := range []string{"keep=k&id=theirs", "keep=theirs&id=c", "keep=k&id=gone", "keep=k&id=c&id=trashed"} {
		w := p.get(t, "effect?"+q, ann)
		assert.Equal(t, http.StatusNotFound, w.Code, q)
		assert.Contains(t, w.Body.String(), "not found", "what is not the caller's answers like what is not there")
	}
	assert.NoError(t, p.mock.ExpectationsWereMet(), "nothing was read about them")
	assert.Equal(t, http.StatusInternalServerError, newPage(t, assets{err: errors.New("down")}).get(t, "effect?keep=k&id=c", ann).Code)
}

// Without everything read there is no number: it would say that nobody loses
// anything.
func TestEffectThatCannotBeReadIsNotNone(t *testing.T) {
	p := newPage(t, assets{})
	p.opens("k")
	p.opens("c")
	p.mock.ExpectQuery("portal_collection_items").WillReturnError(errors.New("down"))
	assert.Equal(t, http.StatusInternalServerError, p.get(t, "effect?keep=k&id=c", ann).Code)

	p = newPage(t, assets{})
	p.opens("k")
	p.users("c")
	p.mock.ExpectQuery("FROM portal_shares").WithArgs("c", "ann@example.com").WillReturnError(errors.New("down"))
	assert.Equal(t, http.StatusInternalServerError, p.get(t, "effect?keep=k&id=c", ann).Code)
}
