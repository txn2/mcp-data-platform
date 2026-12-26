package assetshare

import (
	"context"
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
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

type memShares struct {
	portaldomain.ShareStore
	rows    []portaldomain.Share
	edits   string // the id of who may edit
	colls   []string
	collErr error
	err     error
	// collPerm is what everyone holds on a collection.
	collPerm portaldomain.SharePermission
}

func (m *memShares) ListByAsset(context.Context, string) ([]portaldomain.Share, error) {
	return m.rows, m.err
}

func (m *memShares) ListByCollection(context.Context, string) ([]portaldomain.Share, error) {
	return m.rows, m.err
}

func (m *memShares) ListByPrompt(context.Context, string) ([]portaldomain.Share, error) {
	return m.rows, m.err
}

func (m *memShares) Insert(_ context.Context, s *portaldomain.Share) error {
	m.rows = append(m.rows, *s)
	return m.err
}

func (m *memShares) SetPermission(_ context.Context, id string, p portaldomain.SharePermission) error {
	for i := range m.rows {
		if m.rows[i].ID == id {
			m.rows[i].Permission = p
		}
	}
	return m.err
}

func (m *memShares) GetUserAssetPermissionViaCollection(_ context.Context, _, userID, _ string) (portaldomain.SharePermission, error) {
	if userID == m.edits {
		return editor, nil
	}
	return "", errors.New("none")
}

func (m *memShares) GetUserCollectionPermission(context.Context, string, string, string) (portaldomain.SharePermission, error) {
	if m.collPerm != "" {
		return m.collPerm, nil
	}
	return "", errors.New("none")
}

func (m *memShares) CollectionsGrantingAsset(context.Context, string, string, string) ([]string, error) {
	return m.colls, m.collErr
}

type memAssets struct{ portaldomain.AssetStore }

func (memAssets) Get(_ context.Context, id string) (*portaldomain.Asset, error) {
	if id != "a1" {
		return nil, errors.New("none")
	}
	return &portaldomain.Asset{ID: "a1", OwnerID: "u-dana", OwnerEmail: "dana@example.com"}, nil
}

type memCollections struct{ portaldomain.CollectionStore }

func (memCollections) Get(_ context.Context, id string) (*portaldomain.Collection, error) {
	return &portaldomain.Collection{ID: id, Name: "Board pack", OwnerID: "u-dana"}, nil
}

type noCollections struct{ portaldomain.CollectionStore }

func (noCollections) Get(context.Context, string) (*portaldomain.Collection, error) {
	return nil, errors.New("none")
}

type settings struct {
	on  bool
	err error
}

func (s *settings) EditorsShare(context.Context, string) (bool, error) { return s.on, s.err }

func (s *settings) SetEditorsShare(_ context.Context, _ string, on bool, _ string) error {
	s.on = on
	return s.err
}

const (
	editor = portaldomain.PermissionEditor
	viewer = portaldomain.PermissionViewer
)

var (
	dana = &access.User{UserID: "u-dana", Email: "dana@example.com"}
	evan = &access.User{UserID: "u-evan", Email: "evan@example.com"}
	pat  = &access.User{UserID: "u-pat", Email: "pat@example.com"}
)

func build(rows ...portaldomain.Share) (*Service, *memShares, *settings) {
	m, set := &memShares{rows: rows, edits: evan.UserID}, &settings{on: true}
	return New(Config{
		Shares: m, Assets: memAssets{}, Collections: memCollections{}, Settings: set,
		Access: access.New(access.Config{AdminRoles: []string{"admin"}, Shares: m, Assets: memAssets{}}),
	}), m, set
}

func to(id, email string, perm portaldomain.SharePermission) portaldomain.Share {
	return portaldomain.Share{ID: id, AssetID: "a1", SharedWithEmail: email, Permission: perm, AccessMode: portaldomain.AccessModeRestricted, Token: "tk-" + id}
}

func TestGrant(t *testing.T) {
	ctx := context.Background()
	m := &memShares{rows: []portaldomain.Share{to("1", "Lee@example.com", viewer), to("2", "lee@example.com", editor)}}
	s := to("3", "lee@example.com", viewer)
	r, err := Grant(ctx, m, &s, true)
	require.NoError(t, err)
	assert.Equal(t, Result{Outcome: Changed, Was: editor}, r)
	assert.Equal(t, "1", s.ID, "the share that stands")
	assert.Equal(t, viewer, m.rows[1].Permission, "duplicates change together")
	assert.Len(t, m.rows, 2)

	revoked := to("4", "ann@example.com", viewer)
	revoked.Revoked = true
	m.rows = append(m.rows, revoked)
	s = to("5", "ann@example.com", viewer)
	r, err = Grant(ctx, m, &s, true)
	require.NoError(t, err)
	assert.Equal(t, Created, r.Outcome)

	for range 2 {
		p := portaldomain.Share{ID: "p", AssetID: "a1", SharedWithPersona: "finance", Permission: viewer}
		r, err = Grant(ctx, &memShares{rows: []portaldomain.Share{{ID: "f", SharedWithPersona: "finance", Permission: viewer}}}, &p, true)
		require.NoError(t, err)
		assert.Equal(t, Unchanged, r.Outcome)
	}

	m.err = errors.New("down")
	_, err = Grant(ctx, m, &s, true)
	require.Error(t, err)
	require.Error(t, SetPermission(ctx, m, &s, editor))
}

// A share somebody got by signing in on a link ends with the link, so naming
// them makes one of their own beside it, and a lowered permission lowers both.
func TestGrantBesideALinksShare(t *testing.T) {
	ctx := context.Background()
	ofLink := func(perm portaldomain.SharePermission) portaldomain.Share {
		s := to("l", "lee@example.com", perm)
		s.Origin = portaldomain.OriginPublicLinkLogin
		return s
	}
	for _, tc := range []struct {
		held, ask portaldomain.SharePermission
		stated    bool
		own, link portaldomain.SharePermission
	}{
		{viewer, editor, true, editor, viewer},
		{viewer, viewer, true, viewer, viewer},
		{editor, viewer, true, viewer, viewer},
		{editor, viewer, false, editor, editor},
	} {
		m := &memShares{rows: []portaldomain.Share{ofLink(tc.held)}}
		s := to("n", "lee@example.com", tc.ask)
		r, err := Grant(ctx, m, &s, tc.stated)
		require.NoError(t, err)
		assert.Equal(t, Result{Outcome: Created}, r, "%+v", tc)
		require.Len(t, m.rows, 2, "%+v", tc)
		assert.Equal(t, "n", s.ID)
		assert.Equal(t, []portaldomain.SharePermission{tc.link, tc.own}, []portaldomain.SharePermission{m.rows[0].Permission, m.rows[1].Permission}, "%+v", tc)

		again := to("n2", "lee@example.com", tc.own)
		r, err = Grant(ctx, m, &again, true)
		require.NoError(t, err)
		assert.Equal(t, Unchanged, r.Outcome, "%+v", tc)
		assert.Equal(t, "n", again.ID, "the share they were given stands")
	}

	svc, m, _ := build(ofLink(viewer))
	s := to("e", "lee@example.com", viewer)
	r, err := svc.Grant(ctx, RoleEditor, &s, true)
	require.NoError(t, err)
	assert.Equal(t, Created, r.Outcome)
	assert.Len(t, m.rows, 2)

	m = &memShares{rows: []portaldomain.Share{ofLink(viewer)}}
	s = m.rows[0]
	require.NoError(t, SetPermission(ctx, m, &s, editor))
	require.Len(t, m.rows, 2)
	assert.Equal(t, m.rows[1], s, "what they may do is chosen for them, not for the link")
	assert.Equal(t, editor, s.Permission)
	assert.NotEqual(t, portaldomain.OriginPublicLinkLogin, s.Origin)
	m.err = errors.New("down")
	s = ofLink(viewer)
	require.Error(t, SetPermission(ctx, m, &s, editor))
	s.SharedWithEmail = "nobody"
	require.Error(t, SetPermission(ctx, m, &s, editor))
}

// Letting somebody edit by the share they were given leaves the one from a link
// a viewer's, so taking theirs away ends the editing; letting them only view
// lowers both.
func TestSetPermissionBesideALinksShare(t *testing.T) {
	link, own := to("l", "lee@example.com", viewer), to("n", "lee@example.com", viewer)
	link.Origin = portaldomain.OriginPublicLinkLogin
	m := &memShares{rows: []portaldomain.Share{link, own}}
	require.NoError(t, SetPermission(context.Background(), m, &m.rows[1], editor))
	assert.Equal(t, []portaldomain.SharePermission{viewer, editor}, []portaldomain.SharePermission{m.rows[0].Permission, m.rows[1].Permission})

	m.rows[0].Permission = editor
	require.NoError(t, SetPermission(context.Background(), m, &m.rows[1], viewer))
	assert.Equal(t, []portaldomain.SharePermission{viewer, viewer}, []portaldomain.SharePermission{m.rows[0].Permission, m.rows[1].Permission})
}

func TestSetPermissionChangesDuplicates(t *testing.T) {
	for _, target := range []portaldomain.Share{{AssetID: "a1"}, {CollectionID: "c1"}, {PromptID: "p1"}} {
		m := &memShares{}
		for _, id := range []string{"1", "2"} {
			s := to(id, "lee@example.com", editor)
			s.AssetID, s.CollectionID, s.PromptID = target.AssetID, target.CollectionID, target.PromptID
			m.rows = append(m.rows, s)
		}
		require.NoError(t, SetPermission(context.Background(), m, &m.rows[0], viewer))
		assert.Equal(t, viewer, m.rows[0].Permission)
		assert.Equal(t, viewer, m.rows[1].Permission)
	}
}

func TestRole(t *testing.T) {
	svc, _, set := build()
	ctx := context.Background()
	asset, _ := memAssets{}.Get(ctx, "a1")
	assert.Equal(t, RoleOwner, svc.Role(ctx, asset, dana))
	assert.Equal(t, RoleOwner, svc.Role(ctx, asset, &access.User{UserID: "x", Roles: []string{"admin"}}))
	assert.Equal(t, RoleEditor, svc.Role(ctx, asset, evan))
	assert.Equal(t, RoleNone, svc.Role(ctx, asset, pat))
	assert.Equal(t, RoleNone, svc.Role(ctx, asset, nil))
	set.on = false
	assert.Equal(t, RoleNone, svc.Role(ctx, asset, evan))
	set.on, set.err = true, errors.New("down")
	assert.Equal(t, RoleNone, svc.Role(ctx, asset, evan), "a setting that cannot be read")
	gone := *asset
	at := time.Now()
	gone.DeletedAt = &at
	assert.Equal(t, RoleNone, svc.Role(ctx, &gone, dana))
}

// An editor adds someone who can view, and changes nothing anyone holds.
func TestEditorGrant(t *testing.T) {
	ctx := context.Background()
	soon := time.Now().Add(time.Hour)
	public := to("pub", "lee@example.com", editor)
	public.AccessMode, public.ExpiresAt = portaldomain.AccessModePublic, &soon
	svc, m, _ := build(public)

	s := to("new", "lee@example.com", viewer)
	s.CreatedBy = evan.Email
	r, err := svc.Grant(ctx, RoleEditor, &s, true)
	require.NoError(t, err)
	assert.Equal(t, Unchanged, r.Outcome)
	assert.Len(t, m.rows, 1, "an editor's share was made from a link with an end")
	assert.Empty(t, s.Token)

	link := portaldomain.Share{AssetID: "a1", Permission: viewer, AccessMode: portaldomain.AccessModeAuthenticated}
	self := to("self", evan.Email, viewer)
	self.CreatedBy = evan.Email
	open := to("open", "x@example.com", viewer)
	open.AccessMode = portaldomain.AccessModePublic
	edit := to("edit", "x@example.com", editor)
	for _, bad := range []portaldomain.Share{link, self, open, edit} {
		_, err := svc.Grant(ctx, RoleEditor, &bad, true)
		require.ErrorIs(t, err, ErrEditorGrant)
	}
	_, err = svc.Grant(ctx, RoleNone, &s, true)
	require.Error(t, err)

	added := to("ann", "ann@example.com", viewer)
	added.CreatedBy = evan.Email
	_, err = svc.Grant(ctx, RoleEditor, &added, true)
	require.NoError(t, err)
	asset, _ := memAssets{}.Get(ctx, "a1")
	assert.True(t, svc.MayRevoke(ctx, asset, added, evan))
	assert.True(t, svc.MayRevoke(ctx, asset, public, dana))
	assert.False(t, svc.MayRevoke(ctx, asset, public, evan))
	assert.False(t, svc.MayRevoke(ctx, asset, added, pat))
	added.Permission = editor
	assert.False(t, svc.MayRevoke(ctx, asset, added, evan), "the owner has since let them edit")
	byOwner := to("o", "o@example.com", viewer)
	byOwner.CreatedBy = evan.Email
	assert.False(t, svc.MayRevoke(ctx, asset, byOwner, evan), "made when they owned it")
}

func TestAfter(t *testing.T) {
	ctx := context.Background()
	gone := to("gone", "lee@example.com", viewer)
	gone.Revoked = true

	svc, m, _ := build(gone)
	r := svc.After(ctx, gone, dana)
	assert.Empty(t, r.StillOpens)
	assert.Equal(t, "They no longer have access.", r.Sentence())

	m.rows = append(m.rows, portaldomain.Share{ID: "g0", SharedWithPersona: "analyst"})
	assert.True(t, svc.After(ctx, gone, dana).Unchecked, "nothing says whether they are in the group")
	m.rows = m.rows[:1]
	m.rows = append(m.rows, to("dup", "LEE@example.com", viewer), portaldomain.Share{ID: "g", SharedWithPersona: "analyst"},
		portaldomain.Share{ID: "o", SharedWithPersona: "other"}, portaldomain.Share{ID: "l"})
	svc.cfg.Person = func(context.Context, string, string) (*access.User, string) {
		return &access.User{UserID: "u-lee", Email: "lee@example.com"}, "analyst"
	}
	m.colls = []string{"c1"}
	assert.Equal(t, []string{
		"it is also shared with them separately", "the analyst group has access", "it is available to anyone with the link",
		`the collection "Board pack" is shared with them`,
	}, svc.After(ctx, gone, dana).StillOpens)

	m.rows = nil
	r = svc.After(ctx, gone, pat)
	assert.Equal(t, "They still have access: it is in a collection shared with them.", r.Sentence(), "a collection the caller cannot open is not named")

	m.colls = nil
	svc.cfg.Person = func(context.Context, string, string) (*access.User, string) { return dana, "" }
	assert.Equal(t, []string{"they are the owner"}, svc.After(ctx, gone, dana).StillOpens)
	svc.cfg.Person = func(context.Context, string, string) (*access.User, string) { return evan, "" }
	assert.Equal(t, []string{"they have access in another way"}, svc.After(ctx, gone, dana).StillOpens)

	m.collErr = errors.New("down")
	assert.True(t, svc.After(ctx, gone, dana).Unchecked)
	m.err = errors.New("down")
	r = svc.After(ctx, gone, dana)
	assert.Contains(t, r.Sentence(), "could not be checked")
}

// A collection's revoke answers what still opens the collection (#3187).
func TestAfterCollection(t *testing.T) {
	ctx := context.Background()
	in := func(s portaldomain.Share) portaldomain.Share { s.CollectionID, s.AssetID = "c1", ""; return s }
	gone := in(to("gone", "lee@example.com", viewer))
	svc, m, _ := build(gone, in(portaldomain.Share{ID: "g", SharedWithPersona: "analyst"}), in(portaldomain.Share{ID: "l"}))
	lee := &access.User{UserID: "u-lee", Email: "lee@example.com"}
	who, persona := lee, "analyst"
	svc.cfg.Person = func(context.Context, string, string) (*access.User, string) { return who, persona }
	assert.Equal(t, []string{"the analyst group has access", "it is available to anyone with the link"}, svc.After(ctx, gone, dana).StillOpens)

	m.rows = nil
	assert.Equal(t, "They no longer have access.", svc.After(ctx, gone, dana).Sentence())
	who = dana
	assert.Equal(t, []string{"they are the owner"}, svc.After(ctx, gone, dana).StillOpens)
	who, m.collPerm = lee, viewer
	assert.Equal(t, []string{"they have access in another way"}, svc.After(ctx, gone, dana).StillOpens)
	svc.cfg.Collections = noCollections{}
	assert.True(t, svc.After(ctx, gone, dana).Unchecked)
	m.err = errors.New("down")
	assert.True(t, svc.After(ctx, gone, dana).Unchecked)
}

func TestSharesOf(t *testing.T) {
	dead := to("4", "lee@example.com", viewer)
	dead.Revoked = true
	all := []portaldomain.Share{
		to("1", "Lee@example.com", viewer), to("2", "lee@example.com", editor), to("3", "sam@example.com", viewer),
		{ID: "p", SharedWithPersona: "finance"},
		{ID: "link"},
		dead,
	}
	ids := func(whose portaldomain.Share) string {
		theirs := SharesOf(all, whose)
		out := make([]string, 0, len(theirs))
		for _, s := range theirs {
			out = append(out, s.ID)
		}
		return strings.Join(out, " ")
	}
	assert.Equal(t, "1 2", ids(portaldomain.Share{SharedWithEmail: "lee@example.com"}))
	assert.Equal(t, "p", ids(portaldomain.Share{SharedWithPersona: "finance"}))
	assert.Empty(t, ids(portaldomain.Share{}), "a link is nobody's")
}

func TestRoutes(t *testing.T) {
	mineAdded := to("added", "ann@example.com", viewer)
	mineAdded.CreatedBy, mineAdded.Origin = evan.Email, portaldomain.OriginEditor
	svc, m, set := build(to("lee", "lee@example.com", viewer), mineAdded, portaldomain.Share{ID: "link", Token: "tk-link"})
	mux := http.NewServeMux()
	svc.Register(mux)
	call := func(u *access.User, method, path, body string) (int, string) {
		req := httptest.NewRequestWithContext(context.Background(), method, "/api/v1/portal/assets/"+path, strings.NewReader(body))
		if u != nil {
			req = req.WithContext(access.ContextWithUser(req.Context(), u))
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	for _, c := range []struct {
		who                *access.User
		method, path, body string
		status             int
		has                string
	}{
		{nil, "GET", "a1/shares", "", 401, ""},
		{dana, "GET", "nope/shares", "", 404, ""},
		{pat, "GET", "a1/shares", "", 403, ""},
		{dana, "GET", "a1/shares", "", 200, "tk-link"},
		{evan, "GET", "a1/shares", "", 200, `"mine":true`},
		{pat, "GET", "a1/sharing", "", 404, ""},
		{evan, "GET", "a1/sharing", "", 200, `"role":"editor"`},
		{evan, "PUT", "a1/sharing", `{"editors_share":true}`, 403, ""},
		{dana, "PUT", "a1/sharing", `{}`, 400, ""},
		{dana, "PUT", "a1/sharing", `{"editors_share":false}`, 200, `"editors_share":false`},
		{evan, "GET", "a1/sharing", "", 200, `"role":"none"`},
		{evan, "GET", "a1/shares", "", 403, ""},
	} {
		status, body := call(c.who, c.method, c.path, c.body)
		assert.Equal(t, c.status, status, "%s %s: %s", c.method, c.path, body)
		assert.Contains(t, body, c.has)
		if c.who == evan {
			assert.NotContains(t, body, "tk-")
		}
	}
	set.err, m.err = errors.New("down"), errors.New("down")
	status, _ := call(dana, "PUT", "a1/sharing", `{"editors_share":true}`)
	assert.Equal(t, 500, status)
	status, _ = call(dana, "GET", "a1/shares", "")
	assert.Equal(t, 500, status)
}

func TestPostgresSettings(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ctx, p := context.Background(), PostgresSettings{DB: db}

	mock.ExpectQuery("SELECT editors_share").WillReturnRows(sqlmock.NewRows([]string{"editors_share"}))
	on, err := p.EditorsShare(ctx, "a1")
	require.NoError(t, err)
	assert.True(t, on, "on until the owner turns it off")
	mock.ExpectQuery("SELECT editors_share").WillReturnRows(sqlmock.NewRows([]string{"editors_share"}).AddRow(false))
	on, err = p.EditorsShare(ctx, "a1")
	require.NoError(t, err)
	assert.False(t, on)
	mock.ExpectQuery("SELECT editors_share").WillReturnError(errors.New("down"))
	_, err = p.EditorsShare(ctx, "a1")
	require.Error(t, err)
	mock.ExpectExec("INSERT INTO portal_asset_sharing").WithArgs("a1", false, "d").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, p.SetEditorsShare(ctx, "a1", false, "d"))
	mock.ExpectExec("INSERT INTO").WillReturnError(errors.New("down"))
	require.Error(t, p.SetEditorsShare(ctx, "a1", false, "d"))
}
