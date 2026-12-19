// Package sitecert reads the certificate each site domain serves (#3114): one
// TLS handshake to the name on port 443, with the name as SNI and no request
// sent, on add, every 12 hours and when someone asks. A name that resolves to
// a private, loopback or link-local address, or is an internal name, gets no
// connection at all, so the check cannot be pointed at an internal host; nor
// does one that resolves into a range the deployment refuses (#3181).
package sitecert

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/site"
)

// httpsPort is the one port the check connects to.
const httpsPort = "443"

// checkTimeout bounds one check: resolution, connection and handshake.
const checkTimeout = 10 * time.Second

// maxNamesShown bounds the names of a wrong certificate an error repeats.
const maxNamesShown = 3

// Resolver resolves a name; net.Resolver is one.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Checker makes one check.
type Checker struct {
	// Resolver is nil for the system's.
	Resolver Resolver
	// Dial is nil for a plain TCP dial.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Roots is nil for the system's trusted authorities.
	Roots *x509.CertPool
	// Port is the port connected to, httpsPort when empty; tests set it.
	Port string
	// Timeout bounds one check; zero is checkTimeout.
	Timeout time.Duration
}

// Check reads the certificate host serves at now. prev is the last read: when
// the name cannot be reached, the certificate it read is kept beside the
// error. Where the name should point is not the check's: it is compared when
// the certificate is read (Service.pointAt, #3137).
func (c *Checker) Check(ctx context.Context, host string, prev *site.Certificate, now time.Time) site.Certificate {
	out := site.Certificate{Addresses: []string{}, CheckedAt: now}
	if egressguard.InternalName(host) {
		out.State = site.CertPrivate
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout())
	defer cancel()
	addrs, err := c.resolver().LookupNetIP(ctx, "ip", host)
	if err != nil {
		return unreachable(out, prev, resolveError(err))
	}
	slices.SortFunc(addrs, func(a, b netip.Addr) int { return a.Compare(b) })
	for _, a := range addrs {
		out.Addresses = append(out.Addresses, a.Unmap().String())
	}
	if private(addrs) {
		// No connection is made to a name with any private answer.
		out.State = site.CertPrivate
		return out
	}
	for _, a := range addrs {
		if err := egressguard.RefuseDenied(host, a); err != nil {
			outbound.RecordBlocked(ctx, outbound.KindSite, host, egressguard.ClassDenied)
			return unreachable(out, prev, err.Error())
		}
	}
	certs, err := c.handshake(ctx, host, addrs, now)
	if err != nil {
		return unreachable(out, prev, err.Error())
	}
	return judge(out, host, certs, c.Roots, now)
}

func (c *Checker) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return checkTimeout
}

func (c *Checker) resolver() Resolver {
	if c.Resolver != nil {
		return c.Resolver
	}
	return net.DefaultResolver
}

// private reports whether any address is not a public destination.
func private(addrs []netip.Addr) bool {
	return slices.ContainsFunc(addrs, func(a netip.Addr) bool { return egressguard.Classify(a) != "" })
}

// overlaps reports whether a and b share an address.
func overlaps(a, b []string) bool {
	return slices.ContainsFunc(a, func(x string) bool { return slices.Contains(b, x) })
}

// resolveError says why the name did not resolve, without the resolver's own
// address, which a DNS error names.
func resolveError(err error) string {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return "the name does not resolve"
	}
	return "the name could not be resolved"
}

// handshake connects to the first address that answers on the port and makes
// a verified TLS handshake with host as the server name, returning the
// certificates it was shown. A certificate that fails verification ends the
// handshake, and the certificates the failure carries are returned so judge
// can say why it fails. Nothing is sent after the handshake. Its errors name
// no local address.
func (c *Checker) handshake(ctx context.Context, host string, addrs []netip.Addr, now time.Time) ([]*x509.Certificate, error) {
	port := cmpOr(c.Port, httpsPort)
	var conn net.Conn
	for _, a := range addrs {
		var err error
		if conn, err = c.dial(ctx, net.JoinHostPort(a.Unmap().String(), port)); err == nil {
			break
		}
	}
	if conn == nil {
		return nil, errors.New("nothing answered on port 443")
	}
	defer func() { _ = conn.Close() }()
	tc := tls.Client(conn, &tls.Config{
		ServerName: host,
		RootCAs:    c.Roots,
		Time:       func() time.Time { return now },
		MinVersion: tls.VersionTLS12,
	})
	if err := tc.HandshakeContext(ctx); err != nil {
		var unverified *tls.CertificateVerificationError
		if errors.As(err, &unverified) && len(unverified.UnverifiedCertificates) > 0 {
			return unverified.UnverifiedCertificates, nil
		}
		return nil, handshakeError(err)
	}
	certs := tc.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil, errors.New("the server sent no certificate")
	}
	return certs, nil
}

func (c *Checker) dial(ctx context.Context, addr string) (net.Conn, error) {
	if c.Dial != nil {
		return c.Dial(ctx, "tcp", addr)
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr) //nolint:wrapcheck // replaced by a fixed sentence
}

// handshakeError is a failed handshake in words that name no local address:
// the server's own alert when it sent one.
func handshakeError(err error) error {
	if msg := err.Error(); strings.HasPrefix(msg, "remote error: ") {
		return fmt.Errorf("the TLS handshake was refused: %s", strings.TrimPrefix(msg, "remote error: "))
	}
	return errors.New("the TLS handshake failed")
}

// unreachable is a check that read no certificate: the one read before is
// kept, with why this check could not read it.
func unreachable(out site.Certificate, prev *site.Certificate, why string) site.Certificate {
	out.LastError = why
	if prev != nil && prev.NotAfter != nil && prev.State != site.CertNotServed && prev.State != site.CertPrivate {
		out.Issuer, out.NotAfter = prev.Issuer, prev.NotAfter
		out.State = site.StateAt(*prev.NotAfter, out.CheckedAt)
		return out
	}
	out.State = site.CertNotServed
	return out
}

// judge is the state of the certificates a handshake showed: not served when
// they are another name's, else issued, expiring or expired, with why a
// certificate that fails verification fails it.
func judge(out site.Certificate, host string, certs []*x509.Certificate, roots *x509.CertPool, now time.Time) site.Certificate {
	leaf := certs[0]
	if err := leaf.VerifyHostname(host); err != nil {
		out.State = site.CertNotServed
		out.LastError = fmt.Sprintf("the certificate served is for %s, not %s", namesOf(leaf), host)
		return out
	}
	notAfter := leaf.NotAfter.UTC()
	out.Issuer, out.NotAfter = issuerOf(leaf), &notAfter
	out.State = site.StateAt(notAfter, now)
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots, Intermediates: inter, CurrentTime: now}); err != nil {
		out.LastError = verifyError(err, notAfter, now)
	}
	return out
}

// verifyError says why a certificate for the name is not trusted.
func verifyError(err error, notAfter, now time.Time) string {
	var unknown x509.UnknownAuthorityError
	switch {
	case !now.Before(notAfter):
		return "the certificate expired on " + notAfter.Format(time.DateOnly)
	case errors.As(err, &unknown):
		return "the certificate is not signed by a trusted authority"
	default:
		return "the certificate is not trusted"
	}
}

// issuerOf names the issuer as its organization and common name.
func issuerOf(c *x509.Certificate) string {
	org := ""
	if len(c.Issuer.Organization) > 0 {
		org = c.Issuer.Organization[0]
	}
	switch cn := c.Issuer.CommonName; {
	case org != "" && cn != "" && cn != org:
		return org + " (" + cn + ")"
	case org != "":
		return org
	default:
		return cn
	}
}

// namesOf is the names a certificate covers, the first few.
func namesOf(c *x509.Certificate) string {
	names := c.DNSNames
	if len(names) == 0 && c.Subject.CommonName != "" {
		names = []string{c.Subject.CommonName}
	}
	if len(names) == 0 {
		return "no name"
	}
	if len(names) > maxNamesShown {
		return strings.Join(names[:maxNamesShown], ", ") + fmt.Sprintf(" and %d more", len(names)-maxNamesShown)
	}
	return strings.Join(names, ", ")
}

// cmpOr is a when it is not empty, else b.
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
