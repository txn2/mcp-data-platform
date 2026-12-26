package refnumber

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestFaultIsInTheLog: the number on the page finds the line in the log, and
// the line cannot be forged by the address.
func TestFaultIsInTheLog(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)

	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/portal/view/a%0Ab", http.NoBody)
	n := Fault(r, "reading a shared asset", errors.New("no\nstore"))
	assert.Regexp(t, `^[0-9A-F]{4}-[0-9A-F]{4}$`, n)
	assert.Contains(t, out.String(), "fault="+n)
	assert.Contains(t, out.String(), "reading a shared asset")
	assert.Equal(t, 1, bytes.Count(out.Bytes(), []byte("\n")))
	assert.NotEqual(t, n, Fault(r, "again", nil))
}
