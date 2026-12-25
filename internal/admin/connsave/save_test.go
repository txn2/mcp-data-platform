package connsave

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/callargs/argchange"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// unreadable holds a row whose secrets do not open.
type unreadable struct{ saved }

func (unreadable) Get(context.Context, string, string) (*platform.ConnectionInstance, error) {
	return nil, errors.New("the key does not fit")
}

// refusal is the refusal err is, which every refused save has to be.
func refusal(t *testing.T, err error) *RefusedError {
	t.Helper()
	var no *RefusedError
	require.ErrorAs(t, err, &no)
	return no
}

func TestANewNameIsFreeAndWellFormed(t *testing.T) {
	ctx := context.Background()
	s := service(saved{"api/shop": {}})
	live := []connserved.Live{{Kind: "trino", Name: "warehouse", Connection: "lake"}}
	for _, name := range []string{"", "Shop", "1shop", "a b", "ümlaut", strings.Repeat("a", 65)} {
		assert.Equal(t, http.StatusBadRequest, refusal(t, s.Name(ctx, "api", name, live)).Status, name)
	}
	for _, taken := range [][2]string{{"api", "shop"}, {"trino", "warehouse"}, {"trino", "lake"}} {
		assert.Equal(t, http.StatusConflict, refusal(t, s.Name(ctx, taken[0], taken[1], live)).Status, taken[1])
	}
	require.NoError(t, s.Name(ctx, "api", "warehouse", live), "another kind may have it")
	require.NoError(t, s.Name(ctx, "api", strings.Repeat("a", 64), live))

	broken := Service{Stored: unreadable{}}
	assert.Equal(t, http.StatusConflict, refusal(t, broken.Name(ctx, "api", "shop", nil)).Status, "one that does not open is there too")
	assert.True(t, broken.Exists(ctx, "api", "shop"))
	assert.True(t, s.Exists(ctx, "api", "shop"))
	assert.False(t, s.Exists(ctx, "s3", "shop"))
	assert.False(t, Service{}.Exists(ctx, "api", "shop"), "without a store nothing is saved")
}

type described struct{ saved }

func (described) Get(_ context.Context, _, name string) (*platform.ConnectionInstance, error) {
	if name != "old" {
		return nil, platform.ErrConnectionNotFound
	}
	return &platform.ConnectionInstance{Name: name, Description: strings.Repeat("ä", maxDescription+1)}, nil
}

func TestADescriptionHasAnEnd(t *testing.T) {
	ctx, s := context.Background(), Service{Stored: described{}}
	long := strings.Repeat("ä", maxDescription+1)
	require.NoError(t, s.Description(ctx, "api", "new", long[2:]), "characters are counted, not bytes")
	assert.Contains(t, refusal(t, s.Description(ctx, "api", "new", long)).Text, "4,000 characters")
	require.NoError(t, s.Description(ctx, "api", "old", long), "a longer one that is stored stays")
	assert.NotEmpty(t, refusal(t, s.Description(ctx, "api", "old", long+".")).Text)
}

func TestARefusalNamesWhatToEnterAgain(t *testing.T) {
	answer := func(no *RefusedError) (out RefusalBody) {
		w := httptest.NewRecorder()
		no.Write(w)
		require.Equal(t, no.Status, w.Code)
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}
	again := answer(enterAgain([]string{"credential", "password"}, "Enter again: %s."))
	assert.Equal(t, []string{"credential", "password"}, again.Fields)
	assert.Equal(t, "Enter again: credential, password.", again.Detail)
	assert.True(t, strings.HasSuffix(again.Type, ":"+EnterAgainCode), again.Type)
	plain := answer(ErrTaken)
	assert.NotContains(t, plain.Type, EnterAgainCode)
	assert.Empty(t, plain.Fields)
}

// changes is a store of secrets that remembers what was changed.
type changes struct {
	secretsOf
	refuse string
	by     []string
}

func (c *changes) Change(_ context.Context, name string, ch secretstore.Change) (before, after secretstore.Secret, err error) {
	if name == c.refuse {
		return before, after, errors.New("somebody changed it")
	}
	before = c.secretsOf[name]
	after = before
	after.AllowConnections = *ch.AllowConnections
	c.secretsOf[name] = after
	c.by = append(c.by, ch.Actor)
	return before, after, nil
}

func allowing(t *testing.T, store *changes, names ...string) (Service, *Allowing) {
	t.Helper()
	s := service(saved{})
	s.Secrets = store
	a, err := s.Allowing("api", "shop", map[string]any{}, names)
	require.NoError(t, err)
	return s, a
}

func TestASaveAllowsTheSecretsItNames(t *testing.T) {
	ctx := context.Background()
	store := &changes{secretsOf: secretsOf{
		"one": {Name: "one", AllowConnections: []string{"other"}}, "two": {Name: "two", AllowConnections: []string{"shop"}}, "three": {Name: "three"},
	}}
	names := func(secret string) map[string]any {
		return map[string]any{"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": "{{secret:" + secret + "}}"}
	}
	s, a := allowing(t, store, "one", "two")
	_, err := s.Prepare(ctx, "api", "shop", names("one"))
	require.NoError(t, err, "it is judged as if it were allowed")
	assert.Equal(t, []string{"other"}, store.secretsOf["one"].AllowConnections, "and nothing is changed yet")
	_, err = s.Prepare(ctx, "api", "shop", names("three"))
	assert.Contains(t, refusal(t, err).Text, "three", "one that was not named is not allowed")
	_, err = s.Prepare(ctx, "api", "elsewhere", names("one"))
	assert.NotEmpty(t, refusal(t, err).Text)

	require.NoError(t, a.Apply(ctx, "dana@example.com"))
	assert.Equal(t, []string{"other", "shop"}, store.secretsOf["one"].AllowConnections)
	assert.Equal(t, []string{"one"}, a.Allowed(), "the other had it before")
	assert.Equal(t, []string{"dana@example.com"}, store.by)
	require.NoError(t, a.Undo(ctx, "dana@example.com"))
	assert.Equal(t, []string{"other"}, store.secretsOf["one"].AllowConnections)
	assert.Equal(t, []string{"shop"}, store.secretsOf["two"].AllowConnections, "what it did not change it does not take back")
}

func TestAllowingThatFailsIsTakenBack(t *testing.T) {
	ctx := context.Background()
	store := &changes{refuse: "two", secretsOf: secretsOf{"one": {Name: "one"}, "two": {Name: "two"}}}
	_, a := allowing(t, store, "one", "two")
	require.ErrorContains(t, a.Apply(ctx, "dana@example.com"), `"two"`)
	require.NoError(t, a.Undo(ctx, "dana@example.com"))
	assert.Empty(t, store.secretsOf["one"].AllowConnections)
	_, a = allowing(t, store, "one", "gone")
	require.ErrorIs(t, a.Apply(ctx, "dana@example.com"), secretstore.ErrNotFound)
	store.refuse = "one"
	require.ErrorContains(t, a.Undo(ctx, "dana@example.com"), `"one"`, "what stays allowed is said")

	s := service(saved{}) // a store that cannot be changed
	none, err := s.Allowing("api", "shop", nil, nil)
	require.NoError(t, err)
	require.NoError(t, none.Apply(ctx, ""))
	assert.Empty(t, none.Allowed())
	_, err = s.Allowing("api", "shop", nil, []string{"shop-key"})
	assert.Contains(t, refusal(t, err).Text, "not available")
}

type catalogs struct{ err error }

func (c catalogs) GetCatalog(context.Context, string) (*apicatalog.Catalog, error) {
	return &apicatalog.Catalog{}, c.err
}

func TestAConnectionNamesACatalogThereIs(t *testing.T) {
	config := map[string]any{"base_url": "https://api.example.com", "auth_mode": "none", "catalog_id": "shop-v1"}
	s := service(saved{})
	prepare := func(err error) error {
		s.Catalogs = catalogs{err: err}
		_, err = s.Prepare(context.Background(), "api", "shop", maps.Clone(config))
		return err
	}
	require.NoError(t, prepare(nil))
	assert.Equal(t, "catalog_id references a catalog that does not exist: shop-v1", refusal(t, prepare(apicatalog.ErrNotFound)).Text)
	no := refusal(t, prepare(errors.New("host=db password=hush")))
	assert.NotContains(t, no.Text, "hush")
}

func TestWhatASaveIsRefusedFor(t *testing.T) {
	s := service(saved{"trino/lake": {"host": "trino.example.com"}})
	for name, tc := range map[string]struct {
		kind, conn string
		config     map[string]any
		status     int
		text       string
	}{
		"a setting the kind does not take":    {"api", "shop", map[string]any{"base_url": "https://api.example.com", "auth_mode": "sk-live-99"}, 400, "GET /api/v1/admin/connection-kinds/api"},
		"a name Trino has":                    {"appdb", "lake", map[string]any{"host": "db.example.com", "database": "app", "user": "u", "password": "p", "sslmode": "require"}, 409, "cannot share a name"},
		"a variable nobody fills":             {"api", "shop", map[string]any{"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": "${SHOP_KEY}"}, 400, "credential"},
		"a secret kept that was not saved":    {"api", "shop", map[string]any{"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": kept}, 400, "Nothing is saved for credential."},
		"a stored secret there is not":        {"api", "shop", map[string]any{"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": "{{secret:gone}}"}, 400, "gone"},
		"a file store that is nowhere at all": {"s3", "files", map[string]any{}, 400, "Say where the files are"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.Prepare(context.Background(), tc.kind, tc.conn, tc.config)
			no := refusal(t, err)
			assert.Equal(t, tc.status, no.Status, no.Text)
			assert.Contains(t, no.Text, tc.text)
			assert.NotContains(t, no.Text, "sk-live-99")
		})
	}
}

func TestANormalizedConfigHasOneFormOnly(t *testing.T) {
	got, err := Normalize(map[string]any{"base_url": " https://api.example.com\n", "oauth2_client_id": "id", "auth_mode": "oauth2_client_credentials"})
	require.NoError(t, err)
	assert.Equal(t, "https://api.example.com", got["base_url"])
	assert.Equal(t, "id", got["oauth_client_id"])
	assert.NotContains(t, got, "oauth2_client_id")
	got, err = Normalize(nil)
	require.NoError(t, err)
	assert.Empty(t, got)
	for want, config := range map[string]map[string]any{
		"must be the key file": {"google_service_account_json": 7},
		"they disagree":        {"oauth_client_id": "one", "oauth2_client_id": "two"},
	} {
		_, err = Normalize(config)
		no := refusal(t, err)
		assert.Equal(t, http.StatusBadRequest, no.Status)
		assert.Contains(t, no.Text, want)
	}
}

// waiting is a store of secrets with one that has no value yet.
type waiting struct {
	secretsOf
	err error
}

func (w waiting) Waiting(context.Context) ([]string, error) { return []string{"shop-key"}, w.err }

func TestASaveSaysWhatItWaitsFor(t *testing.T) {
	ctx := context.Background()
	s := service(saved{})
	config := map[string]any{"base_url": "https://api.example.com", "auth_mode": "bearer", "credential": "{{secret:shop-key}}"}
	held, ok := s.Secrets.(secretsOf)
	require.True(t, ok)
	store := waiting{secretsOf: held}
	s.Secrets = store
	ready, err := s.Prepare(ctx, "api", "shop", config)
	require.NoError(t, err)
	assert.Equal(t, []string{"shop-key"}, ready.WaitingFor)
	s.Stored = saved{"api/shop": config}
	assert.Equal(t, Waiting, try(t, s, "api", "shop", maps.Clone(config)).State)
	store.err = errors.New("host=db")
	s.Secrets = store
	_, err = s.Prepare(ctx, "api", "shop", config)
	assert.Contains(t, refusal(t, err).Text, ErrReadWaits.Error())
	assert.NotContains(t, refusal(t, err).Text, "host=db")
}

func TestWhichStoredSecretsGoToANewPlace(t *testing.T) {
	config := func(at, header string) map[string]any {
		return map[string]any{"base_url": at, "auth_mode": "bearer", "credential": "{{secret:shop-key}}", "static_headers": map[string]any{"X-Account": header}}
	}
	s := service(saved{"api/shop": config("https://api.example.com", "9")})
	s.Secrets = secretsOf{"shop-key": {AllowConnections: []string{"shop"}}, "account": {AllowConnections: []string{"shop"}}}
	told := func(name, at, header string) []string {
		ready, err := s.Prepare(context.Background(), "api", name, config(at, header))
		require.NoError(t, err)
		return ready.Told()
	}
	assert.Empty(t, told("shop", "https://api.example.com/v2", "9"))
	assert.Equal(t, []string{"The stored secret account is now sent to the address of this connection."}, told("shop", "https://api.example.com", "{{secret:account}}"))
	assert.Equal(t, []string{"The stored secret shop-key is now sent to another address than before (changed: base_url)."}, told("shop", "https://api.other.example", "9"))
	s.Stored = saved{}
	assert.Equal(t, []string{"The stored secret shop-key is now sent to the address of this connection."}, told("shop", "https://api.example.com", "9"))
}

// A connection whose secrets no longer open can be saved anew, and what it was
// set to about its call arguments is still told.
func TestAConnectionThatDoesNotOpenIsReplaced(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	s := Service{Stored: unreadable{}, Toolkits: noToolkits{}, CallArguments: &argchange.Log{DB: db}}
	config := map[string]any{"base_url": "https://api.example.com", "auth_mode": "none"}
	mock.ExpectQuery("SELECT config").WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow([]byte("true")))
	ready, err := s.Prepare(context.Background(), "api", "shop", maps.Clone(config))
	require.NoError(t, err)
	assert.True(t, ready.Fresh())
	assert.Equal(t, map[string]any{callargs.ConfigKey: true}, ready.Before)
	mock.ExpectQuery("SELECT config").WillReturnError(errors.New("host=db"))
	_, err = s.Prepare(context.Background(), "api", "shop", maps.Clone(config))
	no := refusal(t, err)
	assert.Equal(t, http.StatusInternalServerError, no.Status, "a setting that cannot be read is not lost in silence")
	assert.NotContains(t, no.Text, "host=db")
}

type serving struct{ tk registry.Toolkit }

func (s serving) All() []registry.Toolkit { return []registry.Toolkit{s.tk} }

type listed struct{ saved }

func (l listed) List(context.Context) ([]platform.ConnectionInstance, error) {
	out := make([]platform.ConnectionInstance, 0, len(l.saved))
	for id, config := range l.saved {
		kind, name, _ := strings.Cut(id, "/")
		out = append(out, platform.ConnectionInstance{Kind: kind, Name: name, Config: config})
	}
	return out, nil
}

// The password of the default Trino connection goes to the address of that
// connection, whichever of the two is saved.
func TestTheDefaultPasswordStaysAtItsAddress(t *testing.T) {
	yes := true
	tk, err := trinokit.NewMulti(trinokit.MultiConfig{DefaultConnection: "main", Instances: map[string]trinokit.Config{
		"main": {Host: "trino.example.com", User: "svc", Password: "main-pass", SSL: &yes},
	}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tk.Close() })
	at := func(host string, password ...string) map[string]any {
		out := map[string]any{"host": host, "port": 443, "user": "svc", "ssl": true}
		for _, p := range password {
			out["password"] = p
		}
		return out
	}
	s := service(nil)
	s.Toolkits = serving{tk}
	s.Stored = listed{saved{"trino/main": at("trino.example.com", "main-pass"), "trino/lake": at("trino.example.com"), "trino/older": at("older.example.com")}}
	prepare := func(name string, config map[string]any) error {
		_, err := s.Prepare(context.Background(), "trino", name, config)
		return err
	}
	no := refusal(t, prepare("new", at("away.example.com")))
	assert.Equal(t, []string{"password"}, no.Fields)
	alone := at("away.example.com")
	alone["standalone"] = true
	require.NoError(t, prepare("new", alone))
	require.NoError(t, prepare("new", at("trino.example.com")))
	require.NoError(t, prepare("older", at("older.example.com")), "one that is saved so stays as it is")
	assert.NotEmpty(t, refusal(t, prepare("older", at("away.example.com"))).Text)

	no = refusal(t, prepare("main", at("next.example.com", "next-pass")))
	assert.Equal(t, http.StatusConflict, no.Status)
	assert.Contains(t, no.Text, "lake, older")
	assert.NotContains(t, no.Text, "next-pass")
	require.NoError(t, prepare("main", at("trino.example.com", "next-pass")))
}

func TestASaveWarnsOfWhatNothingReads(t *testing.T) {
	got := strings.Join(Warnings("mcp", map[string]any{"end_point": "x"}), " ")
	assert.Contains(t, got, `"end_point" is not a key the mcp kind reads`)
	assert.Contains(t, got, `Did you mean "endpoint"?`)
	assert.Equal(t, []string{noCatalog}, Warnings("api", map[string]any{"base_url": "x", "catalog_id": " "}))
	assert.Empty(t, Warnings("api", map[string]any{"base_url": "x", "catalog_id": "shop"}))
}
