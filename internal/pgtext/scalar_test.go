package pgtext

import (
	"math"
	"math/big"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
)

func TestScalars(t *testing.T) {
	at := time.Date(2026, 12, 21, 9, 30, 15, 250_000_000, time.FixedZone("CET", 3600))
	assert.Equal(t, "2026-12-21", Time(at, "date"))
	assert.Equal(t, "2026-12-21T09:30:15.25", Time(at, "timestamp"))
	assert.Equal(t, "2026-12-21T08:30:15.25Z", Time(at, "timestamptz"))

	assert.Equal(t, "09:30:15.25", TimeOfDay(pgtype.Time{Microseconds: 34_215_250_000, Valid: true}))
	assert.Nil(t, TimeOfDay(pgtype.Time{}))

	assert.Equal(t, "12.50", Numeric(pgtype.Numeric{Int: big.NewInt(1250), Exp: -2, Valid: true}))
	assert.Nil(t, Numeric(pgtype.Numeric{}))

	assert.Equal(t, "00010203-0405-0607-0809-0a0b0c0d0e0f", UUID([UUIDLen]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}))
}

// A number a JSON reader would change is its text.
func TestNumbers(t *testing.T) {
	assert.Equal(t, int64(maxSafeInteger), Int(maxSafeInteger))
	assert.Equal(t, "9007199254740992", Int(maxSafeInteger+1))
	assert.Equal(t, "-9007199254740992", Int(-maxSafeInteger-1))

	assert.InDelta(t, 1.5, Float(1.5), 0)
	assert.Equal(t, "NaN", Float(math.NaN()))
	assert.Equal(t, "Infinity", Float(math.Inf(1)))
	assert.Equal(t, "-Infinity", Float(math.Inf(-1)))
}
