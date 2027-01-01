package chathttp

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// conn is a connection that remembers until when it may be read and written.
type conn struct {
	*httptest.ResponseRecorder
	read, write time.Time
}

func (c *conn) SetReadDeadline(t time.Time) error  { c.read = t; return nil }
func (c *conn) SetWriteDeadline(t time.Time) error { c.write = t; return nil }

// A transfer has its time, and the next request on the connection is not held to it.
func TestAFilePassesInTime(t *testing.T) {
	c := &conn{ResponseRecorder: httptest.NewRecorder()}
	served := false
	h := inTime(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		served = true
		for name, end := range map[string]time.Time{"in": c.read, "out": c.write} {
			assert.WithinDuration(t, time.Now().Add(filePasses), end, time.Minute, name)
		}
	}))
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	h.ServeHTTP(c, r)
	assert.True(t, served)
	assert.Zero(t, c.read)
	assert.Zero(t, c.write)

	// A request inside this process has no connection.
	served, c.read, c.write = false, time.Now().Add(filePasses), time.Now().Add(filePasses)
	h.ServeHTTP(httptest.NewRecorder(), r)
	assert.True(t, served)
}
