// Package siteconfig is the sites: configuration section (#2517, #2518).
package siteconfig

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// Publishing's defaults.
const (
	DefaultMaxFiles        = 20000
	DefaultMaxFileBytes    = int64(64 << 20)
	DefaultMaxReleaseBytes = int64(2 << 30)
	DefaultCrawlPages      = 2000
	DefaultCrawlBytes      = int64(512 << 20)
	DefaultMemoryCache     = int64(256 << 20)
	DefaultDiskCache       = int64(2 << 30)
	// DefaultMaxConcurrent and DefaultMaxConcurrentPerSite bound the site
	// requests a replica works on at once (#2965).
	DefaultMaxConcurrent        = 1024
	DefaultMaxConcurrentPerSite = 256
	// DefaultKeepReleases is how many releases each environment keeps when
	// neither it nor the deployment says otherwise (#2602).
	DefaultKeepReleases = 50
	// DefaultOrphanGrace is how old an object no release names must be before
	// a sweep deletes it: past the longest a publish can take between storing
	// a file and recording its release.
	DefaultOrphanGrace = 24 * time.Hour
	// DefaultSweepEvery is how often the release sweep runs.
	DefaultSweepEvery = 24 * time.Hour
	// MaxDNSInstructions bounds the DNS instructions, in characters (#3045):
	// every add_domain answer carries them.
	MaxDNSInstructions = 4000
	// MaxKeepReleases bounds a limit: past it, keep every release with 0.
	MaxKeepReleases = 100000
)

// The release sweep's modes (#2602): delete prunes, report only counts what a
// delete would remove.
const (
	ModeDelete = "delete"
	ModeReport = "report"
)

// Config is the `sites:` section (#2517, #2518).
type Config struct {
	// Enabled is on wherever there is a database and a portal bucket.
	Enabled *bool `yaml:"enabled"`
	// PagesDomain is the parent of every application's page origin
	// (<app>.<pages_domain>) and every site's own address
	// (<site>.<pages_domain>). Empty serves neither. It should be a
	// registrable domain of its own: a sibling of the portal is same-site.
	PagesDomain string `yaml:"pages_domain"`
	// DNSInstructions tells whoever adds a domain which DNS record to create
	// (#3045), in Markdown: only the deployment's administrator knows its
	// load balancer, CDN or ingress. People who manage a site, and their
	// agents, read it, so it holds no secret. Empty shows none.
	DNSInstructions string `yaml:"dns_instructions"`
	// DomainAddresses are the IPv4 and IPv6 addresses site domains point at
	// (#3137): the certificate check compares a domain that is not served
	// with them, and the DNS instructions name them as {{address4}} and
	// {{address6}} (#3136). Empty compares with nothing; the portal's own
	// hostname is never taken for them.
	DomainAddresses []string `yaml:"domain_addresses"`
	// DomainTarget is the name the CNAME record of a site domain points at
	// (#3397). A domain with no name before its zone cannot have one and
	// points at DomainAddresses.
	DomainTarget    string      `yaml:"domain_target"`
	MaxFiles        int         `yaml:"max_release_files"`
	MaxFileBytes    int64       `yaml:"max_file_bytes"`
	MaxReleaseBytes int64       `yaml:"max_release_bytes"`
	Cache           CacheConfig `yaml:"cache"`
	// MaxConcurrent is how many site requests a replica works on at once, and
	// MaxConcurrentPerSite how many of them for one site (#2965); a request
	// past either is answered 503.
	MaxConcurrent        int         `yaml:"max_concurrent_requests"`
	MaxConcurrentPerSite int         `yaml:"max_concurrent_requests_per_site"`
	Crawl                CrawlConfig `yaml:"crawl"`
	// CapturesPerMinute is how many pages one person may have captured in a
	// minute on each replica, a site's pages and assets together (#2949,
	// #2980); unset is 10.
	CapturesPerMinute int `yaml:"captures_per_minute"`
	// Releases is how many releases an environment keeps, and the sweep that
	// prunes the rest (#2602).
	Releases ReleasesConfig `yaml:"releases"`
	// ReservedHostnames are hostnames, and everything under them, that no
	// domain may claim, because the deployment answers on them itself: an
	// internal service name or a second address for the platform. A domain is
	// answered ahead of the platform's own routes.
	ReservedHostnames []string `yaml:"reserved_hostnames"`
	// TLS is how a site's https answers keep a browser on https (#2557).
	TLS TLSConfig `yaml:"tls"`
	// Traffic is the platform's own record of each site's traffic and
	// latency (#2647).
	Traffic TrafficConfig `yaml:"traffic"`
	// Typecheck bounds the type check of a release whose site asks for one
	// (#2793).
	Typecheck TypecheckConfig `yaml:"typecheck"`
	// Identity is what an application's own identity provider may be
	// reached at (#2878).
	Identity IdentityConfig `yaml:"identity"`
}

// IdentityConfig is the sites.identity section (#2878).
type IdentityConfig struct {
	// AllowPrivateCIDRs are the private address ranges an application's
	// identity provider may be on, for one on the internal network; every
	// other private, loopback or link-local address is refused.
	AllowPrivateCIDRs []string `yaml:"allow_private_cidrs"`
}

// TypecheckConfig is the sites.typecheck section (#2793).
type TypecheckConfig struct {
	// Enabled runs the checks sites ask for; unset is on.
	Enabled *bool `yaml:"enabled"`
	// MemoryLimit is the most one check's compiler may hold, in bytes; unset
	// is a quarter of the container's memory limit, 512 MiB to 3 GiB (#2828).
	// A check over it is stopped and reported. The compiler runs in a worker
	// process of its own, but in the replica's container: its memory counts
	// against the container's limit beside the server's heap.
	MemoryLimit int64 `yaml:"memory_limit"`
	// Timeout is the longest one check may run; unset is 5 minutes.
	Timeout time.Duration `yaml:"timeout"`
	// Registry is where the compiler and package types are fetched; unset is
	// the npm registry.
	Registry string `yaml:"registry"`
	// Dir is the writable directory a check lays the compiler and the release
	// out in; unset is the temporary directory. An image with no /tmp names
	// a volume here.
	Dir string `yaml:"dir"`
	// CompileCache keeps the compiled TypeScript compiler in Dir between
	// checks (#2833); unset is off. Compiling it is nearly all of a check's
	// start-up, minutes at a fractional CPU limit, and the cache takes about
	// 177 MiB of Dir for as long as it is on.
	CompileCache bool `yaml:"compile_cache"`
}

// IsEnabled reports whether checks run; unset is on.
func (t TypecheckConfig) IsEnabled() bool { return t.Enabled == nil || *t.Enabled }

// Traffic retention's defaults (#2647).
const (
	DefaultTrafficMinuteRetention = 24 * time.Hour
	DefaultTrafficHourRetention   = 90 * 24 * time.Hour
)

// TrafficConfig is the sites.traffic section.
type TrafficConfig struct {
	// Enabled records traffic; unset is on.
	Enabled *bool `yaml:"enabled"`
	// MinuteRetention is how long minute rows are kept; unset is 24 hours.
	MinuteRetention time.Duration `yaml:"minute_retention"`
	// HourRetention is how long hour rows are kept; unset is 90 days.
	HourRetention time.Duration `yaml:"hour_retention"`
}

// IsEnabled reports whether traffic is recorded.
func (t TrafficConfig) IsEnabled() bool { return t.Enabled == nil || *t.Enabled }

// Minutes is how long minute rows are kept.
func (t TrafficConfig) Minutes() time.Duration {
	if t.MinuteRetention <= 0 {
		return DefaultTrafficMinuteRetention
	}
	return t.MinuteRetention
}

// Hours is how long hour rows are kept.
func (t TrafficConfig) Hours() time.Duration {
	if t.HourRetention <= 0 {
		return DefaultTrafficHourRetention
	}
	return t.HourRetention
}

// TLSConfig is the sites.tls section.
type TLSConfig struct {
	HSTS HSTSConfig `yaml:"hsts"`
}

// DefaultHSTSMaxAge is how long a browser keeps the HSTS rule when max_age is
// not set: a year.
const DefaultHSTSMaxAge = 31536000

// HSTSConfig sends Strict-Transport-Security on every https answer at a page
// origin, a site's addresses on the pages domain and its added domains. Off
// by default: once a browser holds the rule it cannot open those addresses
// over http until it expires, whatever this says then.
type HSTSConfig struct {
	Enabled bool `yaml:"enabled"`
	// MaxAge is the rule's lifetime in seconds; 0 is DefaultHSTSMaxAge.
	MaxAge            int  `yaml:"max_age"`
	IncludeSubdomains bool `yaml:"include_subdomains"`
}

// Header is the Strict-Transport-Security value, "" when it is not sent.
func (h HSTSConfig) Header() string {
	if !h.Enabled {
		return ""
	}
	age := h.MaxAge
	if age <= 0 {
		age = DefaultHSTSMaxAge
	}
	v := "max-age=" + strconv.Itoa(age)
	if h.IncludeSubdomains {
		v += "; includeSubDomains"
	}
	return v
}

// CacheConfig bounds a replica's cache of served files.
type CacheConfig struct {
	MemoryBytes int64 `yaml:"memory_bytes"`
	// Dir is the on-disk cache's directory; empty uses the system's.
	Dir       string `yaml:"dir"`
	DiskBytes int64  `yaml:"disk_bytes"`
}

// CrawlConfig bounds the migration crawl.
type CrawlConfig struct {
	AllowPrivateCIDRs []string `yaml:"allow_private_cidrs"`
	MaxPages          int      `yaml:"max_pages"`
	MaxBytes          int64    `yaml:"max_bytes"`
}

// ReleasesConfig is release retention (#2602).
type ReleasesConfig struct {
	// KeepDefault is how many releases an environment with no limit of its
	// own keeps; unset is DefaultKeepReleases and 0 keeps every release.
	KeepDefault *int `yaml:"keep_default"`
	// Mode is ModeDelete (the default) or ModeReport.
	Mode string `yaml:"mode"`
	// OrphanGrace is how old an object no release names must be before it is
	// deleted; unset is DefaultOrphanGrace.
	OrphanGrace time.Duration `yaml:"orphan_grace"`
	// Every is how often the sweep runs; unset is DefaultSweepEvery.
	Every time.Duration `yaml:"every"`
}

// Keep is the deployment's default limit.
func (r ReleasesConfig) Keep() int {
	if r.KeepDefault == nil {
		return DefaultKeepReleases
	}
	return *r.KeepDefault
}

// SweepMode is the mode the sweep runs in.
func (r ReleasesConfig) SweepMode() string {
	if r.Mode == "" {
		return ModeDelete
	}
	return r.Mode
}

// Grace is how old an orphan must be.
func (r ReleasesConfig) Grace() time.Duration {
	if r.OrphanGrace <= 0 {
		return DefaultOrphanGrace
	}
	return r.OrphanGrace
}

// Interval is how often the sweep runs.
func (r ReleasesConfig) Interval() time.Duration {
	if r.Every <= 0 {
		return DefaultSweepEvery
	}
	return r.Every
}

// validate refuses a limit or a mode the sweep cannot take.
func (r ReleasesConfig) validate() error {
	if k := r.Keep(); k < 0 || k > MaxKeepReleases {
		return fmt.Errorf("sites.releases.keep_default: 0 (keep every release) to %d, not %d", MaxKeepReleases, k)
	}
	if m := r.SweepMode(); m != ModeDelete && m != ModeReport {
		return fmt.Errorf("sites.releases.mode: %q or %q, not %q", ModeDelete, ModeReport, m)
	}
	return nil
}

// IsEnabled reports whether sites run where they can.
func (c Config) IsEnabled() bool { return c.Enabled == nil || *c.Enabled }

// Limits is the config with every bound at its default when unset.
func (c Config) Limits() Config {
	if c.MaxFiles <= 0 {
		c.MaxFiles = DefaultMaxFiles
	}
	if c.MaxFileBytes <= 0 {
		c.MaxFileBytes = DefaultMaxFileBytes
	}
	if c.MaxReleaseBytes <= 0 {
		c.MaxReleaseBytes = DefaultMaxReleaseBytes
	}
	if c.Crawl.MaxPages <= 0 {
		c.Crawl.MaxPages = DefaultCrawlPages
	}
	if c.Crawl.MaxBytes <= 0 {
		c.Crawl.MaxBytes = DefaultCrawlBytes
	}
	if c.MaxConcurrent <= 0 {
		c.MaxConcurrent = DefaultMaxConcurrent
	}
	if c.MaxConcurrentPerSite <= 0 {
		c.MaxConcurrentPerSite = DefaultMaxConcurrentPerSite
	}
	if c.Cache.MemoryBytes <= 0 {
		c.Cache.MemoryBytes = DefaultMemoryCache
	}
	if c.Cache.DiskBytes <= 0 {
		c.Cache.DiskBytes = DefaultDiskCache
	}
	if c.Cache.Dir == "" {
		c.Cache.Dir = filepath.Join(os.TempDir(), "mcp-data-platform-sites")
	}
	return c
}

// ErrDNSInstructionsTooLong refuses DNS instructions over MaxDNSInstructions,
// in the words the settings page shows.
var ErrDNSInstructionsTooLong = errors.New("DNS instructions can be at most 4,000 characters")

// MaxDomainAddresses bounds the Domain addresses (#3137).
const MaxDomainAddresses = 16

// ValidateDomainAddresses refuses a Domain address that is not an IPv4 or
// IPv6 address, in the words the settings page shows, and more than
// MaxDomainAddresses of them.
func ValidateDomainAddresses(list []string) error {
	if len(list) > MaxDomainAddresses {
		return fmt.Errorf("sites.domain_addresses: at most %d addresses", MaxDomainAddresses)
	}
	for _, v := range list {
		if _, err := netip.ParseAddr(strings.TrimSpace(v)); err != nil {
			return fmt.Errorf("sites.domain_addresses: %q is not an IP address. Enter an IPv4 or IPv6 address, not a hostname", v)
		}
	}
	return nil
}

// Check is Validate over the portal's address as configured.
func (c Config) Check(portalURL, cookieDomain string) error {
	host := ""
	if u, err := url.Parse(portalURL); err == nil {
		host = site.NormalizeHost(u.Hostname())
	}
	return c.Validate(host, cookieDomain)
}

// Validate refuses a pages domain that is not a DNS name, is the portal's
// host, or would receive the portal's session cookie, and a release limit or
// sweep mode out of range.
func (c Config) Validate(portalHost, cookieDomain string) error {
	if err := c.Releases.validate(); err != nil {
		return err
	}
	if err := c.validateDNS(); err != nil {
		return err
	}
	for _, cidr := range c.Identity.AllowPrivateCIDRs {
		if _, err := netip.ParsePrefix(strings.TrimSpace(cidr)); err != nil {
			return fmt.Errorf("sites.identity.allow_private_cidrs: %q is not an address range such as 10.20.0.0/16", cidr)
		}
	}
	if c.PagesDomain != "" {
		if err := site.ValidateHostname(c.PagesDomain); err != nil {
			return fmt.Errorf("sites.pages_domain: %w", err)
		}
		if c.PagesDomain == portalHost || site.SameOrUnder(portalHost, c.PagesDomain) {
			return fmt.Errorf("sites.pages_domain %s holds the portal's host %s, so a page could be served where the portal is", c.PagesDomain, portalHost)
		}
		if d := strings.TrimPrefix(cookieDomain, "."); site.SameOrUnder(c.PagesDomain, d) {
			return fmt.Errorf("sites.pages_domain %s is under the session cookie's domain %s, so pages would receive the portal's session", c.PagesDomain, d)
		}
	}
	return nil
}

// validateDNS refuses DNS instructions over the limit (#3045) and a Domain
// address that is not an IP address (#3137).
func (c Config) validateDNS() error {
	if utf8.RuneCountInString(c.DNSInstructions) > MaxDNSInstructions {
		return fmt.Errorf("sites.dns_instructions: %w", ErrDNSInstructionsTooLong)
	}
	if c.DomainTarget != "" && site.ValidateHostname(c.DomainTarget) != nil {
		return fmt.Errorf("sites.domain_target: %q is not a name such as edge.example.net", c.DomainTarget)
	}
	return ValidateDomainAddresses(c.DomainAddresses)
}
