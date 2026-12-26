package user

import "testing"

// Capitals make no other person, and nothing else does: nobody has the empty
// address, and a letter that only looks like another is another one.
func TestSameAddress(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"dana@example.com", "dana@example.com", true},
		{"Dana@Example.com", "dana@example.com", true},
		{"dana@example.com", "DANA@EXAMPLE.COM", true},
		{"", "", false},
		{"", "dana@example.com", false},
		{"dana@example.com", "", false},
		{"dana@example.com", "dana@example.com ", false},
		{"dana@example.com", "dan@example.com", false},
		{"sam@example.com", "\u017Fam@example.com", false},
	} {
		if got := SameAddress(tc.a, tc.b); got != tc.want {
			t.Errorf("SameAddress(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
