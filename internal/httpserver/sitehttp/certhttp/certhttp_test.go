package certhttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecert"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

var errGone = errors.New("this domain does not exist")

type privateNames struct{}

func (privateNames) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("10.0.4.12")}, nil
}

// store holds one site with one domain, and the checks recorded.
type store struct {
	site.Store
	certs map[string]*site.Certificate
}

func (*store) Domain(_ context.Context, host string) (*site.Domain, error) {
	if host != "www.example.org" {
		return nil, site.ErrNoDomain
	}
	return &site.Domain{Hostname: host, SiteID: "site_1", Environment: "prod"}, nil
}

func (*store) Get(context.Context, string) (*site.Site, error) {
	return &site.Site{ID: "site_1", Name: "acme-shop", OwnerEmail: "jane@example.com", Environments: []site.Environment{{Name: "prod"}}}, nil
}

func (*store) Grants(context.Context, string) ([]site.Grant, error) { return nil, nil }

func (s *store) Certificates(_ context.Context, hosts []string) (map[string]*site.Certificate, error) {
	out := map[string]*site.Certificate{}
	for _, h := range hosts {
		if c, ok := s.certs[h]; ok {
			out[h] = c
		}
	}
	return out, nil
}

func (s *store) PutCertificate(_ context.Context, host string, c site.Certificate) error {
	s.certs[host] = &c
	return nil
}

func (*store) DueCertificates(context.Context, time.Time, int) ([]string, error) { return nil, nil }

func (*store) ClaimCertificateWarning(context.Context, string, time.Time, int) (bool, error) {
	return false, nil
}

type recorded struct {
	command string
	err     error
}

func serve(t *testing.T, d Deps, email string) (*httptest.ResponseRecorder, *recorded) {
	t.Helper()
	rec := &recorded{}
	d.Who = func(_ http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool) {
		if email == "" {
			return teamhttp.Caller{}, r, false
		}
		return teamhttp.Caller{Actor: sitesvc.Actor{Email: email}, Record: func(_ context.Context, command string, _ map[string]any, err error) {
			rec.command, rec.err = command, err
		}}, r, true
	}
	d.Fail = func(w http.ResponseWriter, _ *http.Request, err error) {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, errGone) || errors.Is(err, site.ErrNoDomain) {
			status = http.StatusNotFound
		}
		w.WriteHeader(status)
	}
	mux := http.NewServeMux()
	Register(mux, d)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/portal/sites/acme-shop/domains/www.example.org/check", http.NoBody))
	return w, rec
}

// Check again checks a domain of the site for its owner and audits the call;
// a domain of another site, a deployment that reads no certificates and a
// person who may not edit the site are refused (#3114).
func TestCheck(t *testing.T) {
	st := &store{certs: map[string]*site.Certificate{}}
	d := Deps{
		Certificates: func() *sitecert.Service {
			return &sitecert.Service{Store: st, Checker: &sitecert.Checker{Resolver: privateNames{}}}
		},
		Service: &sitesvc.Service{Store: st},
		Belongs: func(context.Context, sitesvc.Actor, string, string) error { return nil },
	}
	w, rec := serve(t, d, "jane@example.com")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got sitecert.CheckResult
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.True(t, got.Checked)
	assert.Equal(t, site.CertPrivate, got.Certificate.State)
	assert.Equal(t, "domains", rec.command)
	require.NoError(t, rec.err)

	w, rec = serve(t, d, "joe@example.com")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	require.Error(t, rec.err, "someone who may not edit the site is refused, and the refusal audited")

	w, _ = serve(t, d, "")
	assert.Equal(t, http.StatusOK, w.Code, "Who answered the request itself")

	d.Belongs = func(context.Context, sitesvc.Actor, string, string) error { return errGone }
	w, _ = serve(t, d, "jane@example.com")
	assert.Equal(t, http.StatusNotFound, w.Code)

	d.Belongs, d.Certificates = func(context.Context, sitesvc.Actor, string, string) error { return nil }, func() *sitecert.Service { return nil }
	w, rec = serve(t, d, "jane@example.com")
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.ErrorIs(t, rec.err, errNone)
}

// SiteAccess opens every environment to joe, who manages nothing.
func (*store) SiteAccess(_ context.Context, _, _, email, _ string) (*site.Access, error) {
	return &site.Access{OwnerEmail: "jane@example.com", ByEmail: email == "joe@example.com"}, nil
}

func (*store) HeldLevel(context.Context, string, string) (string, error) { return "", nil }
