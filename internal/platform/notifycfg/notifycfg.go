// Package notifycfg is the notifications section of the platform's
// configuration.
package notifycfg

import (
	"errors"

	"github.com/txn2/mcp-data-platform/internal/timewords"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// Config configures the email notification substrate: the delivery queue,
// send worker, and daily digest scheduling. SMTP connection settings are
// admin-configured at runtime (platform_settings), not here.
type Config struct {
	// Enabled is the master switch for notification enqueue and delivery.
	// Enabled by default when a database is available (nil = enabled); set
	// enabled: false to disable.
	Enabled *bool `yaml:"enabled"`

	// LocalDigestHour is the hour of day (0-23) daily emails are sent at, in the
	// time zone portal.timezone names, summer and winter alike (#3533). Unset,
	// DigestHourUTC decides.
	LocalDigestHour *int `yaml:"digest_hour"`

	// DigestHourUTC is the UTC hour of day (0-23) daily digest emails are
	// scheduled for. Defaults to 13:00 UTC.
	DigestHourUTC *int `yaml:"digest_hour_utc"`

	// InboxRetentionDays is how long a notification addressed to a person is
	// kept in their Inbox, whatever was emailed (#2906). Unset or below one
	// day is 90 (notifydelivery.InboxRetention).
	InboxRetentionDays *int `yaml:"inbox_retention_days"`

	// PeoplePerHour is how many people one person's messages to others by
	// name, and their automations' messages, may reach in an hour (#3044).
	// Unset or below one is 100.
	PeoplePerHour int `yaml:"people_per_hour"`
}

// DefaultDigestHourUTC is the digest send hour applied when unset.
const DefaultDigestHourUTC = 13

// IsEnabled reports whether email notifications are enabled, defaulting to
// true when not explicitly set.
func (c *Config) IsEnabled() bool { return c.Enabled == nil || *c.Enabled }

// Daily is when daily emails are sent.
func (c *Config) Daily(timezone string) notification.DailyAt {
	if c.LocalDigestHour != nil {
		if zone, err := timewords.Load(timezone); err == nil {
			return notification.DailyAt{Hour: *c.LocalDigestHour, Zone: zone}
		}
	}
	return notification.DailyAt{Hour: c.DigestHour()}
}

// DigestHour is the UTC hour daily emails are sent at when LocalDigestHour is
// not set: digest_hour_utc, or the default for one that is unset or no hour.
func (c *Config) DigestHour() int {
	if c.DigestHourUTC == nil || !hourOfDay(*c.DigestHourUTC) {
		return DefaultDigestHourUTC
	}
	return *c.DigestHourUTC
}

// Validate refuses an hour that is none.
func (c *Config) Validate() error {
	if c.LocalDigestHour != nil && !hourOfDay(*c.LocalDigestHour) {
		return errors.New("notifications.digest_hour must be from 0 to 23")
	}
	return nil
}

// lastHour is the last hour of a day.
const lastHour = 23

func hourOfDay(h int) bool { return h >= 0 && h <= lastHour }
