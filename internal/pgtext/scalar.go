package pgtext

import (
	"encoding/hex"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// The scalars JSON has no form for, or would change: each is written as the
// text a reader keeps every digit of.

const (
	layoutTimestamp = "2006-01-02T15:04:05.999999"
	layoutDate      = "2006-01-02"
	decimal         = 10
)

// Numeric is a numeric as a decimal string, keeping every digit.
func Numeric(n pgtype.Numeric) any {
	if !n.Valid {
		return nil
	}
	v, err := n.Value()
	if err != nil {
		return nil
	}
	return v
}

// Time writes a timestamptz as RFC 3339 in UTC, a timestamp without a
// zone, and a date as the day.
func Time(t time.Time, typeName string) string {
	switch typeName {
	case "date":
		return t.Format(layoutDate)
	case "timestamp":
		return t.Format(layoutTimestamp)
	default:
		return t.UTC().Format(time.RFC3339Nano)
	}
}

// TimeOfDay writes a time of day.
func TimeOfDay(t pgtype.Time) any {
	if !t.Valid {
		return nil
	}
	d := time.Duration(t.Microseconds) * time.Microsecond
	return time.Time{}.Add(d).Format("15:04:05.999999")
}

// UUIDLen is a uuid's size in bytes.
const UUIDLen = 16

// UUID writes a uuid in its canonical 8-4-4-4-12 form.
func UUID(b [UUIDLen]byte) string {
	h := hex.EncodeToString(b[:])
	return strings.Join([]string{h[:8], h[8:12], h[12:16], h[16:20], h[20:]}, "-") //nolint:revive // the canonical form's group boundaries
}

// maxSafeInteger is the largest integer a JSON reader that decodes numbers
// as doubles (every JavaScript client, Go's encoding/json into any) holds
// exactly.
const maxSafeInteger = 1<<53 - 1

// Int is an integer as a number, or as a decimal string when a reader
// would change it.
func Int(v int64) any {
	if v > maxSafeInteger || v < -maxSafeInteger {
		return strconv.FormatInt(v, decimal)
	}
	return v
}

// Float is a float as a number, or as PostgreSQL's spelling when JSON
// cannot hold it.
func Float(f float64) any {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	default:
		return f
	}
}
