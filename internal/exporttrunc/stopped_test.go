package exporttrunc

import (
	"strings"
	"testing"
	"time"
)

// An export stopped by its deadline is told which limit that was, how long it
// was and what to pass, and is offered no longer one where none is allowed.
func TestStopped(t *testing.T) {
	for name, tc := range map[string]struct {
		limit, most time.Duration
		asked       int
		want        []string
		not         string
	}{
		"asked":       {3 * time.Second, 10 * time.Minute, 3, []string{"3 seconds", "this call's timeout_seconds", "up to 600 "}, "default_timeout"},
		"one second":  {time.Second, 10 * time.Minute, 1, []string{"after 1 second,"}, "1 seconds"},
		"the default": {5 * time.Minute, 10 * time.Minute, 0, []string{"300 seconds", "portal.export.default_timeout", "timeout_seconds, up to 600"}, "this call's"},
		"the most":    {10 * time.Minute, 10 * time.Minute, 600, []string{"600 seconds", "timeout_seconds", "portal.export.max_timeout", "must do less"}, "Pass a longer"},
	} {
		t.Run(name, func(t *testing.T) {
			got := Stopped(tc.limit, tc.asked, tc.most)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("%q does not contain %q", got, w)
				}
			}
			if strings.Contains(got, tc.not) {
				t.Errorf("%q contains %q", got, tc.not)
			}
		})
	}
}
