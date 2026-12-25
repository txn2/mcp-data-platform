//go:build integration

package apicatalogs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/catalogapi"
	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const (
	alex = "alex@example.com"
	sam  = "sam@example.com"
)

const shopV1 = `openapi: 3.0.3
info: {title: Shop API, version: "3.1", description: Orders and returns.}
servers: [{url: "https://api.shop.example/v2"}]
paths:
  /orders:
    get: {operationId: ordersList, summary: List orders, responses: {"200": {description: ok}}}
  /returns/old:
    post: {operationId: returnsCreateOld, summary: Return an order, responses: {"200": {description: ok}}}
`

const shopV2 = `openapi: 3.0.3
info: {title: Shop API, version: "3.2", description: Orders and returns.}
servers: [{url: "https://api.shop.example/v2"}]
paths:
  /orders:
    get: {operationId: ordersList, summary: List orders, parameters: [{name: day, in: query, schema: {type: string}}], responses: {"200": {description: ok}}}
  /returns:
    post: {operationId: returnsCreate, summary: Return an order, responses: {"200": {description: ok}}}
`

const crmSDL = `type Query { customer(id: ID!): Customer }
type Mutation { rename(id: ID!, name: String!): Customer }
type Customer { id: ID! name: String }`

type world struct {
	*Service
	db    *sql.DB
	dsn   string
	users map[string][]apicatalog.UsingConnection
	web   map[string]string
	saved []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	w := &world{db: db, dsn: dsn, users: map[string][]apicatalog.UsingConnection{}, web: map[string]string{}}
	writer := catalogapi.Config{Catalogs: apicatalog.NewPostgresStore(db)}
	w.Service = &Service{
		DB: db, Steps: undo.New(db), Prepare: catalogapi.PrepareSpec, Write: writer.WriteSpec,
		Connections: func(context.Context) (map[string][]apicatalog.UsingConnection, error) { return w.users, nil },
		Saved:       func(_ context.Context, catalog string, _ ...string) { w.saved = append(w.saved, catalog) },
		Fetch: func(_ context.Context, url string, _ apicatalog.FetchOptions) (*apicatalog.FetchResult, error) {
			text, ok := w.web[url]
			if !ok {
				return nil, errors.New("connection refused by 10.0.0.7")
			}
			return &apicatalog.FetchResult{Content: text, ETag: "e", FetchedAt: time.Now()}, nil
		},
	}
	w.Steps.Register(ReplacedKind, undo.SignedIn(), undo.TheirOwn, w.PutBack)
	return w
}

func (w *world) detail(t *testing.T, id string) Detail {
	t.Helper()
	d, err := w.Detail(context.Background(), id, w.asked(t, ""))
	require.NoError(t, err)
	return d
}

func (w *world) asked(t *testing.T, query string) listquery.Request {
	t.Helper()
	req, err := listquery.Read(httptest.NewRequest("GET", "/x?"+query, nil), w.Fields())
	require.NoError(t, err)
	return req
}

func refusal(t *testing.T, err error) *RefusedError {
	t.Helper()
	var no *RefusedError
	require.ErrorAs(t, err, &no)
	return no
}

func (w *world) add(t *testing.T, name, version, text string) string {
	t.Helper()
	in := New{Name: name, Version: version}
	if text != "" {
		in.APIDescription = &NewDescription{Source: Source{Content: text}}
	}
	id, err := w.Add(context.Background(), in, alex)
	require.NoError(t, err)
	return id
}

func TestACatalogIsAddedWithItsDescriptionOrNotAtAll_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	w.web["https://api.shop.example/openapi.yaml"] = shopV1

	told, err := w.Tell(ctx, Source{URL: "https://api.shop.example/openapi.yaml"}, "", "")
	require.NoError(t, err)
	assert.Equal(t, Told{Kind: OpenAPI, Operations: 2, Facts: Facts{
		Title: "Shop API", Version: "3.1", Summary: "Orders and returns.", Format: "OpenAPI 3.0",
		Example: &Example{Method: "GET", URL: "https://api.shop.example/v2/orders", Path: "/orders"},
	}}, told)

	id, err := w.Add(ctx, New{Name: "Shop", Version: "3", APIDescription: &NewDescription{Source: Source{URL: "https://api.shop.example/openapi.yaml"}}}, alex)
	require.NoError(t, err)
	assert.Equal(t, "shop-3", id)
	d := w.detail(t, id)
	require.Len(t, d.APIDescriptions, 1)
	one := d.APIDescriptions[0]
	assert.Equal(t, "default", one.Name)
	assert.Equal(t, FromURL, one.Source)
	assert.Equal(t, daily, one.Looks.EverySeconds, "a web address is looked at every day")
	assert.True(t, one.Looks.AskFirst, "and the portal asks before it uses a change")
	assert.NotNil(t, one.Looks.Next)
	assert.Equal(t, alex, d.AddedBy)

	for _, one := range []struct {
		in          New
		field, says string
	}{
		{New{Name: "shop", Version: "3"}, "version", "“shop” has a version 3 already. Type another one."},
		{New{Name: ""}, "name", "Type a name."},
		{New{Name: "X", ID: "shop-3"}, "id", "Another catalog has this ID. Choose another one."},
		{New{Name: "X", APIDescription: &NewDescription{}}, "url", "Type the address."},
		{New{Name: "X", APIDescription: &NewDescription{Source: Source{URL: "https://intern.example/x"}}}, "url", "The address did not answer. Check it, or choose a file."},
		{
			New{Name: "X", APIDescription: &NewDescription{Source: Source{Content: "openapi: 3.0.0\ninfo: {title: T, version: '1'}\n"}}},
			"content",
			"The portal could not read it. Invalid paths: must be an object.",
		},
	} {
		_, err := w.Add(ctx, one.in, alex)
		no := refusal(t, err)
		assert.Equal(t, one.field, no.Field)
		assert.Equal(t, one.says, no.Text)
	}
	page, err := w.List(ctx, w.asked(t, ""))
	require.NoError(t, err)
	assert.Equal(t, 1, page.All, "nothing of a refused one is left")

	names, err := w.Names(ctx, "Shop", "", "", "")
	require.NoError(t, err)
	assert.Equal(t, Names{Available: true, Versions: 1, ID: "shop"}, names)
	names, err = w.Names(ctx, "Shop", "3", "", "")
	require.NoError(t, err)
	assert.Equal(t, "shop-3-2", names.ID)
	assert.Equal(t, "version", names.Field)
	names, err = w.Names(ctx, "Shop", "3", "", "shop-3")
	require.NoError(t, err)
	assert.True(t, names.Available, "its own name is not taken")
}

func TestTheListPutsWhatNeedsSomebodyFirst_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	w.ByMeaning = true
	shop, crm := w.add(t, "Shop", "3", shopV1), w.add(t, "Customer system", "1", crmSDL)
	w.add(t, "Weather", "", "")
	w.users[shop] = []apicatalog.UsingConnection{{Kind: "api", Name: "web-store"}}
	_, err := w.db.ExecContext(ctx, `INSERT INTO index_jobs (source_kind, source_id, trigger_kind, status, attempts, last_error)
		VALUES ('api_catalog', $1 || E'\x1f' || 'default', 'manual', 'failed', 5, 'the provider timed out')`, crm)
	require.NoError(t, err)

	page, err := w.List(ctx, w.asked(t, ""))
	require.NoError(t, err)
	got := map[string]string{}
	var order []string
	for _, c := range page.Catalogs {
		got[c.Name] = c.State
		order = append(order, c.Name)
	}
	assert.Equal(t, []string{"Customer system", "Weather", "Shop"}, order)
	assert.Equal(t, map[string]string{"Customer system": SearchFailed, "Weather": NoDescription, "Shop": SearchWaiting}, got)
	d := w.detail(t, crm)
	assert.Equal(t, Search{State: "failed", Tries: 5, Error: "the provider timed out"}, d.APIDescriptions[0].Search)
	assert.Equal(t, 1, d.Place.Position)

	for query, want := range map[string]int{
		"q=web-store": 1, "q=not+used": 2, "f.used=no": 2, "f.format=graphql": 1, "f.state=no_description&f.state=search_failed": 2, "q=version+3": 1,
	} {
		page, err := w.List(ctx, w.asked(t, query))
		require.NoError(t, err)
		assert.Equal(t, want, page.Total, query)
	}
	w.ByMeaning = false
	page, err = w.List(ctx, w.asked(t, "f.state=ready"))
	require.NoError(t, err)
	assert.Equal(t, 2, page.Total, "a server without search by meaning has nothing to prepare")
	assert.False(t, page.ByMeaning)
}

func TestACatalogIsChangedByTheOneWhoSawItLast_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id := w.add(t, "Shop", "3", "")
	w.add(t, "Shop", "2", "")
	was := w.detail(t, id)
	require.Len(t, was.Versions, 1)
	assert.Equal(t, "2", was.Versions[0].Version)

	two, about := "2", "The web shop."
	assert.Equal(t, "“Shop” has a version 2 already. Type another one.", refusal(t, w.Edit(ctx, id, Edit{Version: &two}, sam)).Text)
	require.NoError(t, w.Edit(basedon.With(ctx, was.Revision), id, Edit{Description: &about}, sam))
	now := w.detail(t, id)
	assert.Equal(t, "The web shop.", now.Description)
	assert.Equal(t, sam, now.ChangedBy)
	var stale *basedon.StaleError
	require.ErrorAs(t, w.Edit(basedon.With(ctx, was.Revision), id, Edit{Description: &two}, alex), &stale)
	assert.Equal(t, sam, stale.By)

	_, err := w.db.ExecContext(ctx, `INSERT INTO api_catalogs (id, name, display_name) VALUES ('util', 'util', 'Platform Utilities')`)
	require.NoError(t, err)
	require.ErrorIs(t, w.Edit(ctx, "util", Edit{Name: &two}, alex), errBuiltIn)
	require.ErrorIs(t, w.Edit(ctx, "gone", Edit{Name: &two}, alex), errGone)
}

func TestACopyTakesTheDescriptionsAndNotWhatIsAboutThem_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id := w.add(t, "Shop", "3", shopV1)
	_, err := w.db.ExecContext(ctx, `UPDATE api_catalog_specs SET source_kind = 'embedded'`)
	require.NoError(t, err)
	_, err = w.db.ExecContext(ctx, `INSERT INTO api_catalog_operation_embeddings (catalog_id, spec_name, operation_id, text_hash, embedding, dim)
		VALUES ($1, 'default', 'ordersList', '\x01', array_fill(0.1, ARRAY[768])::vector, 768)`, id)
	require.NoError(t, err)
	made, err := w.Copy(ctx, id, Copy{Version: "4"}, sam)
	require.NoError(t, err)
	assert.Equal(t, "shop-4", made)
	d := w.detail(t, made)
	require.Len(t, d.APIDescriptions, 1)
	assert.Equal(t, FromText, d.APIDescriptions[0].Source)
	assert.Zero(t, d.APIDescriptions[0].Looks.EverySeconds)
	assert.Equal(t, sam, d.AddedBy)
	assert.Contains(t, w.saved, "shop-4")
	var n int
	require.NoError(t, w.db.QueryRowContext(ctx, `SELECT count(*) FROM api_catalog_operation_embeddings WHERE catalog_id = $1`, made).Scan(&n))
	assert.Equal(t, 1, n)
	_, err = w.Copy(ctx, id, Copy{Version: "4"}, sam)
	assert.Equal(t, "version", refusal(t, err).Field)
}

func TestWhatUsesTheOperationsIsNamed_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id := w.add(t, "Shop", "2", shopV1)
	next := w.add(t, "Shop", "3", shopV2)
	w.users[id] = []apicatalog.UsingConnection{{Kind: "api", Name: "web-store"}}
	_, err := w.db.ExecContext(ctx, `INSERT INTO prompts (name, content, owner_email) VALUES
		('late-orders', 'Ask the connection web-store with returnsCreateOld.', $1), ('other', 'Nothing about it.', $1)`, alex)
	require.NoError(t, err)

	uses, err := w.UsedBy(ctx, id, "default")
	require.NoError(t, err)
	require.Equal(t, 1, uses.Total)
	assert.Equal(t, "late-orders", uses.Data[0].Name)
	missing, err := w.MissingIn(ctx, id, next)
	require.NoError(t, err)
	assert.Equal(t, 1, missing.Total)
	assert.Equal(t, "returnsCreateOld", missing.Operations[0].ID)
	require.Len(t, missing.UsedBy, 1)
	_, err = w.MissingIn(ctx, id, "gone")
	require.ErrorIs(t, err, errGone)

	told, err := w.Tell(ctx, Source{Content: shopV2}, id, "default")
	require.NoError(t, err)
	assert.Len(t, told.Difference.Removed, 1)
	assert.Len(t, told.Difference.Changed, 1)
	assert.Len(t, told.Difference.Added, 1)
	assert.Equal(t, 1, told.Difference.UsedOperations)
}

func TestAReplacementIsTakenBack_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	address := "https://api.shop.example/openapi.yaml?key=secret-key"
	w.web[address] = shopV1
	id, err := w.Add(ctx, New{Name: "Shop", APIDescription: &NewDescription{Source: Source{URL: address}}}, alex)
	require.NoError(t, err)
	store := apichange.Store{DB: w.db}
	require.NoError(t, store.AddChange(ctx, apichange.Change{
		ID: "c1", CatalogID: id, SpecName: "default", Status: "pending", Trigger: "schedule",
		PendingContent: shopV2, Report: apichange.Report{FromVersion: "3.1", ToVersion: "3.2", Removed: []apichange.Op{{ID: "x"}}},
	}))
	was := w.detail(t, id).APIDescriptions[0]
	assert.Equal(t, ChangeWaits, was.State)
	assert.Equal(t, 1, was.Waiting.Removed)
	assert.Equal(t, "3.2", was.Waiting.ToVersion)

	ticket, err := w.Replace(basedon.With(ctx, was.Revision), id, "default", Source{Content: shopV2, File: true}, sam)
	require.NoError(t, err)
	now := w.detail(t, id).APIDescriptions[0]
	assert.Equal(t, FromFile, now.Source)
	assert.Nil(t, now.Waiting)
	assert.Zero(t, now.Looks.EverySeconds, "nobody knows where the vendor publishes it")
	assert.Equal(t, "3.2", now.Says.Version)
	settled, err := store.GetChange(ctx, apichange.SpecKey{CatalogID: id, SpecName: "default"}, "c1")
	require.NoError(t, err)
	assert.Equal(t, apichange.StatusApplied, settled.Status)
	assert.Equal(t, sam, settled.DecidedBy)
	var steps string
	require.NoError(t, w.db.QueryRowContext(ctx, `SELECT string_agg(before::text, '') FROM undo_steps`).Scan(&steps))
	assert.NotContains(t, steps, "secret-key")

	require.NoError(t, w.Steps.Take(ctx, ticket.ID, sam))
	back := w.detail(t, id).APIDescriptions[0]
	assert.Equal(t, "3.1", back.Says.Version)
	assert.Equal(t, "https://api.shop.example/openapi.yaml?key=••••••", back.URL)
	assert.Equal(t, address, w.stored(t, "source_url FROM api_catalog_specs"))
	assert.Equal(t, "0", w.stored(t, "COUNT(*) FROM api_catalog_spec_replaced"), "what was kept goes with the undo")
	assert.Equal(t, daily, back.Looks.EverySeconds)
	assert.True(t, back.Looks.AskFirst)

	ticket, err = w.Replace(ctx, id, "default", Source{Content: shopV2}, sam)
	require.NoError(t, err)
	title := "Web shop"
	require.NoError(t, w.Set(ctx, id, "default", Settings{Title: &title}, alex))
	require.ErrorIs(t, w.Steps.Take(ctx, ticket.ID, sam), undo.ErrChanged)
	assert.Equal(t, "3.2", w.detail(t, id).APIDescriptions[0].Says.Version)
}

func TestTheSettingsOfADescription_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id := w.add(t, "Shop", "", shopV1)
	was := w.detail(t, id).APIDescriptions[0]
	str, num := func(s string) *string { return &s }, func(n int) *int { return &n }
	for says, in := range map[string]Settings{
		"Type a path that starts with /, without spaces.":                            {BasePath: str("v2 x")},
		"Type the address where the vendor publishes the description.":               {EverySeconds: num(daily)},
		"The portal can look every hour at the most and every 90 days at the least.": {EverySeconds: num(5), VendorURL: str("https://x.example/a")},
		"Type an address that starts with https://.":                                 {VendorURL: str("file:///etc/passwd")},
	} {
		assert.Equal(t, says, refusal(t, w.Set(ctx, id, "default", in, sam)).Text)
	}
	require.NoError(t, w.Set(basedon.With(ctx, was.Revision), id, "default", Settings{
		BasePath: str("/v2/"), Title: str("Shop"), Summary: str("a\nb"), EverySeconds: num(daily), VendorURL: str("https://x.example/a"),
	}, sam))
	now := w.detail(t, id).APIDescriptions[0]
	assert.Equal(t, []string{"/v2", "Shop", "a b", "https://x.example/a"}, []string{now.BasePath, now.Title, now.Summary, now.Looks.VendorURL})
	assert.Equal(t, was.InUseSince, now.InUseSince, "the text itself did not change")
	var stale *basedon.StaleError
	require.ErrorAs(t, w.Set(basedon.With(ctx, was.Revision), id, "default", Settings{Title: str("x")}, alex), &stale)
	assert.Equal(t, sam, stale.By)

	_, err := w.AddDescription(ctx, id, NewDescription{Source: Source{Content: crmSDL}}, sam)
	assert.Equal(t, "This catalog has a description named “default” already. Type another name.", refusal(t, err).Text)
	name, err := w.AddDescription(ctx, id, NewDescription{Name: "crm", Source: Source{Content: crmSDL}}, sam)
	require.NoError(t, err)
	assert.Equal(t, "crm", name)
	assert.Equal(t, []string{GraphQL, OpenAPI}, w.detail(t, id).Formats)
}

// A look for changes is not an edit: a page opened before it can still save.
func TestALookDoesNotRefuseAnOpenPage_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	catalogs := apicatalog.NewPostgresStore(w.db)
	var fetched apicatalog.FetchResult
	site := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("ETag", fetched.ETag)
		if fetched.NotModified {
			rw.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = rw.Write([]byte(fetched.Content))
	}))
	defer site.Close()
	look := apichange.Refresher{
		Catalogs: catalogs, Prepare: catalogapi.PrepareSpec, Write: catalogapi.Config{Catalogs: catalogs}.WriteSpec, Store: &apichange.Store{DB: w.db},
		Fetch: apicatalog.FetchOptions{AllowInsecureScheme: true, AllowPrivateNetworks: true},
	}
	id := w.add(t, "Shop", "", shopV1)
	// One no person ever set how to look for: the first look makes its row.
	_, err := w.db.ExecContext(ctx, `UPDATE api_catalog_specs SET source_kind = 'url', source_url = $1`, site.URL)
	require.NoError(t, err)
	_, err = w.db.ExecContext(ctx, `DELETE FROM api_catalog_spec_watch`)
	require.NoError(t, err)
	key := apichange.SpecKey{CatalogID: id, SpecName: "default"}
	opened := w.detail(t, id).APIDescriptions[0]
	title := func(s string) Settings { return Settings{Title: &s} }

	for _, next := range []apicatalog.FetchResult{
		{Content: shopV1, ETag: `"1"`}, {Content: shopV1, ETag: `"2"`}, {ETag: `"2"`, NotModified: true}, {Content: "no", ETag: `"3"`},
	} {
		fetched = next
		_, _ = look.Check(ctx, key, apichange.TriggerSchedule, "")
		now := w.detail(t, id).APIDescriptions[0]
		require.NotNil(t, now.Looks.Last)
		assert.Equal(t, opened.Revision, now.Revision)
	}
	require.NoError(t, w.Set(basedon.With(ctx, opened.Revision), id, "default", title("Our shop"), sam))
	edited := w.detail(t, id).APIDescriptions[0]
	assert.NotEqual(t, opened.Revision, edited.Revision)

	// After another look the refusal still names who edited it.
	fetched = apicatalog.FetchResult{Content: shopV1, ETag: `"4"`}
	_, err = look.Check(ctx, key, apichange.TriggerSchedule, "")
	require.NoError(t, err)
	var stale *basedon.StaleError
	require.ErrorAs(t, w.Set(basedon.With(ctx, opened.Revision), id, "default", title("x"), alex), &stale)
	assert.Equal(t, sam, stale.By)

	// The vendor's new text is no reason to refuse the settings. A person who
	// replaces the text is told that it is another one now.
	fetched = apicatalog.FetchResult{Content: shopV2, ETag: `"5"`}
	_, err = look.Check(ctx, key, apichange.TriggerSchedule, "")
	require.NoError(t, err)
	_, err = w.Replace(basedon.With(ctx, edited.Revision), id, "default", Source{Content: shopV1}, alex)
	require.ErrorAs(t, err, &stale)
	assert.Empty(t, stale.By)
	require.NoError(t, w.Set(basedon.With(ctx, edited.Revision), id, "default", title("Shop"), alex))
	now := w.detail(t, id).APIDescriptions[0]
	assert.Equal(t, []string{"Shop", "3.2"}, []string{now.Title, now.Says.Version})
	_, err = w.Replace(basedon.With(ctx, now.Revision), id, "default", Source{Content: shopV1}, alex)
	require.NoError(t, err)
}

// stored reads one value of the database.
func (w *world) stored(t *testing.T, what string) string {
	t.Helper()
	var out string
	require.NoError(t, w.db.QueryRowContext(context.Background(), "SELECT "+what).Scan(&out))
	return out
}

// A replacement is taken back whole: when its settings cannot be put back, the
// text stays too, and the undo can be asked for again.
func TestAReplacementIsTakenBackWholeOrNotAtAll_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id := w.add(t, "Shop", "", shopV1)
	ticket, err := w.Replace(ctx, id, "default", Source{Content: shopV2}, sam)
	require.NoError(t, err)
	_, err = w.db.ExecContext(ctx, `CREATE FUNCTION no() RETURNS TRIGGER LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END; $$;
		CREATE TRIGGER no BEFORE UPDATE ON api_catalog_spec_watch FOR EACH ROW EXECUTE FUNCTION no()`)
	require.NoError(t, err)
	require.Error(t, w.Steps.Take(ctx, ticket.ID, sam))
	assert.Equal(t, "3.2", w.detail(t, id).APIDescriptions[0].Says.Version)
	assert.Equal(t, "1", w.stored(t, "COUNT(*) FROM api_catalog_spec_replaced"))
	_, err = w.db.ExecContext(ctx, `DROP TRIGGER no ON api_catalog_spec_watch`)
	require.NoError(t, err)
	require.NoError(t, w.Steps.Take(ctx, ticket.ID, sam))
	assert.Equal(t, "3.1", w.detail(t, id).APIDescriptions[0].Says.Version)
}

// No answer has the values in an address, and the address stays as it is when
// the page sends back what it was shown.
func TestTheKeyOfAnAddressIsKeptAndNotShown_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	const address, shown = "https://api.shop.example/openapi.yaml?key=k-4711", "https://api.shop.example/openapi.yaml?key=••••••"
	const vendor, vendorShown = "https://vendor.example/crm.yaml?token=t-4711", "https://vendor.example/crm.yaml?token=••••••"
	w.web[address] = shopV1
	id, err := w.Add(ctx, New{Name: "Shop", APIDescription: &NewDescription{Source: Source{URL: address}}}, alex)
	require.NoError(t, err)
	str, num := func(s string) *string { return &s }, func(n int) *int { return &n }
	_, err = w.AddDescription(ctx, id, NewDescription{Name: "crm", Source: Source{Content: shopV1}, Settings: Settings{VendorURL: str(vendor), EverySeconds: num(daily)}}, alex)
	require.NoError(t, err)
	_, err = w.db.ExecContext(ctx, `UPDATE api_catalog_spec_watch SET last_error = 'Get "' || $1 || '": refused k-4711' WHERE spec_name = 'default'`, address)
	require.NoError(t, err)
	answer := w.detail(t, id)
	raw, err := json.Marshal(answer)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "4711")
	byName := map[string]Description{}
	for _, d := range answer.APIDescriptions {
		byName[d.Name] = d
	}
	assert.Equal(t, shown, byName["default"].URL)
	assert.Equal(t, vendorShown, byName["crm"].Looks.VendorURL)

	require.NoError(t, w.Set(ctx, id, "crm", Settings{VendorURL: str(vendorShown), Title: str("CRM")}, sam))
	assert.Equal(t, vendor, w.stored(t, "upstream_url FROM api_catalog_spec_watch WHERE spec_name = 'crm'"))
	told, err := w.Tell(ctx, Source{URL: shown}, id, "default")
	require.NoError(t, err)
	assert.Equal(t, "Shop API", told.Title)
	_, err = w.Replace(ctx, id, "default", Source{URL: shown}, sam)
	require.NoError(t, err)
	assert.Equal(t, address, w.stored(t, "source_url FROM api_catalog_specs WHERE spec_name = 'default'"))

	const hidden = "A part of this address is hidden. Type the whole address."
	_, err = w.Tell(ctx, Source{URL: shown}, "", "")
	assert.Equal(t, hidden, refusal(t, err).Text)
	_, err = w.Replace(ctx, id, "crm", Source{URL: shown}, sam)
	assert.Equal(t, hidden, refusal(t, err).Text, "the address of another description")
	assert.Equal(t, hidden, refusal(t, w.Set(ctx, id, "crm", Settings{VendorURL: str("https://vendor.example/other.yaml?token=••••••")}, sam)).Text)
}

// Of a GraphQL schema the portal names what uses the operations a new one does
// not have, and says when nothing could be compared.
func TestWhatUsesAGraphQLSchemaIsNamed_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id := w.add(t, "Crm", "", crmSDL)
	w.users[id] = []apicatalog.UsingConnection{{Kind: "graphql", Name: "crm"}}
	_, err := w.db.ExecContext(ctx, `INSERT INTO scripts (name, display_name, source_code, owner_email)
		VALUES ('names', 'Names of customers', 'platform.graphql("crm", "query { customer(id: 1) { name } }")', $1)`, alex)
	require.NoError(t, err)

	told, err := w.Tell(ctx, Source{Content: "type Query { client(id: ID!): String }\ntype Mutation { rename(id: ID!, name: String!): String }"}, id, "default")
	require.NoError(t, err)
	assert.Equal(t, GraphQL, told.Kind)
	require.Len(t, told.Difference.Removed, 1)
	assert.Equal(t, "customer", told.Difference.Removed[0].Path)
	assert.Len(t, told.Difference.Added, 1)
	assert.Equal(t, 1, told.Difference.UsedOperations)
	require.Len(t, told.Difference.UsedBy, 1)
	assert.Equal(t, "Names of customers", told.Difference.UsedBy[0].Name)

	uses, err := w.UsedBy(ctx, id, "default")
	require.NoError(t, err)
	assert.Equal(t, 1, uses.Total)
	_, err = w.UsedBy(ctx, id, "other")
	require.ErrorIs(t, err, errNoSpec)
}

// A catalog is not made, copied or added to under a name, a version or an ID
// that cannot be used, and nothing of it stays behind.
func TestWhatIsRefusedLeavesNothing_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id := w.add(t, "Shop", "", shopV1)
	before := w.stored(t, "COUNT(*) FROM api_catalogs")
	for field, in := range map[string]New{
		"version": {Name: "shop"}, "id": {Name: "Other", ID: id},
		"name": {Name: "Other", APIDescription: &NewDescription{Name: "Not a name!", Source: Source{Content: shopV1}}},
	} {
		_, err := w.Add(ctx, in, sam)
		assert.Equal(t, field, refusal(t, err).Field, field)
	}
	_, err := w.Copy(ctx, id, Copy{Version: " "}, sam)
	assert.Equal(t, "Type a version.", refusal(t, err).Text)
	_, err = w.Copy(ctx, "gone", Copy{Version: "2"}, sam)
	require.ErrorIs(t, err, errGone)
	_, err = w.AddDescription(ctx, "gone", NewDescription{Source: Source{Content: shopV1}}, sam)
	require.ErrorIs(t, err, errGone)
	_, err = w.AddDescription(ctx, "util", NewDescription{Source: Source{Content: shopV1}}, sam)
	require.ErrorIs(t, err, errBuiltIn)
	_, err = w.Replace(ctx, id, "other", Source{Content: shopV2}, sam)
	require.ErrorIs(t, err, errNoSpec)
	require.ErrorIs(t, w.Set(ctx, id, "other", Settings{}, sam), errNoSpec)
	assert.Equal(t, before, w.stored(t, "COUNT(*) FROM api_catalogs"))

	names, err := w.Names(ctx, "SHOP", "", "", "")
	require.NoError(t, err)
	assert.Equal(t, Names{Field: "version", Reason: "There is a catalog named “SHOP” without a version. Type a version.", Versions: 1, ID: "shop-2"}, names)
	names, err = w.Names(ctx, "Shop", "", "", id)
	require.NoError(t, err)
	assert.True(t, names.Available, "a catalog keeps its own name")
	names, err = w.Names(ctx, "Other", "", "Not An ID", "")
	require.NoError(t, err)
	assert.Equal(t, "id", names.Field)
	names, err = w.Names(ctx, strings.Repeat("long ", 30), "1", "", "")
	require.NoError(t, err)
	assert.LessOrEqual(t, len(names.ID), 94)
	assert.NotRegexp(t, "-$", names.ID)
}
