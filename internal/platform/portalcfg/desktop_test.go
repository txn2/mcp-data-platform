package portalcfg

import (
	"strings"
	"testing"
	"time"
)

// The name of the tab is the setting, then the brand, then the title, and
// never longer than the app takes.
func TestDesktopName(t *testing.T) {
	for want, names := range map[string][]string{
		"Data":                     {"Data", "ACME", "ACME Portal"},
		"ACME":                     {" ", "ACME", "ACME Portal"},
		"ACME Portal":              {"", "", "ACME Portal"},
		"R&D データ":                  {"  R&D データ ", "ACME"},
		strings.Repeat("ä", 60):    {"", strings.Repeat("ä", 80)},
		"":                         {"", " "},
		strings.Repeat("a", 59):    {strings.Repeat("a", 59) + " bc"},
		strings.Repeat("b", 60):    {strings.Repeat("b", 60)},
		"MCP Data Platform":        {"", "", DefaultTitle},
		"Zoë's place, second desk": {"Zoë's place, second desk"},
	} {
		if got := DesktopName(names...); got != want {
			t.Errorf("DesktopName(%q) = %q, want %q", names, got, want)
		}
	}
}

func TestDesktopSessionResolved(t *testing.T) {
	if got := (DesktopSession{}).Resolved(); got.Idle != 720*time.Hour || got.Max != 2160*time.Hour {
		t.Errorf("defaults = %+v", got)
	}
	set := DesktopSession{Idle: time.Hour, Max: 2 * time.Hour}
	if got := set.Resolved(); got != set {
		t.Errorf("Resolved() = %+v, want what is set", got)
	}
}

// The app is refused at startup where it could not work, and each message
// names the setting that is missing.
func TestDesktopCheck(t *testing.T) {
	all := DesktopNeeds{BrowserSession: true, Database: true, PublicBaseURL: "https://data.example.com"}
	tests := []struct {
		name string
		d    Desktop
		s    DesktopSession
		has  DesktopNeeds
		want []string
	}{
		{name: "off needs nothing"},
		{name: "on with all of it", d: Desktop{Enabled: true, Name: "ACME"}, has: all},
		{name: "on with nothing", d: Desktop{Enabled: true}, want: []string{"auth.browser_session.enabled", "database.dsn", "portal.public_base_url"}},
		{name: "no address", d: Desktop{Enabled: true}, has: DesktopNeeds{BrowserSession: true, Database: true}, want: []string{"portal.public_base_url"}},
		{name: "a long name", d: Desktop{Name: strings.Repeat("ä", 61)}, want: []string{"portal.desktop.name has 61 characters"}},
		{name: "a negative time", s: DesktopSession{Idle: -1}, want: []string{"auth.desktop_session.idle"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.d.Check(tt.s, tt.has)
			if (err != nil) != (len(tt.want) > 0) {
				t.Fatalf("Check() = %v, want %q", err, tt.want)
			}
			for _, part := range tt.want {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("Check() = %v, want it to name %s", err, part)
				}
			}
		})
	}
}
