package adminhttp

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteaddr"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitedns"
	"github.com/txn2/mcp-data-platform/internal/site/siteprune"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
)

const (
	siteID        = sitetest.ShopID
	siteName      = sitetest.Shop
	pagesDomain   = "pages.example.net"
	secretText    = "10.1.2.3"
	adminEmail    = "admin@example.com"
	settingsQuery = "SELECT value, updated_by, updated_at FROM platform_settings"
)

var (
	errBoom         = errors.New("pq: " + secretText + " refused")
	adminDomainCols = []string{"hostname", "site_id", "name", "environment", "application_id", "application", "created_by", "created_at", "public", "access_changed_at", "is_primary", "mode", "redirects_to", "primary_public"}
	adminSiteCols   = []string{"id", "name", "description", "owner_email", "main_environment", "created_by", "created_at", "updated_at", "branch"}
	adminEnvCols    = []string{"name", "release_number", "requires_approval", "internal_view", "updated_by", "updated_at", "keep_releases", "status", "status_message", "back_at", "redirect_to", "redirect_keep_path", "status_changed_by", "status_changed_at", "shared_cache_seconds", "folders_changed_at", "media", "who_may_release", "kept", "public_domains", "tile_failure", "tile_drawn_at", "tile_asked", "application_id", "application_name", "access", "content_failures", "content_rendered_at", "records", "pages", "has_content", "site_id"}
	stamp           = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
)

type adminFixture struct {
	mock  sqlmock.Sqlmock
	world *sitetest.World
	rt    *sitewire.Runtime
	mux   *http.ServeMux
}

// apps are the applications a domain can be mapped to.
type apps struct{}

func (apps) GetByName(_ context.Context, name string) (*application.Application, error) {
	if name != "books" {
		return nil, application.ErrNotFound
	}
	return &application.Application{ID: "app_books", Name: name}, nil
}

// fail answers an error with its sentence, and one that no person can act on
// without it.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, application.ErrNotFound) {
		http.Error(w, "this application does not exist", http.StatusNotFound)
		return
	}
	rec := httptest.NewRecorder()
	sitetest.Fail(rec, r, err)
	if rec.Code == http.StatusInternalServerError {
		http.Error(w, "something went wrong", rec.Code)
		return
	}
	http.Error(w, rec.Body.String(), rec.Code)
}

func newAdmin(t *testing.T) *adminFixture {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	w := sitetest.New()
	shop := w.Store.Sites[siteID]
	shop.Environments = shop.Environments[:1]
	cfg := siteconfig.Config{PagesDomain: pagesDomain}
	live := siteconfig.NewLive(cfg)
	w.Service.Apps, w.Service.Live, w.Service.PublicScheme, w.Service.PortalHost = apps{}, live, "https", "portal.example.com"
	rt := &sitewire.Runtime{
		Store: sitestore.New(db), Config: cfg, Live: live, PortalURL: "https://portal.example.com",
		Settings: settingsjson.New[siteconfig.Settings](db, siteconfig.SettingsSection), Service: w.Service,
	}
	f := &adminFixture{mock: mock, world: w, rt: rt, mux: http.NewServeMux()}
	Register(f.mux, func(h http.Handler) http.Handler { return h }, Deps{Runtime: rt, Author: func(*http.Request) string { return adminEmail }, Fail: fail})
	return f
}

func (f *adminFixture) do(t *testing.T, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, req)
	return rec
}

func (f *adminFixture) expectDomains(rows ...[]driver.Value) {
	out := sqlmock.NewRows(adminDomainCols)
	for _, r := range rows {
		out.AddRow(r...)
	}
	f.mock.ExpectQuery(regexp.QuoteMeta("ORDER BY d.hostname")).WillReturnRows(out)
}

func (f *adminFixture) expectSites(names ...string) {
	rows := sqlmock.NewRows(adminSiteCols)
	for _, n := range names {
		rows.AddRow("site_"+n, n, "", sitetest.Jane.Email, "dev", "creator@example.com", stamp, stamp, nil)
	}
	f.mock.ExpectQuery(regexp.QuoteMeta("FROM sites ORDER BY name")).WillReturnRows(rows)
	envs := sqlmock.NewRows(adminEnvCols)
	for _, n := range names {
		envs.AddRow("dev", 1, false, false, "", stamp, nil, "online", "", nil, "", false, "", nil, 0, nil, "[]", false, 0, "{}", "", nil, false, "", "", "platform", "[]", nil, 0, 0, false, "site_"+n)
	}
	f.mock.ExpectQuery(regexp.QuoteMeta("FROM site_environments")).WillReturnRows(envs)
}

func (f *adminFixture) expectSavedSettings(s siteconfig.Settings) {
	raw, _ := json.Marshal(s) // a struct of plain fields
	f.mock.ExpectQuery(regexp.QuoteMeta(settingsQuery)).
		WillReturnRows(sqlmock.NewRows([]string{"value", "updated_by", "updated_at"}).AddRow(raw, adminEmail, stamp))
}

func TestAdmin_Domains(t *testing.T) {
	f := newAdmin(t)
	f.expectDomains(
		[]driver.Value{"zzz.client.example", siteID, siteName, "prod", "", "", "a", stamp, true, stamp, false, "redirect", "www.client.example", true},
		[]driver.Value{"shop.client.example", "", "", "", "app_shop", "shop", "b", stamp, false, stamp, false, "serve", "", false},
	)
	f.expectSites("alpha")

	rec := f.do(t, http.MethodGet, adminDomains, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[siteaddr.AddressList](t, rec)
	require.Len(t, got.Addresses, 4)

	byHost := map[string]siteaddr.DeploymentAddress{}
	hosts := make([]string, 0, 4)
	for _, a := range got.Addresses {
		byHost[a.Hostname], hosts = a, append(hosts, a.Hostname)
	}
	assert.Equal(t, []string{"alpha--dev.pages.example.net", "alpha.pages.example.net", "shop.client.example", "zzz.client.example"}, hosts,
		"in hostname order: the main address and every environment's own")
	assert.Equal(t, site.EnvDev, byHost["alpha--dev.pages.example.net"].Environment)
	assert.Equal(t, siteaddr.KindSite, byHost["alpha.pages.example.net"].Kind)
	assert.Equal(t, site.EnvDev, byHost["alpha.pages.example.net"].Environment)
	assert.Equal(t, "creator@example.com", byHost["alpha.pages.example.net"].CreatedBy)
	assert.Equal(t, stamp.Format(siteaddr.TimeLayout), byHost["alpha.pages.example.net"].CreatedAt)
	assert.Equal(t, siteaddr.KindApplication, byHost["shop.client.example"].Kind)
	assert.Equal(t, siteaddr.KindDomain, byHost["zzz.client.example"].Kind)
	assert.Equal(t, "redirect", byHost["zzz.client.example"].Mode, "a site domain's role (#2687)")
	assert.Equal(t, "www.client.example", byHost["zzz.client.example"].RedirectsTo)
	assert.Empty(t, byHost["shop.client.example"].Mode, "an application's domain has no role")
	assert.Empty(t, byHost["alpha.pages.example.net"].Mode, "a pages address has no role")
	assert.NoError(t, f.mock.ExpectationsWereMet())
}

func TestAdmin_DomainsWithNoPagesDomain(t *testing.T) {
	f := newAdmin(t)
	f.rt.Live.Set(siteconfig.Config{})
	f.expectDomains()
	f.expectSites("alpha")
	rec := f.do(t, http.MethodGet, adminDomains, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, `{"addresses":[]}`, strings.TrimSpace(rec.Body.String()), "no pages domain, no own address")
}

func TestAdmin_DomainsThatCannotBeRead(t *testing.T) {
	t.Run("the domains", func(t *testing.T) {
		f := newAdmin(t)
		f.mock.ExpectQuery(regexp.QuoteMeta("ORDER BY d.hostname")).WillReturnError(errBoom)
		rec := f.do(t, http.MethodGet, adminDomains, "")
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), secretText)
	})
	t.Run("the sites", func(t *testing.T) {
		f := newAdmin(t)
		f.expectDomains()
		f.mock.ExpectQuery(regexp.QuoteMeta("FROM sites ORDER BY name")).WillReturnError(errBoom)
		rec := f.do(t, http.MethodGet, adminDomains, "")
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), secretText)
	})
}

func TestAdmin_AddAndRemoveDomain(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		status int
		want   string
	}{
		{"an application", `{"hostname":"shop.client.example","application":"books"}`, http.StatusCreated, "shop.client.example"},
		{"a site environment", `{"hostname":"qa.client.example","site":"shop","environment":"qa"}`, http.StatusCreated, "qa.client.example"},
		{"a reserved host", `{"hostname":"portal.example.com","site":"shop","environment":"qa"}`, http.StatusUnprocessableEntity, "answers on itself"},
		{"an application that does not exist", `{"hostname":"x.client.example","application":"nope"}`, http.StatusNotFound, "this application does not exist"},
		{"neither target", `{"hostname":"a.client.example"}`, http.StatusUnprocessableEntity, "maps to a site"},
		{"an unknown site", `{"hostname":"a.client.example","site":"nope","environment":"qa"}`, http.StatusNotFound, "no such site"},
		{"not JSON", `{`, http.StatusBadRequest, "not valid JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdmin(t)
			rec := f.do(t, http.MethodPost, adminDomains, tc.body)
			assert.Equal(t, tc.status, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), tc.want)
		})
	}

	t.Run("the actor is the authenticated administrator", func(t *testing.T) {
		f := newAdmin(t)
		rec := f.do(t, http.MethodPost, adminDomains, `{"hostname":"a.client.example","site":"shop","environment":"qa"}`)
		require.Equal(t, http.StatusCreated, rec.Code)
		assert.Equal(t, adminEmail, decodeBody[site.Domain](t, rec).CreatedBy)
		assert.Equal(t, adminEmail, f.world.Site().Environment("qa").UpdatedBy)

		assert.Equal(t, http.StatusNoContent, f.do(t, http.MethodDelete, adminDomains+"/a.client.example", "").Code)
		assert.Empty(t, f.world.Store.DomainList)
		assert.Equal(t, http.StatusNotFound, f.do(t, http.MethodDelete, adminDomains+"/none.client.example", "").Code)
	})
}

func TestAdmin_Settings(t *testing.T) {
	t.Run("none saved reads the file's, every bound at its default", func(t *testing.T) {
		f := newAdmin(t)
		f.mock.ExpectQuery(regexp.QuoteMeta(settingsQuery)).WillReturnError(sql.ErrNoRows)
		got := decodeBody[SiteSettings](t, f.do(t, http.MethodGet, adminSettings, ""))
		assert.Equal(t, pagesDomain, got.PagesDomain)
		assert.Equal(t, siteconfig.DefaultMaxFiles, got.MaxFiles)
		assert.Empty(t, got.UpdatedBy)
	})
	t.Run("saved reads as saved, with who and when", func(t *testing.T) {
		f := newAdmin(t)
		f.expectSavedSettings(siteconfig.Settings{PagesDomain: "saved.example.net", MaxFiles: 3})
		got := decodeBody[SiteSettings](t, f.do(t, http.MethodGet, adminSettings, ""))
		assert.Equal(t, "saved.example.net", got.PagesDomain)
		assert.Equal(t, 3, got.MaxFiles)
		assert.Equal(t, adminEmail, got.UpdatedBy)
		assert.Equal(t, stamp.Format(siteaddr.TimeLayout), got.UpdatedAt)
	})
	t.Run("a read that fails says nothing of why", func(t *testing.T) {
		f := newAdmin(t)
		f.mock.ExpectQuery(regexp.QuoteMeta(settingsQuery)).WillReturnError(errBoom)
		rec := f.do(t, http.MethodGet, adminSettings, "")
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), secretText)
	})
}

func TestAdmin_SaveSettings(t *testing.T) {
	t.Run("stores the domain as a request's Host names it, and applies it", func(t *testing.T) {
		f := newAdmin(t)
		f.mock.ExpectQuery(regexp.QuoteMeta(settingsQuery)).WillReturnError(sql.ErrNoRows)
		f.mock.ExpectExec("INSERT INTO platform_settings").WithArgs(siteconfig.SettingsSection, sqlmock.AnyArg(), adminEmail, sqlmock.AnyArg()).
			WillReturnResult(sqlmock.NewResult(0, 1))
		f.expectSavedSettings(siteconfig.Settings{PagesDomain: "saved.example.net"})
		f.expectSavedSettings(siteconfig.Settings{PagesDomain: "saved.example.net"})

		rec := f.do(t, http.MethodPut, adminSettings, `{"pages_domain":"  SAVED.Example.NET. "}`)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "saved.example.net", decodeBody[SiteSettings](t, rec).PagesDomain)
		assert.Equal(t, "saved.example.net", f.rt.Live.Get().PagesDomain)
		assert.NoError(t, f.mock.ExpectationsWereMet())
	})
	cases := []struct {
		name, body string
		status     int
		want       string
	}{
		{"not JSON", `{`, http.StatusBadRequest, "not valid JSON"},
		{"holding the portal", `{"pages_domain":"example.com"}`, http.StatusUnprocessableEntity, "The portal uses this domain"},
		{"not a DNS name", `{"pages_domain":"*.example.net"}`, http.StatusUnprocessableEntity, "sites.pages_domain"},
		{"DNS instructions over the limit", `{"dns_instructions":"` + strings.Repeat("x", 4001) + `"}`, http.StatusUnprocessableEntity, "DNS instructions can be at most 4,000 characters"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdmin(t)
			rec := f.do(t, http.MethodPut, adminSettings, tc.body)
			assert.Equal(t, tc.status, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), tc.want)
			assert.Equal(t, pagesDomain, f.rt.Live.Get().PagesDomain, "a refusal changes nothing")
		})
	}
	t.Run("a write that fails says nothing of why", func(t *testing.T) {
		f := newAdmin(t)
		f.mock.ExpectQuery(regexp.QuoteMeta(settingsQuery)).WillReturnError(sql.ErrNoRows)
		f.mock.ExpectExec("INSERT INTO platform_settings").WillReturnError(errors.New("pq: 10.1.2.3 refused"))
		rec := f.do(t, http.MethodPut, adminSettings, `{"pages_domain":"saved.example.net"}`)
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), secretText)
	})
}

// #3045: the administrators' list of domains and the domain they add carry the
// DNS instructions, for a site and an application, and neither has the field
// when none is saved.
func TestAdmin_DNSInstructions(t *testing.T) {
	const text = "a CNAME to edge.example.net"
	for _, saved := range []string{text, ""} {
		f := newAdmin(t)
		f.rt.Live.Set(siteconfig.Config{PagesDomain: pagesDomain, DNSInstructions: saved})
		f.expectDomains()
		f.expectSites()
		list := f.do(t, http.MethodGet, adminDomains, "")
		require.Equal(t, http.StatusOK, list.Code, list.Body.String())
		added := []*httptest.ResponseRecorder{
			list,
			f.do(t, http.MethodPost, adminDomains, `{"hostname":"www.client.example","site":"`+siteName+`","environment":"prod"}`),
			f.do(t, http.MethodPost, adminDomains, `{"hostname":"shop.client.example","application":"books"}`),
		}
		for _, rec := range added {
			got := decodeBody[map[string]any](t, rec)
			if saved == "" {
				assert.NotContains(t, got, "dns_instructions")
				continue
			}
			assert.Equal(t, text, got["dns_instructions"], rec.Body.String())
		}
	}
}

// sweepStore is the release sweep's store for the routes' tests.
type sweepStore struct {
	sweeps []sitestore.Sweep
}

func (*sweepStore) SiteRefs(context.Context) ([]sitestore.SiteRef, error) {
	return []sitestore.SiteRef{{ID: siteID, Name: siteName}}, nil
}

func (*sweepStore) GetByName(_ context.Context, name string) (*site.Site, error) {
	if name != siteName {
		return nil, site.ErrNotFound
	}
	return &site.Site{ID: siteID, Name: siteName}, nil
}

func (*sweepStore) Prune(context.Context, string, bool) (*sitestore.PruneResult, error) {
	return &sitestore.PruneResult{Releases: []int{1, 2}, Objects: []site.File{{SHA256: "aa"}}, Bytes: 12}, nil
}

func (*sweepStore) StoredFiles(context.Context, string) ([]site.File, error) { return nil, nil }

// HoldSweep holds nothing: no publish runs beside these routes' sweeps.
func (*sweepStore) HoldSweep(context.Context, string) (*sitestore.Hold, error) {
	return &sitestore.Hold{}, nil
}

func (s *sweepStore) RecordSweep(_ context.Context, w *sitestore.Sweep) error {
	s.sweeps = append(s.sweeps, *w)
	return nil
}

func (s *sweepStore) Sweeps(context.Context, int) ([]sitestore.Sweep, error) { return s.sweeps, nil }

func TestAdmin_Retention(t *testing.T) {
	f := newAdmin(t)
	cols := []string{"mode", "run_by", "scope", "sites", "releases", "rewritten", "files", "bytes", "orphans", "orphan_bytes", "skipped", "refused", "failed", "started_at", "finished_at"}
	f.mock.ExpectQuery(regexp.QuoteMeta("FROM site_retention_sweeps")).
		WillReturnRows(sqlmock.NewRows(cols).AddRow("delete", "", "", 4, 9, 1, 12, 4096, 2, 10, 0, 0, 0, stamp, stamp))
	rec := f.do(t, http.MethodGet, adminRetention, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[RetentionView](t, rec)
	assert.Equal(t, siteconfig.DefaultKeepReleases, got.KeepDefault)
	assert.Equal(t, siteconfig.ModeDelete, got.Mode)
	assert.Equal(t, "24h0m0s", got.OrphanGrace)
	require.Len(t, got.Sweeps, 1)
	assert.Equal(t, 9, got.Sweeps[0].Releases)

	f.mock.ExpectQuery(regexp.QuoteMeta("FROM site_retention_sweeps")).WillReturnError(errors.New("down"))
	rec = f.do(t, http.MethodGet, adminRetention, "")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestAdmin_RunSweep(t *testing.T) {
	f := newAdmin(t)
	store := &sweepStore{}
	f.rt.Prune = &siteprune.Runner{Store: store, Config: f.rt.Live.Get}

	rec := f.do(t, http.MethodPost, adminRetention+"/run", `{"mode":"report","site":"`+siteName+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[siteprune.Report](t, rec)
	assert.Equal(t, 2, got.Releases)
	assert.Equal(t, 1, got.Files)
	assert.Equal(t, int64(12), got.Bytes)
	require.Len(t, store.sweeps, 1)
	assert.Equal(t, adminEmail, store.sweeps[0].RunBy, "who asked is recorded")
	assert.Equal(t, siteName, store.sweeps[0].Scope)

	for name, tc := range map[string]struct {
		body   string
		status int
	}{
		"an unknown mode":          {`{"mode":"sometimes"}`, http.StatusBadRequest},
		"this site does not exist": {`{"mode":"report","site":"nope"}`, http.StatusNotFound},
		"bad JSON":                 {`{`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			rec := f.do(t, http.MethodPost, adminRetention+"/run", tc.body)
			assert.Equal(t, tc.status, rec.Code, rec.Body.String())
		})
	}
}

// TestReplicas pins criterion 4's per-replica view for an administrator.
func TestReplicas(t *testing.T) {
	f := newAdmin(t)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	f.rt.TrafficStore = &sitetraffic.Store{DB: db}
	mock.ExpectQuery(regexp.QuoteMeta("FROM site_traffic_replicas")).
		WillReturnRows(sqlmock.NewRows(trafficCols("instance")).AddRow(trafficRow("a:8080")...).AddRow(trafficRow("b:8080")...))
	rec := f.do(t, http.MethodGet, "/api/v1/admin/sites/traffic/replicas?range=24h", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeBody[ReplicasView](t, rec)
	require.Len(t, got.Replicas, 2)
	assert.Equal(t, "a:8080", got.Replicas[0].Instance)
	assert.Equal(t, int64(60), got.Replicas[1].Requests)
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodGet, "/api/v1/admin/sites/traffic/replicas?range=x", "").Code)
}

func trafficCols(lead ...string) []string {
	cols := append([]string{}, lead...)
	for i := range sitetraffic.NumClasses + sitetraffic.NumBuckets {
		cols = append(cols, "n"+string(rune('a'+i)))
	}
	return append(cols, "cached", "refused")
}

// trafficRow is 50 2xx and 10 4xx, every one under 5ms.
func trafficRow(lead ...driver.Value) []driver.Value {
	out := append([]driver.Value{}, lead...)
	out = append(out, int64(50), int64(0), int64(10), int64(0), int64(0), int64(60))
	for range sitetraffic.NumBuckets - 1 {
		out = append(out, int64(0))
	}
	return append(out, int64(30), int64(3))
}

// #3136: the administrators' preview fills saved or unsaved text; text over
// the limit is refused.
func TestAdmin_DNSPreview(t *testing.T) {
	f := newAdmin(t)
	f.rt.Live.Set(siteconfig.Config{PagesDomain: pagesDomain, DNSInstructions: "Create an A record named {{name}} in {{zone}} for {{domain}}, pointing at {{address4}}.", DomainAddresses: []string{"198.51.100.20"}})
	const route = "/api/v1/admin/sites/dns-instructions"
	saved := decodeBody[sitedns.Guide](t, f.do(t, http.MethodPost, route, `{"hostname":"example.org"}`))
	assert.Equal(t, "Create an A record named @ in example.org for example.org, pointing at 198.51.100.20.", saved.Instructions)
	draft := decodeBody[sitedns.Guide](t, f.do(t, http.MethodPost, route, `{"hostname":"shop.example.org","text":"{{address4}} / {{address6}}","domain_addresses":["2001:db8::20"]}`))
	assert.Equal(t, "(no IPv4 address saved) / 2001:db8::20", draft.Instructions)
	long := f.do(t, http.MethodPost, route, `{"hostname":"x.example.org","text":"`+strings.Repeat("x", siteconfig.MaxDNSInstructions+1)+`"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, long.Code)
	bad := f.do(t, http.MethodPost, route, `{`)
	assert.Equal(t, http.StatusBadRequest, bad.Code)
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	return out
}
