package sitedomain

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteaddr"
)

// Who can open a domain.
const (
	AccessAnyone    = "anyone"
	AccessSignIn    = "sign_in"
	AccessEndpoints = "endpoints"
)

// What a domain opens.
const (
	OpensSite        = "site"
	OpensApplication = "application"
)

// fieldAddedBy is who added a domain, as a filter and an order.
const fieldAddedBy = "added_by"

// Listed is one domain, or one address a site has by itself, in the
// administrators' list (#3453).
type Listed struct {
	Hostname    string `json:"hostname" example:"stores.example.com"`
	Opens       string `json:"opens" enums:"site,application"`
	Site        string `json:"site,omitempty" example:"store-finder"`
	Environment string `json:"environment,omitempty" example:"prod"`
	Application string `json:"application,omitempty"`
	// Access is anyone, sign_in, or endpoints, where each endpoint of an
	// application decides. A domain that redirects has its main domain's.
	Access  string `json:"access" enums:"anyone,sign_in,endpoints"`
	Primary bool   `json:"primary"`
	Mode    string `json:"mode,omitempty" enums:"serve,redirect"`
	// RedirectsTo is the main domain this one sends visitors to, and
	// RedirectsHere the domains that send theirs to this one.
	RedirectsTo   string   `json:"redirects_to,omitempty"`
	RedirectsHere []string `json:"redirects_here"`
	// State and Records are absent on an address a site has by itself.
	State   *State        `json:"state,omitempty"`
	Records []Record      `json:"records"`
	Routing *site.Routing `json:"routing,omitempty"`
	AddedBy string        `json:"added_by" example:"jane@example.com"`
	AddedAt time.Time     `json:"added_at"`
}

// AdminList is one page of the domains, or of the site addresses.
type AdminList struct {
	Items []Listed `json:"items"`
	listquery.Counts
	// Domains, NeedAttention and Addresses are the sizes of the three views.
	Domains       int `json:"domains"`
	NeedAttention int `json:"need_attention"`
	Addresses     int `json:"addresses"`
	// RecordKnown and AddressesKnown are whether the settings hold what a DNS
	// record points at, and the addresses the portal answers on, without which
	// a domain that points elsewhere cannot be told from one with no
	// certificate.
	RecordKnown    bool `json:"record_known"`
	AddressesKnown bool `json:"addresses_known"`
}

// Listing are the domains as the administrators' list shows them.
func (s *Service) Listing(domains []site.Domain, now time.Time) []Listed {
	here := map[string][]string{}
	public := map[string]bool{}
	for i := range domains {
		d := &domains[i]
		public[d.Hostname] = d.Public
		if d.RedirectsTo != "" {
			here[d.RedirectsTo] = append(here[d.RedirectsTo], d.Hostname)
		}
	}
	out := make([]Listed, 0, len(domains))
	for i := range domains {
		d := &domains[i]
		st := Of(d, now)
		l := Listed{
			Hostname: d.Hostname, Opens: OpensSite, Site: d.Site, Environment: d.Environment, Application: d.Application,
			Primary: d.Primary, RedirectsTo: d.RedirectsTo, RedirectsHere: nonNil(here[d.Hostname]), Routing: d.Routing,
			State: &st, Records: s.Records(d.Hostname), AddedBy: d.CreatedBy, AddedAt: d.CreatedAt,
			Access: accessOf(d.Public),
		}
		if d.RedirectsTo != "" {
			l.Access = accessOf(public[d.RedirectsTo])
		}
		if d.SiteID == "" {
			l.Opens, l.Access = OpensApplication, AccessEndpoints
		} else {
			l.Mode = cmp.Or(d.Mode, site.DomainServe)
		}
		out = append(out, l)
	}
	return out
}

func accessOf(public bool) string {
	if public {
		return AccessAnyone
	}
	return AccessSignIn
}

// AddressListing are the addresses sites have by themselves.
func AddressListing(sites []site.Site, pagesDomain string) []Listed {
	addresses := siteaddr.List(nil, sites, pagesDomain).Addresses
	out := make([]Listed, 0, len(addresses))
	for _, a := range addresses {
		at, _ := time.Parse(siteaddr.TimeLayout, a.CreatedAt)
		out = append(out, Listed{
			Hostname: a.Hostname, Opens: OpensSite, Site: a.Site, Environment: a.Environment, Access: AccessSignIn,
			RedirectsHere: []string{}, Records: []Record{}, AddedBy: a.CreatedBy, AddedAt: at,
		})
	}
	return out
}

// needsAttention reports whether a domain is anything but well.
func needsAttention(l *Listed) bool { return l.State != nil && l.State.NeedsAttention() }

// adminMemory is how the administrators' list is searched, filtered and
// ordered: problems first, the most serious before the others. names are the
// people who added a domain.
func adminMemory(names map[string]string) listquery.Memory[Listed] {
	shown := func(l Listed) string { return cmp.Or(names[strings.ToLower(l.AddedBy)], l.AddedBy) }
	return listquery.Memory[Listed]{
		Text: func(l Listed) []string {
			return []string{l.Hostname, l.Site, l.Application, l.Environment, stateText(l)}
		},
		Owners: func(l Listed) []listquery.Owner {
			return []listquery.Owner{{Address: l.AddedBy, Name: names[strings.ToLower(l.AddedBy)]}}
		},
		Name: func(l Listed) []string { return []string{l.Hostname} },
		Filters: map[string]func(Listed) []string{
			"status":      stateOf,
			"opens":       func(l Listed) []string { return []string{l.Opens} },
			"access":      func(l Listed) []string { return []string{l.Access} },
			fieldAddedBy:  func(l Listed) []string { return []string{strings.ToLower(l.AddedBy)} },
			"environment": func(l Listed) []string { return []string{l.Environment} },
			"attention":   func(l Listed) []string { return []string{yesNo(needsAttention(&l))} },
		},
		Times: map[string]func(Listed) time.Time{"added": func(l Listed) time.Time { return l.AddedAt }},
		Sorts: map[string]func(a, b Listed) int{
			"hostname":    func(a, b Listed) int { return namesort.Compare(a.Hostname, b.Hostname) },
			"opens":       func(a, b Listed) int { return namesort.Compare(a.Site+a.Application, b.Site+b.Application) },
			"status":      func(a, b Listed) int { return cmp.Compare(rankOf(a), rankOf(b)) },
			"access":      func(a, b Listed) int { return cmp.Compare(a.Access, b.Access) },
			"certificate": func(a, b Listed) int { return untilOf(a).Compare(untilOf(b)) },
			fieldAddedBy:  func(a, b Listed) int { return namesort.Compare(shown(a), shown(b)) },
			"added":       func(a, b Listed) int { return a.AddedAt.Compare(b.AddedAt) },
		},
		Default: func(a, b Listed) int {
			return cmp.Or(cmp.Compare(rankOf(a), rankOf(b)), namesort.Compare(a.Hostname, b.Hostname), cmp.Compare(a.Hostname, b.Hostname))
		},
		Labels: map[string]func(string) string{fieldAddedBy: func(v string) string { return names[v] }},
	}
}

// AdminFields are the filters and orders of the administrators' list.
func AdminFields() listquery.Fields { return adminMemory(nil).Fields() }

// AdminPage is one page of items.
func AdminPage(items []Listed, names map[string]string, req listquery.Request) ([]Listed, listquery.Counts) {
	return adminMemory(names).Of(items, req)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func stateOf(l Listed) []string {
	if l.State == nil {
		return nil
	}
	return []string{l.State.Kind}
}

// stateText is how the page names a state, for the search.
func stateText(l Listed) string {
	if l.State == nil {
		return ""
	}
	if l.State.WaitingSince != nil {
		return cmp.Or(waitingWords[l.State.Kind], stateWords[l.State.Kind])
	}
	return stateWords[l.State.Kind]
}

var stateWords = map[string]string{
	StateExpired: "Certificate has expired", StateRouting: "Setup failed", StatePrivate: "Points to a private address",
	StateElsewhere: "Points to another server", StateNoRecord: "DNS record is missing", StateUnchecked: "Not checked yet",
	StateNoCert: "Certificate is missing", StateExpiring: "Certificate expires soon", StateOK: "Works",
}

// waitingWords name the states of a domain that the script that connects
// domains says is not ready yet.
var waitingWords = map[string]string{StateNoCert: "Not ready yet", StateRouting: "Not ready for over an hour"}

func rankOf(l Listed) int {
	if l.State == nil {
		return len(States())
	}
	return slices.Index(States(), l.State.Kind)
}

func untilOf(l Listed) time.Time {
	if l.State == nil || l.State.CertificateUntil == nil {
		return time.Time{}
	}
	return *l.State.CertificateUntil
}

// Attention counts the domains that are not well.
func Attention(items []Listed) int {
	n := 0
	for i := range items {
		if needsAttention(&items[i]) {
			n++
		}
	}
	return n
}
