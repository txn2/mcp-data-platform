package postgres

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/txn2/mcp-data-platform/internal/pgproto"
)

// MinServerMajor is the oldest PostgreSQL major an application database may
// be on (#2447). A connection to an older server is refused when it is saved,
// when it is tested and on every physical connection its pool opens, so a
// connection configured in a file is held to it as one saved through the
// admin API is.
const MinServerMajor = 17

// serverTooOldError refuses a server older than MinServerMajor, naming the
// version it reported.
type serverTooOldError struct {
	Version string
	Major   int
}

func (e *serverTooOldError) Error() string {
	return fmt.Sprintf("postgres: the server is PostgreSQL %s; an application database needs PostgreSQL %d or later",
		e.Version, MinServerMajor)
}

// floor refuses a server_version older than MinServerMajor.
func floor(version string) error {
	major, err := pgproto.Major(version)
	if err != nil {
		return err //nolint:wrapcheck // names the version it could not read
	}
	if major < MinServerMajor {
		return &serverTooOldError{Version: version, Major: major}
	}
	return nil
}

// checkFloor refuses a connection whose server, by the server_version it
// reported when the connection opened, is older than MinServerMajor.
func checkFloor(pc *pgconn.PgConn) error {
	return floor(strings.TrimSpace(pc.ParameterStatus("server_version")))
}

// tooOld reports the floor refusal err carries, if it carries one.
func tooOld(err error) (*serverTooOldError, bool) {
	var e *serverTooOldError
	ok := errors.As(err, &e)
	return e, ok
}
