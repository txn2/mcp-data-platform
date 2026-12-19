package sitecert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/site"
)

var testNow = time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

// fakeResolver answers every name with addrs, or err.
type fakeResolver struct {
	addrs []netip.Addr
	err   error
	calls atomic.Int32
}

func (f *fakeResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	f.calls.Add(1)
	return f.addrs, f.err
}

func public(s ...string) *fakeResolver {
	r := &fakeResolver{}
	for _, a := range s {
		r.addrs = append(r.addrs, netip.MustParseAddr(a))
	}
	return r
}

// testCA is a certificate authority and a server certificate it signed.
type testCA struct {
	pool *x509.CertPool
	cert tls.Certificate
}

func newCA(t *testing.T, names []string, notAfter time.Time) testCA {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{Organization: []string{"Acme Test CA"}, CommonName: "Acme R1"},
		NotBefore: testNow.Add(-time.Hour), NotAfter: testNow.Add(365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	require.NoError(t, err)
	ca, err := x509.ParseCertificate(caDER)
	require.NoError(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: names[0]}, DNSNames: names,
		NotBefore: testNow.Add(-time.Hour), NotAfter: notAfter, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, ca, &key.PublicKey, caKey)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	return testCA{pool: pool, cert: tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: key}}
}

// tlsServer serves cert on a loopback port; the checker reaches it through a
// dial that ignores the public address it was given, and counts the dials.
func tlsServer(t *testing.T, cert tls.Certificate) (dial func(context.Context, string, string) (net.Conn, error), dials *atomic.Int32) {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				if tc, ok := conn.(*tls.Conn); ok {
					_ = tc.HandshakeContext(context.Background())
				}
				_ = conn.Close()
			}()
		}
	}()
	dials = &atomic.Int32{}
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		dials.Add(1)
		var d net.Dialer
		return d.DialContext(ctx, network, ln.Addr().String())
	}, dials
}

func TestCheckIssued(t *testing.T) {
	ca := newCA(t, []string{"shop.example.com"}, testNow.Add(90*24*time.Hour))
	dial, dials := tlsServer(t, ca.cert)
	c := &Checker{Resolver: public("203.0.113.10"), Dial: dial, Roots: ca.pool}
	got := c.Check(context.Background(), "shop.example.com", nil, testNow)
	assert.Equal(t, site.CertIssued, got.State)
	assert.Equal(t, "Acme Test CA (Acme R1)", got.Issuer)
	assert.Empty(t, got.LastError)
	assert.Equal(t, []string{"203.0.113.10"}, got.Addresses)
	assert.Nil(t, got.Expected, "the check itself never compares addresses (#3137)")
	assert.Equal(t, int32(1), dials.Load())
	read := got.Read(testNow)
	assert.Equal(t, 90, *read.DaysLeft)
}

// A name that resolves into a range the deployment refuses gets no connection,
// and the domain says so without the range (#3181).
func TestCheckDenied(t *testing.T) {
	require.NoError(t, egressguard.Configure(egressguard.Config{DenyCIDRs: []string{"203.0.113.0/24"}}))
	t.Cleanup(func() { require.NoError(t, egressguard.Configure(egressguard.Config{})) })
	dial, dials := tlsServer(t, newCA(t, []string{"shop.example.com"}, testNow.Add(90*24*time.Hour)).cert)
	c := &Checker{Resolver: public("198.51.100.4", "203.0.113.10"), Dial: dial}
	got := c.Check(t.Context(), "shop.example.com", nil, testNow)
	assert.Equal(t, site.CertNotServed, got.State)
	assert.Equal(t, "refusing to connect to shop.example.com: address range refused by this deployment", got.LastError)
	assert.Zero(t, dials.Load())
}

func TestCheckExpiringAndExpired(t *testing.T) {
	ca := newCA(t, []string{"www.example.org"}, testNow.Add(6*24*time.Hour+time.Hour))
	dial, _ := tlsServer(t, ca.cert)
	c := &Checker{Resolver: public("203.0.113.10"), Dial: dial, Roots: ca.pool}
	got := c.Check(context.Background(), "www.example.org", nil, testNow)
	assert.Equal(t, site.CertExpiring, got.State)
	assert.Equal(t, 6, *got.Read(testNow).DaysLeft)

	later := testNow.Add(10 * 24 * time.Hour)
	got = c.Check(context.Background(), "www.example.org", nil, later)
	assert.Equal(t, site.CertExpired, got.State)
	assert.Contains(t, got.LastError, "expired on")
}

func TestCheckUntrustedAndWrongName(t *testing.T) {
	ca := newCA(t, []string{"shop.example.com"}, testNow.Add(90*24*time.Hour))
	dial, _ := tlsServer(t, ca.cert)
	c := &Checker{Resolver: public("203.0.113.10"), Dial: dial, Roots: x509.NewCertPool()}
	got := c.Check(context.Background(), "shop.example.com", nil, testNow)
	assert.Equal(t, site.CertIssued, got.State)
	assert.Equal(t, "the certificate is not signed by a trusted authority", got.LastError)

	// Another name's certificate: the domain is not yet served; where it
	// resolves is kept, and the comparison is the read's (Service.pointAt).
	got = c.Check(context.Background(), "new.example.com", nil, testNow)
	assert.Equal(t, site.CertNotServed, got.State)
	assert.Equal(t, "the certificate served is for shop.example.com, not new.example.com", got.LastError)
	assert.Equal(t, []string{"203.0.113.10"}, got.Addresses)
	assert.Nil(t, got.Expected)
	assert.Empty(t, got.Issuer)
}

// A name resolving to a private, loopback or link-local address, or an
// internal name, gets no connection (#3114's threat model).
func TestCheckNeverConnectsToAPrivateAddress(t *testing.T) {
	ca := newCA(t, []string{"intranet.example.com"}, testNow.Add(90*24*time.Hour))
	dial, dials := tlsServer(t, ca.cert)
	for _, addrs := range [][]string{{"10.0.4.12"}, {"127.0.0.1"}, {"169.254.169.254"}, {"::1"}, {"203.0.113.10", "192.168.1.5"}, {"100.64.0.1"}} {
		c := &Checker{Resolver: public(addrs...), Dial: dial, Roots: ca.pool}
		got := c.Check(context.Background(), "intranet.example.com", nil, testNow)
		assert.Equal(t, site.CertPrivate, got.State, addrs)
		assert.NotEmpty(t, got.Addresses)
	}
	r := public("203.0.113.10")
	got := (&Checker{Resolver: r, Dial: dial}).Check(context.Background(), "issue3114.localhost", nil, testNow)
	assert.Equal(t, site.CertPrivate, got.State)
	assert.Equal(t, int32(0), r.calls.Load(), "an internal name is not even resolved")
	assert.Equal(t, int32(0), dials.Load(), "no connection was made")
}

func TestCheckUnreachable(t *testing.T) {
	notAfter := testNow.Add(5 * 24 * time.Hour)
	prev := &site.Certificate{State: site.CertExpiring, Issuer: "Let's Encrypt (R10)", NotAfter: &notAfter}

	gone := &fakeResolver{err: &net.DNSError{Err: "no such host", Name: "x", Server: "10.0.0.10:53", IsNotFound: true}}
	got := (&Checker{Resolver: gone}).Check(context.Background(), "shop.example.com", nil, testNow)
	assert.Equal(t, site.CertNotServed, got.State)
	assert.Equal(t, "the name does not resolve", got.LastError, "the resolver's own address is not repeated")

	got = (&Checker{Resolver: &fakeResolver{err: errors.New("lookup on 10.0.0.10:53: timeout")}}).Check(context.Background(), "shop.example.com", prev, testNow)
	assert.Equal(t, "the name could not be resolved", got.LastError)
	assert.Equal(t, site.CertExpiring, got.State, "the certificate read before is kept beside the error")
	assert.Equal(t, "Let's Encrypt (R10)", got.Issuer)

	refuse := func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("dial tcp 10.1.2.3:4->203.0.113.10:443: refused")
	}
	got = (&Checker{Resolver: public("203.0.113.10"), Dial: refuse}).Check(context.Background(), "shop.example.com", nil, testNow)
	assert.Equal(t, "nothing answered on port 443", got.LastError)

	// A server that answers without TLS.
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("HTTP/1.0 400 Bad Request\r\n\r\n"))
			_ = conn.Close()
		}
	}()
	plain := func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, ln.Addr().String())
	}
	got = (&Checker{Resolver: public("203.0.113.10"), Dial: plain, Timeout: 5 * time.Second}).Check(context.Background(), "shop.example.com", nil, testNow)
	assert.Equal(t, site.CertNotServed, got.State)
	assert.Equal(t, "the TLS handshake failed", got.LastError)
}

func TestHelpers(t *testing.T) {
	assert.Equal(t, "the TLS handshake was refused: tls: unrecognized name", handshakeError(errors.New("remote error: tls: unrecognized name")).Error())
	many := &x509.Certificate{DNSNames: []string{"a.example.com", "b.example.com", "c.example.com", "d.example.com"}}
	assert.Equal(t, "a.example.com, b.example.com, c.example.com and 1 more", namesOf(many))
	assert.Equal(t, "no name", namesOf(&x509.Certificate{}))
	assert.Equal(t, "cn.example.com", namesOf(&x509.Certificate{Subject: pkix.Name{CommonName: "cn.example.com"}}))
	assert.Equal(t, "R3", issuerOf(&x509.Certificate{Issuer: pkix.Name{CommonName: "R3"}}))
	assert.Equal(t, "Org", issuerOf(&x509.Certificate{Issuer: pkix.Name{Organization: []string{"Org"}, CommonName: "Org"}}))
	assert.Equal(t, "the certificate is not trusted", verifyError(errors.New("x"), testNow.Add(time.Hour), testNow))
	assert.Equal(t, checkTimeout, (&Checker{}).timeout())
	assert.NotNil(t, (&Checker{}).resolver())
	assert.Equal(t, "b", cmpOr("", "b"))
}

func TestCertificateRead(t *testing.T) {
	notAfter := testNow.Add(20 * 24 * time.Hour)
	c := site.Certificate{State: site.CertIssued, NotAfter: &notAfter}
	assert.Equal(t, site.CertIssued, c.Read(testNow).State)
	assert.Equal(t, site.CertExpiring, c.Read(testNow.Add(7*24*time.Hour)).State, "a read between checks follows the clock")
	assert.Equal(t, []string{}, c.Read(testNow).Addresses)
	ns := site.Certificate{State: site.CertNotServed, NotAfter: &notAfter}
	assert.Nil(t, ns.Read(testNow).DaysLeft)
}
