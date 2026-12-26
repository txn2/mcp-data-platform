// Package outsidebrand reads, from the platform's configuration, who the pages
// outside the portal are from: one answer for every page a person without an
// account can see (#3289).
package outsidebrand

import (
	"cmp"
	"html"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/platform/branding"
	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// portalPath is where the portal opens on the platform's own address.
const portalPath = "/portal/"

// Of is the deployment under name. The logo is its own for each theme where
// the operator set one, else the one logo there is.
func Of(p *platform.Platform, name string) pageframe.Deployment {
	c := p.Config().Portal
	light, dark := cmp.Or(c.LogoLight, c.Logo, c.LogoDark), cmp.Or(c.LogoDark, c.Logo, c.LogoLight)
	b := pageframe.Brand{
		Name: name, URL: p.BrandURL(), LogoLight: light, LogoDark: dark,
		RunBy: c.Implementor.Name, RunByURL: c.Implementor.URL, RunByLogo: pageframe.Markup(p.ImplementorLogoHTML()),
		Help: c.SupportContact, TermsURL: c.TermsURL, PrivacyURL: c.PrivacyURL,
	}
	if light == "" {
		b.Logo = pageframe.Markup(p.BrandLogoHTML())
	}
	return pageframe.Deployment{
		Brand: b, Images: branding.ImageSources(light, dark, c.Implementor.Logo), Zone: Zone(p), Portal: portalPath,
	}
}

// Name is the deployment's name.
func Name(p *platform.Platform) string {
	c := p.Config().Portal
	return cmp.Or(strings.TrimSpace(c.BrandName), strings.TrimSpace(c.Title), pageframe.DefaultName)
}

// Elsewhere is the deployment for a page at an address other than its own: a
// site's, an application's. The page carries its logo in itself, because it
// loads nothing from another host, and its links are whole addresses.
func Elsewhere(p *platform.Platform) pageframe.Deployment {
	d := Of(p, Name(p))
	d.Images = nil
	d.Brand.LogoLight, d.Brand.LogoDark, d.Brand.Logo, d.Brand.RunByLogo = "", "", "", ""
	if logo := platform.InlineLogo(p); logo != "" {
		d.Brand.Logo = pageframe.Markup(`<img src="` + html.EscapeString(logo) + `" alt="">`)
	}
	d.Portal = ""
	if base := strings.TrimSuffix(p.Config().Portal.PublicBaseURL, "/"); base != "" {
		d.Portal = base + portalPath
	}
	return d
}

// Zone is the deployment's time zone. A name that is none was refused when
// the configuration was read.
func Zone(p *platform.Platform) *time.Location {
	zone, err := timewords.Load(p.Config().Portal.Timezone)
	if err != nil {
		return time.UTC
	}
	return zone
}
