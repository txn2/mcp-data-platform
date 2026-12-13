package personfind

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

// columns is a directory that matches one substring against one column at a
// time, as the store does.
type columns struct {
	people []user.User
	total  int
	err    error
}

func (c *columns) List(_ context.Context, f user.Filter) ([]user.User, int, error) {
	if c.err != nil {
		return nil, 0, c.err
	}
	var out []user.User
	q := strings.ToLower(f.Query)
	for _, p := range c.people {
		if strings.Contains(strings.ToLower(p.Email), q) || strings.Contains(strings.ToLower(p.FirstName), q) ||
			strings.Contains(strings.ToLower(p.LastName), q) {
			out = append(out, p)
		}
	}
	return out, max(len(out), c.total), nil
}

func directory() *columns {
	return &columns{people: []user.User{
		{Email: "john.smith@example.com", FirstName: "John", LastName: "Smith"},
		{Email: "john.baker@example.com", FirstName: "John", LastName: "Baker"},
		{Email: "zeta@example.com"},
	}}
}

func TestOne(t *testing.T) {
	ctx := context.Background()
	p, err := One(ctx, directory(), "John Smith")
	require.NoError(t, err, "a full name matches no one column, and narrows by every word")
	assert.Equal(t, "john.smith@example.com", p.Email)

	for _, query := range []string{"nobody", "John Nobody", "  "} {
		_, err = One(ctx, directory(), query)
		require.ErrorIs(t, err, ErrNobody, query)
	}

	_, err = One(ctx, directory(), "john")
	assert.EqualError(t, err, `more than one person matches "john" (2): `+
		`John Baker <john.baker@example.com>, John Smith <john.smith@example.com>; name one of them by email address`)
}

// A directory with more matches than the lookup read may hold another person
// of the name, so neither one match nor none is an answer.
func TestOne_IsCertainOnlyWhenEveryMatchWasRead(t *testing.T) {
	const unsure = "matches too many people in the user directory to be sure who is meant; name the person by email address"
	for name, tc := range map[string]struct {
		query string
		total int
		want  string
		err   string
	}{
		"cut short, one of a full name": {query: "John Smith", total: 900, err: unsure},
		"cut short, one of a word":      {query: "zeta", total: 900, err: unsure},
		"cut short, none":               {query: "John Nobody", total: 900, err: unsure},
		"cut short, several":            {query: "john", total: 900, err: "(2 or more)"},
		"all read, one":                 {query: "John Smith", want: "john.smith@example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			d := directory()
			d.total = tc.total
			p, err := One(context.Background(), d, tc.query)
			assert.Equal(t, tc.want, p.Email)
			if tc.err == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.err)
			assert.NotErrorIs(t, err, ErrNobody)
		})
	}
}

// Someone whose whole name is in one column does not hide the person whose
// name is split over two.
func TestOne_SeesANameHoweverItIsStored(t *testing.T) {
	d := directory()
	d.people = append(d.people, user.User{Email: "js@example.com", FirstName: "John Smith"})
	_, err := One(context.Background(), d, "John Smith")
	require.ErrorContains(t, err, "js@example.com")
	require.ErrorContains(t, err, "john.smith@example.com")
}

func TestOne_ListsNoMoreThanTheCandidateLimit(t *testing.T) {
	d := &columns{}
	for i := range candidateLimit + 5 {
		d.people = append(d.people, user.User{Email: fmt.Sprintf("sam%02d@example.com", i)})
	}
	_, err := One(context.Background(), d, "sam")
	require.ErrorContains(t, err, "(25 or more)")
	assert.NotContains(t, err.Error(), "sam25@example.com")
}

func TestOne_NamesTheFailedLookup(t *testing.T) {
	_, err := One(context.Background(), &columns{err: errors.New("down")}, "john smith")
	require.ErrorContains(t, err, `looking up "john smith" in the user directory`)
	assert.NotErrorIs(t, err, ErrNobody)
}

func TestNameAndDescribe(t *testing.T) {
	assert.Equal(t, "zeta@example.com", Name(user.User{Email: "zeta@example.com"}))
	assert.Equal(t, "Dana Reyes", Name(user.User{Email: "d@example.com", FirstName: "Dana", LastName: "Reyes"}))
	assert.Equal(t, "smith", longestWord([]string{"jo", "smith", "b"}))
	assert.Equal(t, []string{"Alpha Andersson <alpha@example.com>", "zeta@example.com"}, describe([]user.User{
		{Email: "zeta@example.com"},
		{Email: "alpha@example.com", FirstName: "Alpha", LastName: "Andersson"},
	}))
}
