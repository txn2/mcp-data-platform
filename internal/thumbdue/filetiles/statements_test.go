package filetiles

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var placeholder = regexp.MustCompile(`\$(\d+)`)

// Every value a statement is given is asked for, and none that is missing:
// the predicate is numbered differently in each statement.
func TestStatementsBindEveryValue(t *testing.T) {
	statements := map[string]func() (string, []any){
		"claim":   func() (string, []any) { return Claim("id, mime_type", 4, time.Minute, 25) },
		"clear":   func() (string, []any) { return Clear(4, 25) },
		"backlog": func() (string, []any) { return Backlog(4) },
	}
	for name, build := range statements {
		t.Run(name, func(t *testing.T) {
			query, args := build()
			asked := map[int]bool{}
			for _, m := range placeholder.FindAllStringSubmatch(query, -1) {
				n, err := strconv.Atoi(m[1])
				require.NoError(t, err)
				asked[n] = true
			}
			assert.Len(t, asked, len(args))
			for n := range args {
				assert.True(t, asked[n+1], "value %d is not used", n+1)
			}
			assert.Contains(t, args, 4, "the renderer's generation is compared")
		})
	}
}

// The placeholders of the claim name the values they stand for.
func TestClaimPlaces(t *testing.T) {
	query, args := Claim("id, mime_type", 4, 90*time.Second, 25)
	assert.Regexp(t, `RETURNING id, mime_type, thumbnail_attempts$`, query)
	assert.Contains(t, query, "make_interval(secs => $1)")
	assert.EqualValues(t, 90, args[0])
	assert.Contains(t, query, "thumbnail_renderer < $4")
	assert.Equal(t, 4, args[3])
	assert.Contains(t, query, "LIMIT $6")
	assert.Equal(t, 25, args[5])

	query, args = Clear(4, 25)
	assert.Contains(t, query, "thumbnail_renderer < $3")
	assert.Equal(t, 4, args[2])
	assert.Contains(t, query, "LIMIT $6")
	assert.Equal(t, 25, args[5])
}

func TestSweepSaysWhatFailed(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	lost := errors.New("connection lost")
	mock.ExpectQuery("pg_try_advisory_lock").WillReturnError(lost)
	n, err := Sweep(context.Background(), db, 4)
	require.ErrorIs(t, err, lost)
	assert.Contains(t, err.Error(), "files owed a preview")
	assert.Zero(t, n)

	mock.ExpectQuery("pg_try_advisory_lock").WillReturnRows(sqlmock.NewRows([]string{"held"}).AddRow(false))
	n, err = Sweep(context.Background(), db, 4)
	require.NoError(t, err, "another replica is at it")
	assert.Zero(t, n)
}
