package siteconfig

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsEnabled(t *testing.T) {
	on, off := true, false
	assert.True(t, Config{}.IsEnabled(), "unset is on")
	assert.True(t, Config{Enabled: &on}.IsEnabled())
	assert.False(t, Config{Enabled: &off}.IsEnabled())
}

func TestTypecheckIsEnabled(t *testing.T) {
	on, off := true, false
	assert.True(t, TypecheckConfig{}.IsEnabled(), "unset is on")
	assert.True(t, TypecheckConfig{Enabled: &on}.IsEnabled())
	assert.False(t, TypecheckConfig{Enabled: &off}.IsEnabled())
}

func TestLimits_FillsEveryUnsetBound(t *testing.T) {
	for name, c := range map[string]Config{
		"zero": {},
		"negative": {
			MaxFiles: -1, MaxFileBytes: -1, MaxReleaseBytes: -1, MaxConcurrent: -1, MaxConcurrentPerSite: -1,
			Crawl: CrawlConfig{MaxPages: -1, MaxBytes: -1},
			Cache: CacheConfig{MemoryBytes: -1, DiskBytes: -1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := c.Limits()
			assert.Equal(t, DefaultMaxFiles, got.MaxFiles)
			assert.Equal(t, DefaultMaxFileBytes, got.MaxFileBytes)
			assert.Equal(t, DefaultMaxReleaseBytes, got.MaxReleaseBytes)
			assert.Equal(t, DefaultCrawlPages, got.Crawl.MaxPages)
			assert.Equal(t, DefaultCrawlBytes, got.Crawl.MaxBytes)
			assert.Equal(t, DefaultMemoryCache, got.Cache.MemoryBytes)
			assert.Equal(t, DefaultDiskCache, got.Cache.DiskBytes)
		})
	}
}

func TestLimits_KeepsWhatIsSet(t *testing.T) {
	c := Config{
		PagesDomain: "pages.example.net", MaxFiles: 7, MaxFileBytes: 8, MaxReleaseBytes: 9, MaxConcurrent: 14, MaxConcurrentPerSite: 15,
		Crawl: CrawlConfig{MaxPages: 10, MaxBytes: 11},
		Cache: CacheConfig{MemoryBytes: 12, DiskBytes: 13, Dir: "/var/cache/sites"},
	}
	assert.Equal(t, c, c.Limits())
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name         string
		cfg          Config
		portal       string
		cookieDomain string
		want         string
	}{
		{name: "nothing configured", portal: "portal.example.com"},
		{name: "a domain of its own", cfg: Config{PagesDomain: "pages.example.net"}, portal: "portal.example.com", cookieDomain: ".example.com"},
		{name: "a sibling with no cookie domain", cfg: Config{PagesDomain: "pages.example.com"}, portal: "portal.example.com"},
		{name: "not a DNS name", cfg: Config{PagesDomain: "*.example.net"}, want: "sites.pages_domain:"},
		{name: "one label", cfg: Config{PagesDomain: "pages"}, want: "sites.pages_domain:"},
		{name: "the portal's host", cfg: Config{PagesDomain: "portal.example.com"}, portal: "portal.example.com", want: "holds the portal's host"},
		{name: "the portal under it", cfg: Config{PagesDomain: "example.com"}, portal: "portal.example.com", want: "holds the portal's host"},
		{name: "under the cookie domain", cfg: Config{PagesDomain: "pages.example.com"}, portal: "portal.example.com", cookieDomain: ".example.com", want: "session cookie's domain example.com"},
		{name: "under a cookie domain with no dot", cfg: Config{PagesDomain: "pages.example.com"}, portal: "portal.example.com", cookieDomain: "example.com", want: "session cookie's domain"},
		{name: "the cookie domain itself", cfg: Config{PagesDomain: "example.org"}, portal: "portal.example.com", cookieDomain: "example.org", want: "session cookie's domain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate(tc.portal, tc.cookieDomain)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestCheck_ReadsThePortalsHostFromItsURL(t *testing.T) {
	c := Config{PagesDomain: "example.com"}
	cases := []struct {
		name, url string
		refused   bool
	}{
		{"a host under the pages domain", "https://portal.example.com/portal", true},
		{"with a port", "https://portal.example.com:8443", true},
		{"in capitals", "https://PORTAL.Example.COM", true},
		{"somewhere else", "https://portal.example.net", false},
		{"no portal configured", "", false},
		{"an address that does not parse", "http://[bad", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := c.Check(tc.url, "")
			if tc.refused {
				require.ErrorContains(t, err, "holds the portal's host portal.example.com")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestCheck_PassesTheCookieDomainThrough(t *testing.T) {
	err := Config{PagesDomain: "pages.example.com"}.Check("https://portal.example.net", ".example.com")
	require.ErrorContains(t, err, "session cookie's domain")
}

func intp(n int) *int { return new(n) }

func TestSettings_ReadsEachBoundAndFillsItsDefault(t *testing.T) {
	set := Config{
		PagesDomain: "pages.example.net", MaxFiles: 7, MaxFileBytes: 8, MaxReleaseBytes: 9,
		Crawl:    CrawlConfig{MaxPages: 10, MaxBytes: 11},
		Releases: ReleasesConfig{KeepDefault: intp(0), Mode: ModeReport},
	}
	assert.Equal(t, Settings{
		PagesDomain: "pages.example.net", MaxFiles: 7, MaxFileBytes: 8, MaxReleaseBytes: 9,
		CrawlMaxPages: 10, CrawlMaxBytes: 11, ReleasesKeep: intp(0), ReleasesMode: ModeReport,
		TrafficEnabled: new(true), TrafficMinuteHours: intp(24), TrafficHourDays: intp(90), IdentityPrivateCIDRs: []string{}, DomainAddresses: []string{},
	}, set.Settings(), "0 keeps every release and is read as 0, not as unset")

	assert.Equal(t, Settings{
		MaxFiles: DefaultMaxFiles, MaxFileBytes: DefaultMaxFileBytes, MaxReleaseBytes: DefaultMaxReleaseBytes,
		CrawlMaxPages: DefaultCrawlPages, CrawlMaxBytes: DefaultCrawlBytes,
		ReleasesKeep: intp(DefaultKeepReleases), ReleasesMode: ModeDelete,
		TrafficEnabled: new(true), TrafficMinuteHours: intp(24), TrafficHourDays: intp(90), IdentityPrivateCIDRs: []string{}, DomainAddresses: []string{},
	}, Config{}.Settings(), "an unset bound reads as its default")
}

// TestTraffic_DefaultsAndSavedSettings pins #2647's section: on by default,
// minute rows 24 hours and hour rows 90 days, each replaced by a saved value.
func TestTraffic_DefaultsAndSavedSettings(t *testing.T) {
	var tc TrafficConfig
	assert.True(t, tc.IsEnabled())
	assert.Equal(t, DefaultTrafficMinuteRetention, tc.Minutes())
	assert.Equal(t, DefaultTrafficHourRetention, tc.Hours())
	got := Config{}.With(Settings{TrafficEnabled: new(false), TrafficMinuteHours: intp(6), TrafficHourDays: intp(30)})
	assert.False(t, got.Traffic.IsEnabled())
	assert.Equal(t, 6*time.Hour, got.Traffic.Minutes())
	assert.Equal(t, 30*24*time.Hour, got.Traffic.Hours())
}

func TestReleases_DefaultsAndChecks(t *testing.T) {
	var r ReleasesConfig
	assert.Equal(t, DefaultKeepReleases, r.Keep())
	assert.Equal(t, ModeDelete, r.SweepMode())
	assert.Equal(t, DefaultOrphanGrace, r.Grace())
	assert.Equal(t, DefaultSweepEvery, r.Interval())
	r = ReleasesConfig{OrphanGrace: time.Minute, Every: time.Hour}
	assert.Equal(t, time.Minute, r.Grace())
	assert.Equal(t, time.Hour, r.Interval())

	for name, bad := range map[string]ReleasesConfig{
		"a negative limit": {KeepDefault: intp(-1)},
		"a limit past it":  {KeepDefault: intp(MaxKeepReleases + 1)},
		"a mode it lacks":  {Mode: "sometimes"},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, Config{Releases: bad}.Validate("portal.example.net", ""), "sites.releases")
		})
	}
	require.NoError(t, Config{Releases: ReleasesConfig{KeepDefault: intp(0), Mode: ModeReport}}.Validate("portal.example.net", ""))
}

func TestWith_SavedSettingsReplaceTheFileAndLeaveTheRest(t *testing.T) {
	on := true
	base := Config{
		Enabled: &on, PagesDomain: "file.example.net", MaxFiles: 1, MaxFileBytes: 2, MaxReleaseBytes: 3,
		Crawl: CrawlConfig{AllowPrivateCIDRs: []string{"10.0.0.0/8"}, MaxPages: 4, MaxBytes: 5},
		Cache: CacheConfig{MemoryBytes: 6, DiskBytes: 7, Dir: "/var/cache/sites"},
	}
	saved := Settings{PagesDomain: "saved.example.net", MaxFiles: 11, MaxFileBytes: 12, MaxReleaseBytes: 13, CrawlMaxPages: 14, CrawlMaxBytes: 15}

	got := base.With(saved)
	want := saved
	want.ReleasesKeep, want.ReleasesMode = intp(DefaultKeepReleases), ModeDelete
	want.TrafficEnabled, want.TrafficMinuteHours, want.TrafficHourDays = new(true), intp(24), intp(90)
	want.IdentityPrivateCIDRs, want.DomainAddresses = []string{}, []string{}
	assert.Equal(t, want, got.Settings(), "every saved value is in force, and a section saved before the release limit keeps the file's")

	saved.ReleasesKeep, saved.ReleasesMode = intp(7), ModeReport
	saved.TrafficEnabled, saved.TrafficMinuteHours, saved.TrafficHourDays = new(true), intp(24), intp(90)
	saved.IdentityPrivateCIDRs, saved.DomainAddresses = []string{}, []string{"198.51.100.20"}
	saved.DNSInstructions = new("a CNAME")
	assert.Equal(t, saved, base.With(saved).Settings(), "a saved release limit and mode are in force")
	assert.Equal(t, base.Cache, got.Cache, "the cache is not a saved setting")
	assert.Equal(t, base.Crawl.AllowPrivateCIDRs, got.Crawl.AllowPrivateCIDRs, "the private ranges are not a saved setting")
	assert.Same(t, base.Enabled, got.Enabled)
	assert.Equal(t, "file.example.net", base.PagesDomain, "the file's config is left as it was")
}

func TestLive_SwapsTheConfigInForce(t *testing.T) {
	first := Config{PagesDomain: "first.example.net"}
	live := NewLive(first)
	assert.Equal(t, first, live.Get())

	second := Config{PagesDomain: "second.example.net"}
	live.Set(second)
	assert.Equal(t, second, live.Get())
}

// TestHSTSHeader is the Strict-Transport-Security value sites.tls.hsts sends
// (#2557): none when off, a year by default, and include_subdomains.
func TestHSTSHeader(t *testing.T) {
	assert.Empty(t, HSTSConfig{}.Header())
	assert.Equal(t, "max-age=31536000", HSTSConfig{Enabled: true}.Header())
	assert.Equal(t, "max-age=600; includeSubDomains", HSTSConfig{Enabled: true, MaxAge: 600, IncludeSubdomains: true}.Header())
}

// TestIdentityPrivateCIDRs is #2878: the private ranges an application's
// provider may be on are saved over the file's and refused when malformed.
func TestIdentityPrivateCIDRs(t *testing.T) {
	base := Config{Identity: IdentityConfig{AllowPrivateCIDRs: []string{"10.0.0.0/8"}}}
	assert.Equal(t, []string{"10.0.0.0/8"}, base.Settings().IdentityPrivateCIDRs)
	assert.Equal(t, []string{"10.0.0.0/8"}, base.With(Settings{}).Identity.AllowPrivateCIDRs, "a section saved before it keeps the file's")
	assert.Equal(t, []string{"127.0.0.0/8"}, base.With(Settings{IdentityPrivateCIDRs: []string{"127.0.0.0/8"}}).Identity.AllowPrivateCIDRs)
	bad := Config{Identity: IdentityConfig{AllowPrivateCIDRs: []string{"not-a-range"}}}
	assert.ErrorContains(t, bad.Validate("portal.example.com", ""), "sites.identity.allow_private_cidrs")
}

// #3045: a section saved before the setting existed keeps the file's DNS
// instructions, an empty one saved over them stays empty, and text over the
// limit is refused by name, counted in characters.
func TestDNSInstructions(t *testing.T) {
	file := Config{DNSInstructions: "from the file"}
	assert.Equal(t, "from the file", file.With(Settings{}).DNSInstructions)
	assert.Empty(t, file.With(Settings{DNSInstructions: new(string)}).DNSInstructions)
	assert.Equal(t, "saved", file.With(Settings{DNSInstructions: new("saved")}).DNSInstructions)

	require.NoError(t, Config{DNSInstructions: strings.Repeat("é", MaxDNSInstructions)}.Validate("", ""))
	err := Config{DNSInstructions: strings.Repeat("é", MaxDNSInstructions+1)}.Validate("", "")
	require.ErrorIs(t, err, ErrDNSInstructionsTooLong)
	assert.EqualError(t, err, "sites.dns_instructions: DNS instructions can be at most 4,000 characters")
}

// #3137: the Domain addresses are saved over the file's, kept when a save
// leaves them out, read back as a list, and refused when one is a hostname.
func TestDomainAddresses(t *testing.T) {
	file := Config{DomainAddresses: []string{"198.51.100.20"}}
	assert.Equal(t, []string{"198.51.100.20"}, file.With(Settings{}).DomainAddresses)
	assert.Equal(t, []string{}, file.With(Settings{DomainAddresses: []string{}}).DomainAddresses)
	assert.Equal(t, []string{}, Config{}.Settings().DomainAddresses, "read back as a list, never null")
	require.NoError(t, Config{DomainAddresses: []string{"198.51.100.20", " 2001:db8::20 "}}.Validate("", ""))
	assert.EqualError(t, Config{DomainAddresses: []string{"shop.example.com"}}.Validate("", ""),
		`sites.domain_addresses: "shop.example.com" is not an IP address. Enter an IPv4 or IPv6 address, not a hostname`)
	many := make([]string, MaxDomainAddresses+1)
	for i := range many {
		many[i] = "198.51.100.20"
	}
	assert.ErrorContains(t, Config{DomainAddresses: many}.Validate("", ""), "at most 16 addresses")
}
