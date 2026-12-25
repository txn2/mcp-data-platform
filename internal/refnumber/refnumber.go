// Package refnumber makes the short numbers a page gives a person to quote:
// of a fault, which the log carries too, and of a form that was sent.
package refnumber

import (
	"crypto/rand"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// New is a number such as 7F3A-21C9.
func New() string {
	var b [4]byte
	_, _ = rand.Read(b[:]) // never fails (crypto/rand)
	return fmt.Sprintf("%02X%02X-%02X%02X", b[0], b[1], b[2], b[3])
}

// Fault logs what went wrong while r was answered under a new number, and
// returns the number for the page.
func Fault(r *http.Request, what string, err error) string {
	n := New()
	reqlog.Failed(r, "a page could not be shown", err, "fault", n, "what", what, "path", logsan.SanitizeForLog(r.URL.Path))
	return n
}
