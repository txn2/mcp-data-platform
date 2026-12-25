package settingchecks

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/platform/storagecap"
	"github.com/txn2/mcp-data-platform/internal/site/portalproof"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

type names map[string][]string

func (n names) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if host == "check.broken.example.org" {
		return nil, errors.New("read udp 10.0.0.53:53: i/o timeout")
	}
	found, ok := n[host]
	if !ok {
		return nil, &net.DNSError{IsNotFound: true}
	}
	out := []netip.Addr{}
	for _, a := range found {
		out = append(out, netip.MustParseAddr(a))
	}
	return out, nil
}

type trail struct{ got []middleware.AuditEvent }

func (l *trail) Log(_ context.Context, e middleware.AuditEvent) error {
	l.got = append(l.got, e)
	return nil
}

func served(t *testing.T) (func(method, path, body string) *httptest.ResponseRecorder, *trail, *Deps) {
	t.Helper()
	log := &trail{}
	d := &Deps{
		Wrap: func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Admin") == "" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				h.ServeHTTP(w, r)
			})
		},
		Actor: func(*http.Request) string { return "dana@example.com" },
		Trail: adminchange.Trail{Audit: log},
		Resolver: names{
			"portal.example.com": {"203.0.113.10"}, "check.pages.example.net": {"2001:db8::10", "203.0.113.10"}, "check.other.example.net": {"198.51.100.4"}, "check.edge.example.net": {"192.0.2.7"},
			"check.balanced.example.net": {"198.51.100.8"}, "check.uncertified.example.net": {"203.0.113.10"}, "check.quiet.example.net": {"203.0.113.10"},
		},
		Ask: func(_ context.Context, host string, portal []string) (portalproof.Outcome, error) {
			if len(portal) != 1 || portal[0] != "203.0.113.10" {
				return portalproof.Silent, errors.New("only the portal's own name says where the portal is")
			}
			switch host {
			case "check.pages.example.net", "check.balanced.example.net":
				return portalproof.This, nil
			case "check.edge.example.net":
				return portalproof.Another, nil
			case "check.uncertified.example.net":
				return portalproof.NoCertificate, errors.New("x509: certificate is valid for shop.example.com")
			}
			return portalproof.Silent, errors.New("dial tcp 203.0.113.10:443: i/o timeout")
		},
		PortalHost: "portal.example.com",
		Addresses:  func() []string { return []string{"192.0.2.7"} },
		Disks: func(_ context.Context, cfg storagecap.SeaweedFS) (storagecap.ClusterCapacity, error) {
			switch cfg.MasterURL {
			case "":
				return storagecap.ClusterCapacity{}, &storagecap.InvalidClusterError{Msg: "Type the address of the SeaweedFS master."}
			case "http://gone:9333":
				return storagecap.ClusterCapacity{}, errors.New("dial tcp 10.1.2.3:9333: refused")
			}
			return storagecap.ClusterCapacity{Total: 5, Free: 3, Servers: 4}, nil
		},
		Buckets: func(_ context.Context, connection string) ([]string, error) {
			if connection == "gone" {
				return nil, errors.New("AccessDenied for key AKIAEXAMPLE")
			}
			if connection == "never" {
				return nil, fmt.Errorf("listing: %w", ErrNoConnection)
			}
			return []string{"tiles", "files"}, nil
		},
		Chats: func(_ context.Context, kind, connection string) ([]notification.ChatTarget, error) {
			if connection == "gone" {
				return nil, errors.New("GET https://slack.example.com: invalid_auth xoxb-example")
			}
			if connection == "never" {
				return nil, fmt.Errorf("listing: %w", ErrNoConnection)
			}
			return []notification.ChatTarget{{ID: "C1", Name: kind + "-ops"}}, nil
		},
		WouldPrune: func(_ context.Context, keep int) (int, int, error) { return 212 - keep, 14, nil },
	}
	mux := http.NewServeMux()
	Mount(mux, *d)
	return func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, settings+path, strings.NewReader(body))
		r.Header.Set("X-Admin", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}, log, d
}

func TestADomainIsComparedWithThePortal(t *testing.T) {
	ask, log, _ := served(t)
	for domain, want := range map[string]string{
		"Pages.example.net.":      `{"domain":"pages.example.net","state":"here","addresses":["2001:db8::10","203.0.113.10"],"portal":["192.0.2.7","203.0.113.10"],"says":"Addresses under it lead to this portal."}`,
		"edge.example.net":        `{"domain":"edge.example.net","state":"another","addresses":["192.0.2.7"],"portal":["192.0.2.7","203.0.113.10"],"says":"Something else answers at addresses under it, although they lead to the address of this portal. It is another portal, or a server in front of this one that does not pass on this domain yet."}`,
		"balanced.example.net":    `{"domain":"balanced.example.net","state":"here","addresses":["198.51.100.8"],"portal":["192.0.2.7","203.0.113.10"],"says":"Addresses under it lead to this portal."}`,
		"uncertified.example.net": `{"domain":"uncertified.example.net","state":"unconfirmed","addresses":["203.0.113.10"],"portal":["192.0.2.7","203.0.113.10"],"says":"Addresses under it lead to the address of this portal. Whether it is this portal that answers could not be checked, because there is no valid certificate for *.uncertified.example.net yet."}`,
		"quiet.example.net":       `{"domain":"quiet.example.net","state":"unconfirmed","addresses":["203.0.113.10"],"portal":["192.0.2.7","203.0.113.10"],"says":"Addresses under it lead to the address of this portal. Whether it is this portal that answers could not be checked, because nothing answered. Open an address under it to see."}`,
		"other.example.net":       `{"domain":"other.example.net","state":"elsewhere","addresses":["198.51.100.4"],"portal":["192.0.2.7","203.0.113.10"],"says":"Addresses under it lead somewhere else, to 198.51.100.4."}`,
		"new.example.net":         `{"domain":"new.example.net","state":"nowhere","addresses":[],"portal":["192.0.2.7","203.0.113.10"],"says":"Addresses under it lead nowhere yet. Add a record for *.new.example.net where the domain is managed."}`,
	} {
		w := ask(http.MethodPost, "sites/check-domain", `{"domain":"`+domain+`"}`)
		require.Equal(t, http.StatusOK, w.Code, domain)
		assert.JSONEq(t, want, w.Body.String(), domain)
	}
	assert.Len(t, log.got, 7)
	assert.Equal(t, "dana@example.com", log.got[0].UserEmail)

	w := ask(http.MethodPost, "sites/check-domain", `{"domain":"example.com"}`)
	assert.Contains(t, w.Body.String(), `"state":"holds_portal"`)
	assert.Contains(t, w.Body.String(), "Pages there could read its sign-in.")
	for _, bad := range []string{`{"domain":"203.0.113.10"}`, `{"domain":""}`, `{"domain":"a b"}`, `{`, `{"other":1}`} {
		assert.Equal(t, http.StatusBadRequest, ask(http.MethodPost, "sites/check-domain", bad).Code, bad)
	}
	w = ask(http.MethodPost, "sites/check-domain", `{"domain":"broken.example.org"}`)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.NotContains(t, w.Body.String(), "10.0.0.53")
}

func TestTheDisksAreAskedWithoutSaving(t *testing.T) {
	ask, log, _ := served(t)
	w := ask(http.MethodPost, "storage/check-disks", `{"master_url":"http://disks:9333","volume_urls":[]}`)
	assert.JSONEq(t, `{"answers":true,"total_bytes":5,"used_bytes":0,"free_bytes":3,"servers":4,"unreached":[]}`, w.Body.String())
	w = ask(http.MethodPost, "storage/check-disks", `{"master_url":"http://gone:9333"}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"answers":false`)
	assert.NotContains(t, w.Body.String(), "10.1.2.3")
	require.Len(t, log.got, 2)
	assert.False(t, log.got[1].Success)
	assert.Equal(t, http.StatusBadRequest, ask(http.MethodPost, "storage/check-disks", `{}`).Code)
}

func TestTheChatChannelsOfABot(t *testing.T) {
	ask, log, _ := served(t)
	assert.JSONEq(t, `{"chats":[{"id":"C1","name":"slack-ops"}]}`, ask(http.MethodGet, "channels/chats?kind=slack&connection=bot", "").Body.String())
	for _, bad := range []string{"", "?kind=slack", "?kind=webhook&connection=bot", "?connection=bot"} {
		assert.Equal(t, http.StatusBadRequest, ask(http.MethodGet, "channels/chats"+bad, "").Code, bad)
	}
	w := ask(http.MethodGet, "channels/chats?kind=mattermost&connection=gone", "")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.NotContains(t, w.Body.String(), "xoxb")
	require.Len(t, log.got, 2)
}

func TestAConnectionThereIsNot(t *testing.T) {
	ask, _, _ := served(t)
	for path, want := range map[string]string{
		"channels/chats?kind=slack&connection=never": "There is no API connection “never”.",
		"maps/buckets?connection=never":              "There is no storage connection “never”.",
	} {
		w := ask(http.MethodGet, path, "")
		assert.Equal(t, http.StatusBadRequest, w.Code, path)
		assert.Contains(t, w.Body.String(), want)
	}
}

func TestBucketsAndReleases(t *testing.T) {
	ask, _, _ := served(t)
	assert.JSONEq(t, `{"buckets":["files","tiles"]}`, ask(http.MethodGet, "maps/buckets?connection=lake", "").Body.String())
	assert.Equal(t, http.StatusBadRequest, ask(http.MethodGet, "maps/buckets", "").Code)
	w := ask(http.MethodGet, "maps/buckets?connection=gone", "")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.NotContains(t, w.Body.String(), "AKIAEXAMPLE")

	assert.JSONEq(t, `{"releases":192,"sites":14}`, ask(http.MethodGet, "sites/keep-preview?keep=20", "").Body.String())
	for _, bad := range []string{"", "?keep=-1", "?keep=x", "?keep=100001"} {
		assert.Equal(t, http.StatusBadRequest, ask(http.MethodGet, "sites/keep-preview"+bad, "").Code, bad)
	}
}

// TestOnlyAdministratorsCheck: every route sits behind the wrap, and without
// one nothing is mounted.
func TestOnlyAdministratorsCheck(t *testing.T) {
	_, _, d := served(t)
	mux, open := http.NewServeMux(), http.NewServeMux()
	Mount(mux, *d)
	d.Wrap = nil
	Mount(open, *d)
	for _, route := range []string{"POST storage/check-disks", "GET maps/buckets", "GET channels/chats", "GET sites/keep-preview", "POST sites/check-domain"} {
		method, path, _ := strings.Cut(route, " ")
		r := httptest.NewRequestWithContext(t.Context(), method, settings+path, strings.NewReader("{}"))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		assert.Equal(t, http.StatusForbidden, w.Code, route)
		w = httptest.NewRecorder()
		open.ServeHTTP(w, r)
		assert.Equal(t, http.StatusNotFound, w.Code, route)
	}
}
