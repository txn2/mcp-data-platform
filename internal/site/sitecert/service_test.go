package sitecert

import (
	"context"
	"crypto/tls"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

var errStore = errors.New("store down")

// memStore holds certificates in memory, as the Postgres store does.
type memStore struct {
	mu      sync.Mutex
	certs   map[string]*site.Certificate
	warned  map[string]int
	domains map[string]*site.Domain
	sites   map[string]*site.Site
	grants  []site.Grant
	due     []string
	readErr error
	putErr  error
}

func newMem() *memStore {
	return &memStore{
		certs: map[string]*site.Certificate{}, warned: map[string]int{},
		domains: map[string]*site.Domain{"www.example.org": {Hostname: "www.example.org", SiteID: "site_1", Environment: site.EnvProd}, "app.example.com": {Hostname: "app.example.com", ApplicationID: "app_1"}},
		sites:   map[string]*site.Site{"site_1": {ID: "site_1", Name: "acme-shop", OwnerEmail: "jane@example.com", Environments: []site.Environment{{Name: site.EnvProd}}}},
		grants: []site.Grant{
			{Email: "pat@example.com", Level: site.LevelManage},
			{Email: "JANE@example.com", Level: site.LevelManage},
			{Email: "viewer@example.com", Level: site.LevelView},
			{Persona: "ops", Level: site.LevelManage},
		},
	}
}

func (m *memStore) Certificates(_ context.Context, hosts []string) (map[string]*site.Certificate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.readErr != nil {
		return nil, m.readErr
	}
	out := map[string]*site.Certificate{}
	for _, h := range hosts {
		if c, ok := m.certs[h]; ok {
			cp := *c
			out[h] = &cp
		}
	}
	return out, nil
}

func (m *memStore) PutCertificate(_ context.Context, host string, c site.Certificate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.putErr != nil {
		return m.putErr
	}
	if prev, ok := m.certs[host]; ok && c.RequestedAt == nil {
		c.RequestedAt = prev.RequestedAt
	}
	m.certs[host] = &c
	return nil
}

func (m *memStore) DueCertificates(context.Context, time.Time, int) ([]string, error) {
	return m.due, m.readErr
}

func (m *memStore) ClaimCertificateWarning(_ context.Context, host string, _ time.Time, days int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w, ok := m.warned[host]; ok && w <= days {
		return false, nil
	}
	m.warned[host] = days
	return true, nil
}

func (m *memStore) Domain(_ context.Context, host string) (*site.Domain, error) {
	if d, ok := m.domains[host]; ok {
		return d, nil
	}
	return nil, site.ErrNoDomain
}

func (m *memStore) Get(_ context.Context, id string) (*site.Site, error) {
	if s, ok := m.sites[id]; ok {
		return s, nil
	}
	return nil, errStore
}

func (m *memStore) Grants(context.Context, string) ([]site.Grant, error) { return m.grants, nil }

// spyNotifier records each notice.
type spyNotifier struct {
	mu   sync.Mutex
	to   []string
	sent []notification.Payload
}

func (s *spyNotifier) Notify(_ context.Context, to, category string, p notification.Payload) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if category != notification.CategoryAlert {
		return false, errors.New("wrong category")
	}
	s.to, s.sent = append(s.to, to), append(s.sent, p)
	return true, nil
}

// fixture is a service with the store, the notifier and the clock it reads.
type fixture struct {
	svc   *Service
	store *memStore
	spy   *spyNotifier
	now   *time.Time
}

// service checks against a server whose certificate for www.example.org
// expires at notAfter, at a clock the test moves.
func service(t *testing.T, notAfter time.Time) fixture {
	t.Helper()
	ca := newCA(t, []string{"www.example.org"}, notAfter)
	dial, _ := tlsServer(t, ca.cert)
	now := testNow
	store, spy := newMem(), &spyNotifier{}
	return fixture{svc: &Service{
		Store: store, Checker: &Checker{Resolver: public("203.0.113.10"), Dial: dial, Roots: ca.pool},
		Notifier: spy, BaseURL: "https://portal.example.com/", Now: func() time.Time { return now },
	}, store: store, spy: spy, now: &now}
}

// Check again checks and records; a second within a minute answers the
// last result and when the next is taken; after a minute it checks again.
func TestCheckAgainIsHeldToOnceAMinute(t *testing.T) {
	f := service(t, testNow.Add(90*24*time.Hour))
	s, store, now := f.svc, f.store, f.now
	res, err := s.CheckAgain(context.Background(), "www.example.org")
	require.NoError(t, err)
	assert.True(t, res.Checked)
	assert.Equal(t, site.CertIssued, res.Certificate.State)
	assert.Nil(t, store.certs["www.example.org"].Expected, "an issued certificate is never compared")

	*now = now.Add(30 * time.Second)
	res, err = s.CheckAgain(context.Background(), "www.example.org")
	require.NoError(t, err)
	assert.False(t, res.Checked)
	assert.Equal(t, testNow.Add(time.Minute), *res.NextCheckAt)
	assert.Equal(t, testNow, res.Certificate.CheckedAt)

	*now = now.Add(time.Minute)
	res, err = s.CheckAgain(context.Background(), "www.example.org")
	require.NoError(t, err)
	assert.True(t, res.Checked)
	assert.Equal(t, *now, res.Certificate.CheckedAt, "the checked time moves")

	store.readErr = errStore
	_, err = s.CheckAgain(context.Background(), "www.example.org")
	require.Error(t, err)
	store.readErr, store.putErr = nil, errStore
	*now = now.Add(time.Hour)
	_, err = s.CheckAgain(context.Background(), "www.example.org")
	require.Error(t, err)
}

// A certificate 6 days from expiry tells the site's owner and each person
// given manage, once each, at 14 days and again at 3, and never a viewer.
func TestExpiryNoticeGoesToManagersOnce(t *testing.T) {
	f := service(t, testNow.Add(6*24*time.Hour+time.Hour))
	s, store, spy, now := f.svc, f.store, f.spy, f.now
	_, err := s.CheckAgain(context.Background(), "www.example.org")
	require.NoError(t, err)
	assert.Equal(t, []string{"jane@example.com", "pat@example.com"}, spy.to)
	p := spy.sent[0]
	assert.Equal(t, notification.KindAlert, p.Kind)
	assert.Equal(t, "A certificate on acme-shop expires in 6 days", p.Document.Title)
	assert.Contains(t, p.Document.Body, "www.example.org serves a certificate from Acme Test CA (Acme R1) that expires on Dec 22, 2026.")
	assert.Equal(t, "https://portal.example.com/portal/sites/acme-shop/domains", p.Link)

	*now = now.Add(2 * time.Minute)
	_, err = s.CheckAgain(context.Background(), "www.example.org")
	require.NoError(t, err)
	assert.Len(t, spy.to, 2, "the 14-day notice is sent once")

	*now = testNow.Add(4 * 24 * time.Hour)
	_, err = s.CheckAgain(context.Background(), "www.example.org")
	require.NoError(t, err)
	assert.Len(t, spy.to, 4, "the 3-day notice follows")
	assert.Equal(t, site.CertLastWarnDays, store.warned["www.example.org"])
}

func TestNoNoticeWithoutASiteOrIssuedCertificate(t *testing.T) {
	assert.Zero(t, warnDays(site.Certificate{State: site.CertNotServed}))
	assert.Zero(t, warnDays(site.Certificate{State: site.CertExpiring}))

	f := service(t, testNow.Add(5*24*time.Hour))
	s, spy := f.svc, f.spy
	notAfter := testNow.Add(5 * 24 * time.Hour)
	days := 5
	c := site.Certificate{State: site.CertExpiring, NotAfter: &notAfter, DaysLeft: &days, LastError: "the TLS handshake failed"}
	s.warn(context.Background(), "app.example.com", c)
	s.warn(context.Background(), "gone.example.com", c)
	assert.Empty(t, spy.to, "an application's domain and a removed one tell no site's managers")
	mem, ok := s.Store.(*memStore)
	require.True(t, ok)
	mem.sites = map[string]*site.Site{}
	s.warn(context.Background(), "www.example.org", c)
	assert.Empty(t, spy.to)

	s.Notifier = nil
	s.warn(context.Background(), "www.example.org", c)

	st := &site.Site{ID: "site_1", Name: "acme-shop"}
	p := (&Service{}).notice(st, "www.example.org", c)
	assert.Contains(t, p.Document.Body, "The last check failed: the TLS handshake failed.")
	assert.Empty(t, p.Link)
}

func TestDecorate(t *testing.T) {
	f := service(t, testNow.Add(20*24*time.Hour))
	s, store := f.svc, f.store
	notAfter := testNow.Add(10 * 24 * time.Hour)
	store.certs["www.example.org"] = &site.Certificate{State: site.CertIssued, NotAfter: &notAfter, CheckedAt: testNow}
	got := s.Decorate(context.Background(), []site.Domain{{Hostname: "www.example.org"}, {Hostname: "new.example.com"}})
	require.NotNil(t, got[0].Certificate)
	assert.Equal(t, site.CertExpiring, got[0].Certificate.State)
	assert.Nil(t, got[1].Certificate, "a domain never checked waits for its first check")

	store.readErr = errStore
	got = s.Decorate(context.Background(), []site.Domain{{Hostname: "www.example.org"}})
	assert.Nil(t, got[0].Certificate)
	var none *Service
	assert.Empty(t, none.Decorate(context.Background(), nil))
}

func TestPassChecksWhatIsDue(t *testing.T) {
	f := service(t, testNow.Add(90*24*time.Hour))
	s, store := f.svc, f.store
	store.due = []string{"www.example.org"}
	require.NoError(t, s.Pass(context.Background()))
	assert.Equal(t, site.CertIssued, store.certs["www.example.org"].State)
	assert.Nil(t, store.certs["www.example.org"].RequestedAt, "the schedule is not someone asking")

	store.putErr = errStore
	require.NoError(t, s.Pass(context.Background()), "a failed check is logged, the pass goes on")
	store.readErr = errStore
	require.Error(t, s.Pass(context.Background()))
}

func TestCheckSoon(t *testing.T) {
	f := service(t, testNow.Add(90*24*time.Hour))
	s, store := f.svc, f.store
	s.CheckSoon("www.example.org")
	require.Eventually(t, func() bool {
		c, _ := store.Certificates(context.Background(), []string{"www.example.org"})
		return c["www.example.org"] != nil
	}, 5*time.Second, 10*time.Millisecond)
	store.putErr = errStore
	s.CheckSoon("www.example.org")
	var none *Service
	none.CheckSoon("x.example.com")
}

// #3137: where a domain should point is the Domain addresses saved, never a
// guess; an issued or expiring certificate never carries the comparison, and
// a domain resolving to one of the addresses needs none.
func TestPointAt(t *testing.T) {
	saved := []string{"2001:0db8::20", "198.51.100.20", "not an address", "198.51.100.20"}
	s := &Service{Addresses: func() []string { return saved }}
	away := []string{"203.0.113.9"}
	for _, state := range []string{site.CertIssued, site.CertExpiring, site.CertPrivate} {
		got := s.pointAt(site.Certificate{State: state, Addresses: away, Expected: []string{"192.0.2.1"}})
		assert.Nil(t, got.Expected, state)
	}
	for _, state := range []string{site.CertNotServed, site.CertExpired} {
		got := s.pointAt(site.Certificate{State: state, Addresses: away})
		assert.Equal(t, []string{"198.51.100.20", "2001:db8::20"}, got.Expected, state)
		got = s.pointAt(site.Certificate{State: state, Addresses: []string{"198.51.100.20"}})
		assert.Nil(t, got.Expected, "resolves to a saved address: %s", state)
	}
	saved = nil
	assert.Nil(t, s.pointAt(site.Certificate{State: site.CertNotServed, Addresses: away}).Expected, "none saved compares with nothing")
	assert.Nil(t, (&Service{}).pointAt(site.Certificate{State: site.CertNotServed, Addresses: away}).Expected)
	assert.Equal(t, []string{}, CanonicalAddresses(nil))
}

// Decorate and Check again read the comparison as of the setting now, so a
// record stored before #3137 with an expected address loses it when issued.
func TestDecorateComparesWithTheAddressesNow(t *testing.T) {
	f := service(t, testNow.Add(90*24*time.Hour))
	f.store.certs["new.example.com"] = &site.Certificate{State: site.CertNotServed, Addresses: []string{"203.0.113.9"}, CheckedAt: testNow}
	f.store.certs["www.example.org"] = &site.Certificate{
		State: site.CertIssued, Addresses: []string{"203.0.113.10"}, Expected: []string{"198.51.100.4"},
		NotAfter: new(testNow.Add(90 * 24 * time.Hour)), CheckedAt: testNow,
	}
	domains := []site.Domain{{Hostname: "new.example.com"}, {Hostname: "www.example.org"}}
	got := f.svc.Decorate(context.Background(), domains)
	assert.Nil(t, got[0].Certificate.Expected, "no addresses saved")
	assert.Nil(t, got[1].Certificate.Expected)
	f.svc.Addresses = func() []string { return []string{"198.51.100.20"} }
	got = f.svc.Decorate(context.Background(), domains)
	assert.Equal(t, []string{"198.51.100.20"}, got[0].Certificate.Expected)
	assert.Nil(t, got[1].Certificate.Expected, "an issued certificate proves where it is served")
	assert.WithinDuration(t, time.Now(), (&Service{}).now(), time.Minute)
	assert.Equal(t, time.UTC, (&Service{}).now().Location(), "a check answers checked_at as a read does")
	local := time.Date(2026, 12, 16, 16, 18, 49, 0, time.FixedZone("PST", -8*3600))
	assert.Equal(t, "2026-12-17T00:18:49Z", (&Service{Now: func() time.Time { return local }}).now().Format(time.RFC3339))
	fine := time.Date(2026, 12, 17, 4, 44, 35, 569688609, time.UTC)
	assert.Equal(t, "2026-12-17T04:44:35.569689Z", (&Service{Now: func() time.Time { return fine }}).now().Format(time.RFC3339Nano),
		"to the microsecond, rounded as the database stores it")
}

// The schedule runs on the replica that takes the lock, and is skipped on the
// others.
func TestPassTakesTheLock(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	f := service(t, testNow.Add(90*24*time.Hour))
	s, store := f.svc, f.store
	s.DB = db
	store.due = []string{"www.example.org"}

	mock.ExpectQuery("SELECT pg_try_advisory_lock").WithArgs(int64(LockKey)).WillReturnRows(sqlmock.NewRows([]string{"got"}).AddRow(true))
	mock.ExpectExec("SELECT pg_advisory_unlock").WithArgs(int64(LockKey)).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, s.lockedPass(context.Background()))
	assert.NotNil(t, store.certs["www.example.org"])

	mock.ExpectQuery("SELECT pg_try_advisory_lock").WillReturnRows(sqlmock.NewRows([]string{"got"}).AddRow(false))
	require.ErrorIs(t, s.lockedPass(context.Background()), bgloop.ErrSkipped)

	mock.ExpectQuery("SELECT pg_try_advisory_lock").WillReturnError(errStore)
	require.ErrorContains(t, s.lockedPass(context.Background()), "site certificates")

	// Run stops when it is told to.
	stop := make(chan struct{})
	close(stop)
	mock.ExpectQuery("SELECT pg_try_advisory_lock").WillReturnRows(sqlmock.NewRows([]string{"got"}).AddRow(false))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Run(ctx, stop)
}

// A plain dial reaches what it is pointed at.
func TestDialPlain(t *testing.T) {
	ca := newCA(t, []string{"www.example.org"}, testNow.Add(time.Hour))
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{ca.cert}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	conn, err := (&Checker{}).dial(context.Background(), ln.Addr().String())
	require.NoError(t, err)
	_ = conn.Close()
}
