package platform

import (
	"strings"
	"testing"
)

// TestConfig_DailyEmailHour reads the hour and the zone it is in, and refuses
// what is neither.
func TestConfig_DailyEmailHour(t *testing.T) {
	cfg, err := LoadConfigFromBytes([]byte("server:\n  name: t\nportal:\n  timezone: America/Chicago\nnotifications:\n  digest_hour: 7\n"))
	if err != nil {
		t.Fatal(err)
	}
	if at := cfg.Notifications.Daily(cfg.Portal.Timezone); at.Hour != 7 || at.Zone.String() != "America/Chicago" {
		t.Errorf("daily emails at %d in %v", at.Hour, at.Zone)
	}
	cfg.Portal.Timezone = "Chicago"
	cfg.Notifications.LocalDigestHour = new(24)
	err = cfg.Validate()
	for _, want := range []string{"portal.timezone: a time zone is a name such as America/Chicago", "notifications.digest_hour must be from 0 to 23"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Validate() = %v, want %q", err, want)
		}
	}
}

func TestNotificationsConfig_PeoplePerHourIsRead(t *testing.T) {
	cfg, err := LoadConfigFromBytes([]byte("server:\n  name: t\nnotifications:\n  people_per_hour: 40\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Notifications.PeoplePerHour; got != 40 {
		t.Errorf("people_per_hour = %d, want 40", got)
	}
}
