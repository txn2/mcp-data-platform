package user

import "testing"

func TestShown(t *testing.T) {
	const made = "dana.example.com-1f2e3d@unverified.local"
	for _, c := range []struct{ name, email, want string }{
		{"Dana Reyes", "dana@example.com", "Dana Reyes"},
		{"", "dana@example.com", "dana@example.com"},
		{"Dana Reyes", made, "Dana Reyes (address not confirmed)"},
		{"Dana Reyes (address not confirmed)", made, "Dana Reyes (address not confirmed)"},
		{"", made, "Somebody (address not confirmed)"},
	} {
		if got := Shown(c.name, c.email); got != c.want {
			t.Errorf("Shown(%q, %q) = %q; want %q", c.name, c.email, got, c.want)
		}
	}
}
