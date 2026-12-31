package sitedomain

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const (
	www = "www.example.org"
	old = "old.example.org"
)

// world is the shop, its domains and the steps their changes left.
type world struct {
	*sitetest.World
	d     *Service
	steps []undo.Step
}

func newWorld() *world {
	w := &world{World: sitetest.New()}
	w.d = &Service{
		Ops: w.Ops, Rows: w.Store, Target: func() string { return "edge.example.net" }, Addresses: func() []string { return []string{"192.0.2.1", "bad", "2001:db8::1"} },
		Keep: func(_ context.Context, s undo.Step) (*undo.Ticket, error) {
			w.steps = append(w.steps, s)
			return &undo.Ticket{ID: "t"}, nil
		},
	}
	return w
}

func (w *world) back(t *testing.T, by sitesvc.Actor) error {
	t.Helper()
	raw, err := json.Marshal(w.steps[len(w.steps)-1].Before)
	require.NoError(t, err)
	return w.d.Restore(t.Context(), by, sitetest.ShopID, raw)
}

func (w *world) add(t *testing.T, by sitesvc.Actor, host, env string, public bool) *Result {
	t.Helper()
	res, err := w.d.Add(t.Context(), by, sitesvc.DomainRequest{Hostname: host, Site: sitetest.Shop, Environment: env, Public: public}, siteenv.DomainRole{})
	require.NoError(t, err)
	return res
}

func (w *world) at(t *testing.T, host string) *site.Domain {
	t.Helper()
	d, err := w.Store.Domain(t.Context(), host)
	require.NoError(t, err)
	return d
}

func TestAddMoveAndRemove(t *testing.T) {
	w := newWorld()
	ctx := t.Context()
	res := w.add(t, sitetest.Jane, "https://WWW.example.org:8443/start?a=1", sitetest.Stage, false)
	assert.Equal(t, []Record{{Type: "CNAME", Name: "www", Value: "edge.example.net", Zone: "example.org"}}, res.Records)
	require.NotNil(t, res.Undo)

	move := func(by sitesvc.Actor, host, to string) error {
		_, err := w.d.Move(ctx, by, host, to)
		return err
	}
	assert.ErrorIs(t, move(sitetest.Jane, www, "gone"), site.ErrNoEnvironment)
	assert.ErrorContains(t, move(sitetest.Jane, www, "dev"), "A domain cannot be added to dev")
	assert.ErrorIs(t, move(sitetest.Jane, "none.example.org", "prod"), site.ErrNoDomain)
	assert.ErrorIs(t, move(sitetest.Vi, www, "prod"), site.ErrNoDomain)
	require.NoError(t, move(sitetest.Jane, www, site.EnvProd))
	assert.Equal(t, site.EnvProd, w.at(t, www).Environment)
	assert.True(t, w.at(t, www).Primary, "the first of an environment is its main one")
	require.NoError(t, w.back(t, sitetest.Jane))
	assert.Equal(t, sitetest.Stage, w.at(t, www).Environment)
	assert.ErrorIs(t, w.back(t, sitetest.Jane), undo.ErrChanged, "it is not as the change left it")

	gone, err := w.d.Remove(ctx, sitetest.Jane, www)
	require.NoError(t, err)
	assert.NotNil(t, gone.Undo)
	assert.Empty(t, w.Store.DomainList)
	require.NoError(t, w.back(t, sitetest.Jane))
	assert.Equal(t, sitetest.Stage, w.at(t, www).Environment)
	_, err = w.d.Remove(ctx, sitetest.Jane, "none.example.org")
	assert.ErrorIs(t, err, site.ErrNoDomain)
}

func TestMove_WhatRedirectsToADomainStays(t *testing.T) {
	st := sitetest.New().Site()
	had := []site.Domain{{Hostname: www, Environment: "prod", Primary: true}, {Hostname: old, Environment: "prod", RedirectsTo: www}}
	_, err := moved(st, had, www, sitetest.Stage)
	assert.ErrorContains(t, err, "Other domains redirect to www.example.org")
	_, err = moved(st, had, "none.example.org", sitetest.Stage)
	assert.ErrorIs(t, err, site.ErrNoDomain)
}

func TestPublicDomainsAreForTheOwnerAndWhereAnApprovalIsNeededForAnAdministrator(t *testing.T) {
	w := newWorld()
	ctx := t.Context()
	w.Store.DomainList = []site.Domain{{Hostname: www, SiteID: sitetest.ShopID, Environment: sitetest.Stage, Public: true}}
	_, err := w.d.Move(ctx, sitetest.Mo, www, site.EnvProd)
	assert.ErrorContains(t, err, "Only the owner of the site or an administrator can do that.")
	w.Store.Sites[sitetest.ShopID].Environment(site.EnvProd).RequiresApproval = true
	_, err = w.d.Move(ctx, sitetest.Jane, www, site.EnvProd)
	assert.ErrorContains(t, err, "requires approval before it can be made public")
	_, err = w.d.Move(ctx, sitetest.Ada, www, site.EnvProd)
	require.NoError(t, err)
	_, err = w.d.Move(ctx, sitetest.Jane, www, sitetest.Stage)
	assert.ErrorContains(t, err, "only an administrator can remove a domain")
	assert.ErrorIs(t, w.back(t, sitetest.Jane), undo.ErrChanged)

	// Somebody who could not open it again has no way back from closing it.
	w.Store.DomainList[0].Environment = sitetest.Stage
	no := false
	res, err := w.d.Set(ctx, sitetest.Mo, www, siteenv.DomainChange{Public: &no})
	require.NoError(t, err)
	assert.Nil(t, res.Undo)
}

func TestWhoHasADomain(t *testing.T) {
	w := newWorld()
	ctx := t.Context()
	w.Store.Sites["site_other"] = &site.Site{ID: "site_other", Name: "other", OwnerEmail: sitetest.Joe.Email, Environments: []site.Environment{{Name: "dev"}}}
	w.Store.DomainList = []site.Domain{{Hostname: www, SiteID: sitetest.ShopID, Environment: "prod"}, {Hostname: old, Application: "helper"}}
	check := func(by sitesvc.Actor, id, host string) string {
		err := w.d.Check(ctx, by, id, host)
		require.ErrorIs(t, err, site.ErrDomainTaken)
		return err.Error()
	}
	assert.Equal(t, "This site already has this domain.", check(sitetest.Jane, sitetest.ShopID, www))
	assert.Equal(t, "The site “shop” already uses this domain. Its owner, jane@example.com, has to remove it first.", check(sitetest.Vi, "site_other", www))
	assert.NotContains(t, check(sitetest.Joe, "site_other", www), "shop")
	assert.Equal(t, "The application “helper” already uses this domain. Remove it there first.", check(sitetest.Ada, "site_other", old))
	assert.NotContains(t, check(sitetest.Joe, "site_other", old), "helper")
	require.NoError(t, w.d.Check(ctx, sitetest.Joe, "site_other", "free.example.org"))

	_, err := w.d.Add(ctx, sitetest.Joe, sitesvc.DomainRequest{Hostname: www, Site: "other", Environment: "dev"}, siteenv.DomainRole{})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "shop")
	_, err = w.d.Set(ctx, sitetest.Ada, old, siteenv.DomainChange{})
	assert.ErrorContains(t, err, "This domain is used by an application")
	_, err = w.d.Remove(ctx, sitetest.Ada, old)
	require.NoError(t, err)
	_, err = w.d.Add(ctx, sitetest.Joe, sitesvc.DomainRequest{Hostname: www, Site: "none"}, siteenv.DomainRole{})
	assert.ErrorIs(t, err, site.ErrNotFound)
	assert.Error(t, w.d.Restore(ctx, sitetest.Jane, sitetest.ShopID, json.RawMessage(`{`)))
	assert.ErrorIs(t, w.d.Restore(ctx, sitetest.Jane, "none", json.RawMessage(`{}`)), undo.ErrChanged)
}

func TestRecords(t *testing.T) {
	addresses := []string{"192.0.2.1", "not one", "2001:db8::1"}
	assert.Equal(t, []Record{{"A", "@", "192.0.2.1", "example.org"}, {"AAAA", "@", "2001:db8::1", "example.org"}}, Records("example.org", "edge.example.net", addresses), "a zone cannot be a CNAME")
	assert.Len(t, Records(www, "", addresses), 2)
	assert.Empty(t, Records("localhost", "edge.example.net", nil))
	for typed, want := range map[string]string{"www.example.org/a": www, "HTTPS://www.example.org": www, "http://": "http", www + ".": www} {
		assert.Equal(t, want, HostOf(typed), typed)
		assert.Equal(t, want, HostOf(" "+typed+" "), typed)
	}
}

func TestOf_TheFirstThatHolds(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	asked := now.Add(-time.Second)
	for want, c := range map[string]*site.Certificate{
		StateUnchecked: nil,
		StateExpired:   {State: site.CertExpired, LastError: "x"},
		StatePrivate:   {State: site.CertPrivate},
		StateExpiring:  {State: site.CertExpiring},
		StateOK:        {State: site.CertIssued, RequestedAt: &asked},
		StateNoRecord:  {},
		StateElsewhere: {Addresses: []string{"192.0.2.9"}, Expected: []string{"192.0.2.1"}},
		StateNoCert:    {Addresses: []string{"192.0.2.1"}},
	} {
		s := Of(&site.Domain{Certificate: c}, now)
		assert.Equal(t, want, s.Kind)
		assert.Equal(t, want == StateOK || want == StateExpiring, s.Works)
		assert.NotNil(t, s.Addresses)
		assert.Equal(t, want == StateOK, s.CheckAgainAt != nil)
	}
	failed := Of(&site.Domain{Routing: &site.Routing{Status: "failed", Message: "no route"}}, now)
	assert.Equal(t, "no route", failed.Detail)
	assert.Equal(t, StateRouting, failed.Kind)
	assert.Equal(t, StateExpired, Worst(StateOK, StateExpired))
	assert.Equal(t, StateOK, Worst("", StateOK))
	assert.Empty(t, Worst("", ""))
}

// TestOf_ADomainThatWaits holds #3746: while the script that connects domains
// says a domain is not ready yet, nothing says that it works; what else is
// missing stays named; after an hour it is a problem with the script's last
// message; and one the script was not asked about yet reads as before.
func TestOf_ADomainThatWaits(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	since := now.Add(-5 * time.Minute)
	issued := &site.Certificate{State: site.CertIssued}
	waits := &site.Routing{Status: "pending", Message: "Waiting for the certificate", PendingSince: &since}
	over := &site.Routing{Status: "pending", Message: "Waiting for the certificate", PendingSince: &since, Overdue: true}
	for name, c := range map[string]struct {
		certificate *site.Certificate
		routing     *site.Routing
		kind        string
		since       *time.Time
		detail      string
	}{
		"its certificate is there":   {issued, waits, StateNoCert, &since, ""},
		"it expires soon":            {&site.Certificate{State: site.CertExpiring}, waits, StateNoCert, &since, ""},
		"no certificate yet":         {&site.Certificate{Addresses: []string{"192.0.2.1"}, LastError: "refused"}, waits, StateNoCert, &since, "refused"},
		"no DNS record":              {&site.Certificate{}, waits, StateNoRecord, &since, ""},
		"not checked":                {nil, waits, StateUnchecked, &since, ""},
		"it has expired":             {&site.Certificate{State: site.CertExpired}, over, StateExpired, nil, ""},
		"over an hour":               {issued, over, StateRouting, &since, "Waiting for the certificate"},
		"never asked about":          {issued, &site.Routing{Status: "pending"}, StateOK, nil, ""},
		"ready":                      {issued, &site.Routing{Status: "ready"}, StateOK, nil, ""},
		"failed after it had waited": {issued, &site.Routing{Status: "failed", Message: "no route"}, StateRouting, nil, "no route"},
	} {
		s := Of(&site.Domain{Certificate: c.certificate, Routing: c.routing}, now)
		assert.Equal(t, c.kind, s.Kind, name)
		assert.Equal(t, c.kind == StateOK, s.Works, name)
		assert.Equal(t, c.since, s.WaitingSince, name)
		assert.Equal(t, c.detail, s.Detail, name)
	}
	listed := []Listed{{State: new(Of(&site.Domain{Certificate: issued, Routing: waits}, now))}, {State: new(Of(&site.Domain{Certificate: issued, Routing: over}, now))}, {State: new(Of(&site.Domain{Certificate: issued}, now))}}
	assert.Equal(t, 1, Attention(listed), "only the one that has waited over an hour")
	assert.Equal(t, []string{"Not ready yet", "Not ready for over an hour", "Works"}, []string{stateText(listed[0]), stateText(listed[1]), stateText(listed[2])}, "found by the words of the page")
}

func TestAdminList(t *testing.T) {
	w := newWorld()
	now := time.Now()
	soon := now.AddDate(0, 0, 9)
	items := w.d.Listing([]site.Domain{
		{Hostname: www, SiteID: "s", Site: "shop", Environment: "prod", Public: true, Primary: true, CreatedBy: "Zoe@example.com", CreatedAt: now, Certificate: &site.Certificate{State: site.CertIssued, NotAfter: &soon}},
		{Hostname: old, SiteID: "s", Site: "shop", Environment: "prod", Mode: site.DomainRedirect, RedirectsTo: www, CreatedBy: "ada@example.com", CreatedAt: now.AddDate(0, 0, -3)},
		{Hostname: "app.example.org", Application: "helper"},
	}, now)
	assert.Equal(t, []string{old}, items[0].RedirectsHere)
	assert.Equal(t, AccessAnyone, items[1].Access, "as its main domain")
	assert.Equal(t, AccessEndpoints, items[2].Access)
	assert.Equal(t, OpensApplication, items[2].Opens)
	assert.Equal(t, 2, Attention(items))

	names := map[string]string{"zoe@example.com": "Abe Zorn"}
	first := func(query string) (string, int) {
		req, err := listquery.Read(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?"+query, nil), AdminFields())
		require.NoError(t, err, query)
		page, counts := AdminPage(items, names, req)
		if len(page) == 0 {
			return "", 0
		}
		return page[0].Hostname, counts.Total
	}
	for query, want := range map[string]string{
		"": "app.example.org", "sort=hostname": "app.example.org", "sort=-hostname": www, "sort=added_by": "app.example.org", "sort=-added_by": old, "sort=opens": "app.example.org",
		"sort=-status": www, "sort=access": old, "sort=-certificate": www, "sort=-added": www, "q=abe": www, "q=not+checked": "app.example.org",
		"f.status=ok": www, "f.opens=application": "app.example.org", "f.access=anyone&sort=-hostname": www, "f.added_by=zoe@example.com": www, "f.environment=prod&sort=-hostname": www, "f.attention=no": www, "f.added=24h": www,
	} {
		got, total := first(query)
		assert.Equal(t, want, got, query)
		assert.Positive(t, total)
	}
	st := *w.Site()
	addresses := AddressListing([]site.Site{st}, "pages.example.net")
	require.NotEmpty(t, addresses)
	assert.Nil(t, addresses[0].State)
	assert.Zero(t, Attention(addresses))
	_, _ = AdminPage(addresses, nil, listquery.Request{Query: "shop", Sort: "status", Page: 1, PerPage: 5})
	_, _ = AdminPage(addresses, nil, listquery.Request{Sort: "certificate", Page: 1, PerPage: 5})
}

func TestService_WhatCannotBeRead(t *testing.T) {
	w := newWorld()
	ctx := t.Context()
	w.add(t, sitetest.Jane, www, site.EnvProd, false)
	w.d.Keep = func(context.Context, undo.Step) (*undo.Ticket, error) { return nil, errors.New("down") }
	res, err := w.d.Move(ctx, sitetest.Jane, www, sitetest.Stage)
	require.NoError(t, err, "the change is made")
	assert.Nil(t, res.Undo)
	w.Store.Err = errors.New("down")
	_, err = w.d.Move(ctx, sitetest.Jane, www, site.EnvProd)
	assert.Error(t, err)
	assert.Error(t, w.d.may(ctx, sitetest.Joe, w.Site(), nil, nil))
}

// apps are applications by their name.
type apps map[string]string

func (a apps) GetByName(_ context.Context, name string) (*application.Application, error) {
	if a == nil {
		return nil, errors.New("boom")
	}
	if a[name] == "" {
		return nil, application.ErrNotFound
	}
	return &application.Application{ID: a[name], Name: name}, nil
}

func TestRemove_AnApplicationsDomainComesBackForAnAdministrator(t *testing.T) {
	ctx := t.Context()
	remove := func(t *testing.T) (*world, json.RawMessage) {
		t.Helper()
		w := newWorld()
		w.Ops.Apps = apps{"helper": "app_1"}
		w.d.Ops = w.Ops
		w.Store.DomainList = []site.Domain{{Hostname: old, ApplicationID: "app_1", Application: "helper"}}
		_, err := w.d.Remove(ctx, sitetest.Jane, old)
		require.Error(t, err)
		require.Empty(t, w.steps)
		got, err := w.d.Remove(ctx, sitetest.Ada, old)
		require.NoError(t, err)
		require.NotNil(t, got.Undo)
		require.Empty(t, w.Store.DomainList)
		require.Equal(t, UndoApplicationKind, w.steps[0].Kind)
		require.Equal(t, old, w.steps[0].Subject)
		raw, err := json.Marshal(w.steps[0].Before)
		require.NoError(t, err)
		return w, raw
	}
	w, step := remove(t)
	assert.ErrorIs(t, w.d.MayRestoreApplication(ctx, sitetest.Jane, old, step), undo.ErrNotAllowed)
	require.NoError(t, w.d.MayRestoreApplication(ctx, sitetest.Ada, old, step))
	require.NoError(t, w.d.RestoreApplication(ctx, sitetest.Ada, old, step))
	assert.Equal(t, "app_1", w.at(t, old).ApplicationID)
	assert.ErrorIs(t, w.d.RestoreApplication(ctx, sitetest.Ada, old, step), undo.ErrChanged, "the domain is in use")
	assert.Error(t, w.d.RestoreApplication(ctx, sitetest.Ada, old, json.RawMessage("{")))

	for name, now := range map[string]apps{"it is deleted": {}, "another one has the name": {"helper": "app_2"}} {
		w, step = remove(t)
		w.d.Ops.Apps = now
		assert.ErrorIs(t, w.d.RestoreApplication(ctx, sitetest.Ada, old, step), undo.ErrChanged, name)
		assert.Empty(t, w.Store.DomainList, name)
	}
	w.d.Ops.Apps = apps(nil)
	assert.ErrorContains(t, w.d.RestoreApplication(ctx, sitetest.Ada, old, step), "boom")

	// The domain is removed, whether or not the way back could be kept.
	w, _ = remove(t)
	w.Store.DomainList = []site.Domain{{Hostname: old, ApplicationID: "app_1", Application: "helper"}}
	w.d.Keep = func(context.Context, undo.Step) (*undo.Ticket, error) { return nil, errors.New("boom") }
	got, err := w.d.Remove(ctx, sitetest.Ada, old)
	require.NoError(t, err)
	assert.Nil(t, got.Undo)
	assert.Empty(t, w.Store.DomainList)
}
