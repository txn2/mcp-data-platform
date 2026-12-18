package sitecert

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

const (
	// RecheckEvery is how old a domain's last check is before the schedule
	// checks it again.
	RecheckEvery = 12 * time.Hour
	// passEvery is how often the schedule looks for domains due a check.
	passEvery = 10 * time.Minute
	// passBatch bounds the domains one pass checks, and parallel how many
	// at once.
	passBatch = 100
	parallel  = 8
	// LockKey is the advisory lock one replica runs the schedule under.
	LockKey = 4713210431
	// addTimeout bounds the check made when a domain is added.
	addTimeout = 30 * time.Second
)

// Store is what the service reads and records.
type Store interface {
	Certificates(ctx context.Context, hosts []string) (map[string]*site.Certificate, error)
	PutCertificate(ctx context.Context, host string, c site.Certificate) error
	DueCertificates(ctx context.Context, cutoff time.Time, limit int) ([]string, error)
	ClaimCertificateWarning(ctx context.Context, host string, notAfter time.Time, days int) (bool, error)
	Domain(ctx context.Context, hostname string) (*site.Domain, error)
	Get(ctx context.Context, id string) (*site.Site, error)
	Grants(ctx context.Context, siteID string) ([]site.Grant, error)
}

// Notifier queues one notification to a person.
type Notifier interface {
	Notify(ctx context.Context, recipient, category string, p notification.Payload) (bool, error)
}

// Service checks domains and answers what they serve.
type Service struct {
	Store   Store
	Checker *Checker
	// DB holds the schedule's lock; nil runs no schedule.
	DB *sql.DB
	// Notifier tells a site's managers of a certificate nearing expiry; nil
	// tells no one.
	Notifier Notifier
	// Addresses is the deployment's Domain addresses setting (#3137): the
	// IPv4 and IPv6 addresses site domains point at. A domain that is not
	// served is compared with them; nil, or none saved, compares with
	// nothing. The portal's own hostname is never taken for them: site
	// domains can be served from another ingress than the portal.
	Addresses func() []string
	// BaseURL is the portal's public address, for the notice's link.
	BaseURL string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// now is in UTC, as every stored read is, so a check's answer and the next
// read of it name the same instant the same way.
func (s *Service) now() time.Time {
	at := time.Now()
	if s.Now != nil {
		at = s.Now()
	}
	// In UTC and to the microsecond, rounded as the database stores it, so a
	// check answers checked_at as a later read of it does.
	return at.UTC().Round(time.Microsecond)
}

// Decorate attaches each domain's certificate, as of now. A domain never
// checked is left without one: it waits for its first check.
func (s *Service) Decorate(ctx context.Context, domains []site.Domain) []site.Domain {
	if s == nil || len(domains) == 0 {
		return domains
	}
	hosts := make([]string, len(domains))
	for i, d := range domains {
		hosts[i] = d.Hostname
	}
	certs, err := s.Store.Certificates(ctx, hosts)
	if err != nil {
		slog.WarnContext(ctx, "sites: reading domain certificates", "error", logsan.SanitizeForLog(err.Error()))
		return domains
	}
	out := slices.Clone(domains)
	now := s.now()
	for i := range out {
		if c, ok := certs[out[i].Hostname]; ok {
			read := s.pointAt(c.Read(now))
			out[i].Certificate = &read
		}
	}
	return out
}

// CheckResult is the answer to "Check again": the certificate as read, and
// when another check may be asked for when this one was answered from the
// last.
type CheckResult struct {
	Hostname    string            `json:"hostname"`
	Certificate *site.Certificate `json:"certificate"`
	// Checked is false when the last check was asked for less than a minute
	// ago: the last result is answered, and NextCheckAt says when another
	// is taken.
	Checked     bool       `json:"checked"`
	NextCheckAt *time.Time `json:"next_check_at,omitempty"`
}

// CheckAgain checks host now, for a person who asked. A second request
// within site.CertRecheckAfter of the last answers the last result.
func (s *Service) CheckAgain(ctx context.Context, host string) (*CheckResult, error) {
	prev, err := s.prev(ctx, host)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if prev != nil && prev.RequestedAt != nil && now.Sub(*prev.RequestedAt) < site.CertRecheckAfter {
		next := prev.RequestedAt.Add(site.CertRecheckAfter)
		read := s.pointAt(prev.Read(now))
		return &CheckResult{Hostname: host, Certificate: &read, NextCheckAt: &next}, nil
	}
	c, err := s.check(ctx, host, prev, &now)
	if err != nil {
		return nil, err
	}
	return &CheckResult{Hostname: host, Certificate: c, Checked: true}, nil
}

// CheckSoon checks host in the background when it is a domain: one just
// added, or whose route changed. A site's name, which the same hook is given
// when a release moves, is not a domain and is not looked up.
func (s *Service) CheckSoon(host string) {
	if s == nil || host == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), addTimeout)
	go func() {
		defer cancel()
		if _, err := s.Store.Domain(ctx, host); err != nil {
			return
		}
		if _, err := s.check(ctx, host, nil, nil); err != nil {
			slog.WarnContext(ctx, "sites: checking a changed domain's certificate", // #nosec G706 -- values sanitized
				"hostname", logsan.SanitizeForLog(host), "error", logsan.SanitizeForLog(err.Error()))
		}
	}()
}

// prev is host's last read, nil when it was never checked.
func (s *Service) prev(ctx context.Context, host string) (*site.Certificate, error) {
	certs, err := s.Store.Certificates(ctx, []string{host})
	if err != nil {
		return nil, fmt.Errorf("reading the certificate of %s: %w", host, err)
	}
	return certs[host], nil
}

// check checks host, records it and sends the expiry notice it is owed.
// requested is when a person asked, nil for the schedule.
func (s *Service) check(ctx context.Context, host string, prev *site.Certificate, requested *time.Time) (*site.Certificate, error) {
	c := s.Checker.Check(ctx, host, prev, s.now())
	c.RequestedAt = requested
	if err := s.Store.PutCertificate(ctx, host, c); err != nil {
		return nil, fmt.Errorf("recording the certificate of %s: %w", host, err)
	}
	read := s.pointAt(c.Read(s.now()))
	s.warn(ctx, host, read)
	return &read, nil
}

// pointAt is c with Expected set to the Domain addresses when it should say
// where the domain ought to point (#3137): only for a domain that serves no
// certificate of its own or an expired one, only when addresses are saved,
// and only when the name resolves to none of them. A certificate that is
// issued or expiring was read at the address the name resolves to, which
// proves the platform serves it there, so it never carries the comparison.
func (s *Service) pointAt(c site.Certificate) site.Certificate {
	c.Expected = nil
	if c.State != site.CertNotServed && c.State != site.CertExpired {
		return c
	}
	addrs := s.addresses()
	if len(addrs) == 0 || overlaps(c.Addresses, addrs) {
		return c
	}
	c.Expected = addrs
	return c
}

// addresses is the Domain addresses in force, each in its canonical form,
// sorted; a value that is not an address is skipped.
func (s *Service) addresses() []string {
	if s.Addresses == nil {
		return nil
	}
	return CanonicalAddresses(s.Addresses())
}

// CanonicalAddresses is each IP address in list in its canonical form
// (2001:db8::20, not 2001:0db8:0:0:0:0:0:20), sorted, each once; anything
// that is not an address is left out.
func CanonicalAddresses(list []string) []string {
	out := []string{}
	for _, v := range list {
		a, err := netip.ParseAddr(strings.TrimSpace(v))
		if err != nil {
			continue
		}
		if s := a.Unmap().String(); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return out
}

// Run checks every domain due a check until ctx ends or stop is closed; a nil
// service checks none.
func (s *Service) Run(ctx context.Context, stop <-chan struct{}) {
	if s == nil {
		return
	}
	bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameSiteCertificates, Every: passEvery, Immediate: true, Stop: stop, Body: s.lockedPass})
}

// lockedPass is one pass, on one replica at a time.
func (s *Service) lockedPass(ctx context.Context) error {
	release, ok, err := advisorylock.Try(ctx, s.DB, advisorylock.ID(LockKey))
	if err != nil {
		return fmt.Errorf("site certificates: %w", err)
	}
	if !ok {
		return bgloop.ErrSkipped
	}
	defer release()
	return s.Pass(ctx)
}

// Pass checks the domains whose last check is older than RecheckEvery.
func (s *Service) Pass(ctx context.Context) error {
	due, err := s.Store.DueCertificates(ctx, s.now().Add(-RecheckEvery), passBatch)
	if err != nil {
		return err //nolint:wrapcheck // the store names the step
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)
	for _, host := range due {
		g.Go(func() error {
			prev, err := s.prev(gctx, host)
			if err == nil {
				_, err = s.check(gctx, host, prev, nil)
			}
			if err != nil {
				slog.WarnContext(gctx, "sites: checking a domain's certificate", // #nosec G706 -- values sanitized
					"hostname", logsan.SanitizeForLog(host), "error", logsan.SanitizeForLog(err.Error()))
			}
			return nil
		})
	}
	return g.Wait() //nolint:wrapcheck // each check logs its own
}

// warnDays is the notice c is owed, 0 for none: 14 days before expiry, then
// 3. Nothing is owed for a domain not served or past expiry.
func warnDays(c site.Certificate) int {
	if c.State != site.CertExpiring || c.DaysLeft == nil {
		return 0
	}
	if *c.DaysLeft <= site.CertLastWarnDays {
		return site.CertLastWarnDays
	}
	return site.CertWarnDays
}

// warn tells the managers of host's site that its certificate nears expiry,
// once per notice: the store's claim lets one replica send it.
func (s *Service) warn(ctx context.Context, host string, c site.Certificate) {
	days := warnDays(c)
	if days == 0 || s.Notifier == nil {
		return
	}
	d, err := s.Store.Domain(ctx, host)
	if err != nil || d.SiteID == "" {
		return
	}
	st, err := s.Store.Get(ctx, d.SiteID)
	if err != nil {
		return
	}
	claimed, err := s.Store.ClaimCertificateWarning(ctx, host, *c.NotAfter, days)
	if err != nil || !claimed {
		return
	}
	p := s.notice(st, host, c)
	for _, to := range s.managers(ctx, st) {
		if _, err := s.Notifier.Notify(ctx, to, notification.CategoryAlert, p); err != nil {
			slog.WarnContext(ctx, "sites: certificate notice not queued", // #nosec G706 -- values sanitized
				"hostname", logsan.SanitizeForLog(host), "error", logsan.SanitizeForLog(err.Error()))
		}
	}
}

// notice is the expiry notice for host.
func (s *Service) notice(st *site.Site, host string, c site.Certificate) notification.Payload {
	title := fmt.Sprintf("A certificate on %s expires in %d days", st.Name, *c.DaysLeft)
	body := fmt.Sprintf("%s serves a certificate from %s that expires on %s.", host, cmpOr(c.Issuer, "an unnamed authority"),
		c.NotAfter.UTC().Format("Jan 2, 2006"))
	if c.LastError != "" {
		body += " The last check failed: " + c.LastError + "."
	}
	doc := notification.Document{Title: title, Body: body}
	if s.BaseURL != "" {
		doc.Link = strings.TrimRight(s.BaseURL, "/") + "/portal/sites/" + url.PathEscape(st.Name) + "/domains"
	}
	return notification.Payload{Kind: notification.KindAlert, ItemID: st.ID, ItemTitle: title, Link: doc.Link, Document: &doc}
}

// managers is the site's owner and everyone given manage on it by address,
// each once.
func (s *Service) managers(ctx context.Context, st *site.Site) []string {
	out := []string{}
	add := func(email string) {
		if email != "" && !slices.ContainsFunc(out, func(e string) bool { return strings.EqualFold(e, email) }) {
			out = append(out, email)
		}
	}
	add(st.OwnerEmail)
	grants, err := s.Store.Grants(ctx, st.ID)
	if err != nil {
		return out
	}
	for _, g := range grants {
		if g.Level == site.LevelManage {
			add(g.Email)
		}
	}
	return out
}

// Resolver is the system's resolver, which LookupNetIP answers on.
var _ Resolver = (*net.Resolver)(nil)
