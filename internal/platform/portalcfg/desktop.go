package portalcfg

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// DesktopVersion is the version of what the platform and the desktop app agree
// on: the links, the routes and window.plexaraDesktop. docs/server/desktop-app.md
// describes it.
const DesktopVersion = 1

// How long a sign-in of the desktop app lasts by default.
const (
	DefaultDesktopIdle = 30 * 24 * time.Hour
	DefaultDesktopMax  = 90 * 24 * time.Hour
)

// maxDesktopName is the longest name of a tab the app takes from a link.
const maxDesktopName = 60

// Desktop configures the desktop app (portal.desktop, #3720).
type Desktop struct {
	Enabled bool `yaml:"enabled"`
	// Name is the name of the deployment's tab in the app (default: the brand,
	// then the portal's title).
	Name string `yaml:"name"`
}

// DesktopSession is how long a sign-in of the desktop app lasts
// (auth.desktop_session): without use, and in all.
type DesktopSession struct {
	Idle time.Duration `yaml:"idle"` // default: 720h (30 days)
	Max  time.Duration `yaml:"max"`  // default: 2160h (90 days)
}

// Resolved is s with the defaults for what is not set.
func (s DesktopSession) Resolved() DesktopSession {
	if s.Idle == 0 {
		s.Idle = DefaultDesktopIdle
	}
	if s.Max == 0 {
		s.Max = DefaultDesktopMax
	}
	return s
}

// DesktopName is the first of the names that is not empty, as long as the app
// takes it.
func DesktopName(names ...string) string {
	for _, name := range names {
		name = strings.TrimSpace(name)
		if runes := []rune(name); len(runes) > maxDesktopName {
			name = strings.TrimSpace(string(runes[:maxDesktopName]))
		}
		if name != "" {
			return name
		}
	}
	return ""
}

// DesktopNeeds is what the desktop app cannot do without.
type DesktopNeeds struct {
	BrowserSession, Database bool
	PublicBaseURL            string
}

// Check is what is wrong with the settings of the desktop app, nil for nothing.
func (d Desktop) Check(s DesktopSession, has DesktopNeeds) error {
	var errs []error
	if n := utf8.RuneCountInString(strings.TrimSpace(d.Name)); n > maxDesktopName {
		errs = append(errs, fmt.Errorf("portal.desktop.name has %d characters, and the app takes %d", n, maxDesktopName))
	}
	if s.Idle < 0 || s.Max < 0 {
		errs = append(errs, errors.New("auth.desktop_session.idle and auth.desktop_session.max must not be negative"))
	}
	if d.Enabled {
		errs = append(errs, has.missing()...)
	}
	return errors.Join(errs...) //nolint:wrapcheck // each error names the setting it is about
}

func (has DesktopNeeds) missing() []error {
	var errs []error
	if !has.BrowserSession {
		errs = append(errs, errors.New("portal.desktop.enabled needs auth.oidc.enabled and auth.browser_session.enabled"))
	}
	if !has.Database {
		errs = append(errs, errors.New("portal.desktop.enabled needs database.dsn"))
	}
	if has.PublicBaseURL == "" {
		errs = append(errs, errors.New("portal.desktop.enabled needs portal.public_base_url"))
	}
	return errs
}
