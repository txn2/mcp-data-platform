package pgproto

import (
	"fmt"
	"strconv"
	"strings"
)

// Major reads the major from a server_version ("17.6", "18beta1",
// "16.4 (Debian 16.4-1)").
func Major(version string) (int, error) {
	digits := version
	if i := strings.IndexFunc(version, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		digits = version[:i]
	}
	major, err := strconv.Atoi(digits)
	if err != nil {
		return 0, fmt.Errorf("postgres: reading the server's version from %q: %w", version, err)
	}
	return major, nil
}
