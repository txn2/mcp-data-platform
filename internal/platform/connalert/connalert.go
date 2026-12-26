// Package connalert tells somebody when a connection's stored OAuth credential
// is discarded, and tells somebody else when nobody has come back to it (#1694).
//
// #395 made the revocation observable: the platform refreshes proactively,
// records a durable auth-event history, and a status card distinguishes revoked
// from never-connected. Every one of those is pull — each answers an operator
// who already knows to ask. This package is the push.
//
// It matters here more than on the platform's other auth surfaces because this
// is the one where the person holding the upstream credential is deliberately
// not the person using the connection day to day. An agent's call comes back
// needing reauthorization and the agent reports that to whoever is watching; on
// a schedule nobody is, and the run's empty answer reads as data rather than as
// an outage.
//
// Three pieces:
//
//	Settings   the operator's escalation window and recipient list, stored in
//	           the platform_settings section the admin API writes
//	AlertStore the open revocations: one row per connection, inserted when the
//	           credential is discarded or a jwt_bearer assertion is refused,
//	           deleted when it is authorized again or an exchange is accepted,
//	           and stamped once when the escalation goes out
//	Alerter    the authevents.RevocationSink that opens the row and mails the
//	           person whose authorization lapsed, or the operator's recipients
//	           when a signed assertion nobody authorized was refused
//	Escalator  the timer that mails the operator's recipients about a
//	           revocation nobody has acted on
//
// It must not import pkg/platform: the HTTP composition root supplies the
// enqueuer and the portal base URL it already holds.
package connalert

import (
	"errors"
	"net/url"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// ErrNotFound is returned by the settings store when the alert has never been
// configured. Callers apply DefaultSettings instead.
var ErrNotFound = errors.New("connalert: settings not found")

// SettingsSection is the platform_settings section holding the operator's
// configuration. It is a stored key: renaming it would strand every
// deployment's configured recipients behind a section nothing reads.
const SettingsSection = "connection_auth_alert"

// DefaultEscalateAfterHours is the delay before a revocation nobody has acted
// on is raised with the operator's recipients.
//
// A day, because that is how long the person who authorized the connection
// plausibly takes to see their mail, and because the premise of the whole
// feature is that they may be unreachable rather than merely slow. A window
// shorter than that mails a second group of people about something the first
// is about to handle.
const DefaultEscalateAfterHours = 24

// Route is the Connections page, relative to the portal base that
// notification.PortalLink prefixes. An alert links to the page of its own
// connection below it, where somebody signs in again.
const Route = "/admin/connections"

// pageOf is the page of one connection, relative to the portal base.
func pageOf(kind, name string) string {
	return Route + "/" + url.PathEscape(kind) + "/" + url.PathEscape(name)
}

// Settings is the operator's configuration for connection-revocation alerts.
// It is that feature's section of the platform_settings table.
type Settings struct {
	// Enabled turns both alerts on. Off, a revocation is still recorded in the
	// auth-event history and on the status card exactly as before — what is
	// turned off is telling anyone.
	Enabled bool `json:"enabled"`
	// EscalateAfterHours is how long a revoked connection goes unauthorized
	// before Recipients are told. Zero or less applies
	// DefaultEscalateAfterHours.
	EscalateAfterHours int `json:"escalate_after_hours"`
	// Recipients is who the escalation is sent to (#2909): people by
	// address, each member of a persona as the user directory holds it when
	// the alert is sent, and channels (#1724), which hear of a revocation at
	// once. Empty is the default and means no escalation: the person who
	// authorized the connection is still told, and nobody else is.
	Recipients notification.Routing `json:"recipients"`
	// UpdatedBy and UpdatedAt describe the last admin write. They live in the
	// platform_settings audit columns, which are authoritative, so they are
	// excluded from the section value rather than written into it twice.
	UpdatedBy string    `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

// DefaultSettings returns the configuration applied before an operator has
// written one: alerts on, escalating after a day, to nobody yet.
func DefaultSettings() Settings {
	return Settings{Enabled: true, EscalateAfterHours: DefaultEscalateAfterHours}
}

// EscalateAfter returns the configured escalation window, or the default when
// unset or non-positive.
func (s Settings) EscalateAfter() time.Duration {
	if s.EscalateAfterHours > 0 {
		return time.Duration(s.EscalateAfterHours) * time.Hour
	}
	return DefaultEscalateAfterHours * time.Hour
}

// Alert is one connection's open revocation: the row this package keeps between
// the credential being discarded and somebody reauthorizing.
type Alert struct {
	// Kind is the connection kind (mcp, api, graphql).
	Kind string
	// Name is the connection name within the kind.
	Name string
	// AuthorizedBy is the identity that authorized the connection, and the
	// address the first alert goes to.
	AuthorizedBy string
	// IDPHost is the host of the upstream that rejected the refresh. Empty
	// when the platform reached the verdict without calling it.
	IDPHost string
	// Reason is the stable short form the auth-event history records.
	Reason string
	// RevokedAt is when the credential was discarded, and the instant the
	// escalation window is measured from.
	RevokedAt time.Time
	// SignedAssertion marks a refused jwt_bearer assertion rather than a
	// revoked authorization: nobody authorized it, so its one alert goes to
	// the operator's recipients and is never escalated, and an accepted
	// exchange clears it.
	SignedAssertion bool
	// EndsAt is set for a sign-in that has not ended yet and will then
	// (#3462). Nothing is kept of such an alert.
	EndsAt time.Time
	// Description is the upstream's error_description, when it sent one.
	Description string
}
