// Package desktop is the platform's side of the desktop app (#3720): signing
// in through the person's own browser, the computers a person is signed in on,
// and the renewal that keeps each of them signed in.
//
// A sign-in begins at Start in the browser, goes to the identity provider and
// comes back to the callback address of the portal. The page the browser is
// then sent to asks the person, and gives the app a one-time code. The app
// exchanges the code for a session: a short cookie, the portal's own, and a
// renewal credential. docs/server/desktop-app.md describes what the app relies
// on.
package desktop

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

const (
	// SetupPage is the page with the setup link.
	SetupPage = "/portal/desktop"
	// SignInPage is the page that asks whether the app may be signed in.
	SignInPage = SetupPage + "/sign-in"

	// signInTime is how long a sign-in may take from the app to the app.
	signInTime = 15 * time.Minute
	// codeTime is how long the one-time code works.
	codeTime = time.Minute
	// cookieTime is how long the app's cookie works before it is renewed.
	cookieTime = 15 * time.Minute

	secretBytes = 32
	nameBytes   = 16
)

// Config is what the service works with.
type Config struct {
	DB   *sql.DB
	Flow *browsersession.Flow
	Auth *browsersession.Authenticator
	// Seal encrypts the provider's refresh tokens. Without a key none is kept.
	Seal *fieldcrypt.RestFieldEncryptor
	// Key is what the platform signs browser sessions with. The keys used here
	// are made from it.
	Key []byte
	// Enabled is portal.desktop.enabled. Off, nobody signs in or renews.
	Enabled bool
	// PublicURL is portal.public_base_url.
	PublicURL string
	// SecureCookie marks the cookie of a sign-in as HTTPS-only.
	SecureCookie bool
	// Idle and Max are how long a computer stays signed in without use, and in
	// all.
	Idle, Max time.Duration
	// Now is the clock, time.Now when nil.
	Now func() time.Time
}

// Service signs the desktop app in and keeps it signed in.
type Service struct {
	cfg    Config
	store  store
	signed []byte // signs the cookie of a sign-in
	seen   devices
	// noRefresh says once why sign-ins last no longer than a browser's.
	noRefresh sync.Once
}

// New is a service over cfg. It makes the portal's authentication refuse the
// session of a computer that is signed out.
func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Service{cfg: cfg, store: store{db: cfg.DB}, signed: derive(cfg.Key, "desktop-sign-in:v1")}
	cfg.Auth.SetDevices(s.signedIn)
	return s
}

func (s *Service) now() time.Time { return s.cfg.Now() }

// offline reports whether the provider is asked for a refresh token of its own
// for the app, and says once why not.
func (s *Service) offline(ctx context.Context) bool {
	switch {
	case !s.cfg.Seal.Enabled():
		s.shortened(ctx, "the platform has no encryption key to keep a refresh token with")
	case !s.cfg.Flow.MayOffline():
		s.shortened(ctx, "the identity provider does not offer the offline_access scope")
	default:
		return true
	}
	return false
}

func (s *Service) shortened(ctx context.Context, why string) {
	s.noRefresh.Do(func() {
		slog.WarnContext(ctx, "desktop app: sign-ins last no longer than a browser session (auth.browser_session.ttl)", "why", why)
	})
}

// person is what the provider said about somebody.
type person struct {
	Subject       string   `json:"sub"`
	Email         string   `json:"email,omitempty"`
	FirstName     string   `json:"first_name,omitempty"`
	LastName      string   `json:"last_name,omitempty"`
	Roles         []string `json:"roles,omitempty"`
	EmailVerified *bool    `json:"email_verified,omitempty"`
}

func personOf(c *browsersession.SessionClaims) person {
	return person{Subject: c.UserID, Email: c.Email, FirstName: c.FirstName, LastName: c.LastName, Roles: c.Roles, EmailVerified: c.EmailVerified}
}

func (p person) claims() *browsersession.SessionClaims {
	return &browsersession.SessionClaims{UserID: p.Subject, Email: p.Email, FirstName: p.FirstName, LastName: p.LastName, Roles: p.Roles, EmailVerified: p.EmailVerified}
}

func (p person) name() string { return strings.TrimSpace(p.FirstName + " " + p.LastName) }

// address is what a person's computers are listed under: the address of their
// record, or who they are at the provider when they have none.
func (s *Service) address(ctx context.Context, p person) string {
	email := p.Email
	if known := s.cfg.Auth.Identify(ctx, p.claims()); known != nil && known.Email != "" {
		email = known.Email
	}
	return Listed(email, p.Subject)
}

// Listed is the key of a person's computers.
func Listed(email, subject string) string {
	if email = strings.ToLower(strings.TrimSpace(email)); email != "" {
		return email
	}
	return subject
}

// origin is the platform's own origin, which the app compares its own with.
func (s *Service) origin() string { return originOf(s.cfg.PublicURL) }

func originOf(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme, host := strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	return scheme + "://" + strings.TrimSuffix(host, defaultPorts[scheme])
}

// defaultPorts are left out of an origin.
var defaultPorts = map[string]string{"https": ":443", "http": ":80"}

const (
	// unnamed is the computer that says nothing about itself.
	unnamed       = "Computer"
	maxDeviceName = 100
)

// deviceName is a computer's name for itself, made safe to show: letters,
// marks, digits, signs and single spaces.
func deviceName(from string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || !unicode.IsGraphic(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(from, " "))
	name := []rune(strings.Join(strings.Fields(clean), " "))
	if len(name) > maxDeviceName {
		name = name[:maxDeviceName]
	}
	if len(name) == 0 {
		return unnamed
	}
	return strings.TrimSpace(string(name))
}

// systems are the marks of an operating system in a User-Agent, in the order
// they are looked for.
var systems = []struct{ mark, name string }{{"Windows NT", "Windows"}, {"Macintosh", "macOS"}, {"Linux", "Linux"}}

// systemOf is the operating system a User-Agent names, empty for none.
func systemOf(userAgent string) string {
	for _, s := range systems {
		if strings.Contains(userAgent, s.mark) {
			return s.name
		}
	}
	return ""
}

// random is n random bytes as text for an address.
func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // it never fails: crypto/rand ends the program instead
	return base64.RawURLEncoding.EncodeToString(b)
}

// hashed is what the database holds of a secret.
func hashed(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func derive(key []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(purpose))
	return mac.Sum(nil)
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func earliest(times ...time.Time) time.Time {
	first := times[0]
	for _, t := range times[1:] {
		if t.Before(first) {
			first = t
		}
	}
	return first
}
