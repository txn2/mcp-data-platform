package toolhide

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/pkg/configstore"
)

// store is a database other servers write to between the read and the write:
// others is how often that happens.
type store struct {
	configstore.Store
	mode   string
	list   []string
	number int
	others int
	writes int
	fail   error
}

func (s *store) Mode() string { return s.mode }

func (s *store) Get(context.Context, string) (*configstore.Entry, error) {
	if s.list == nil {
		return nil, configstore.ErrNotFound
	}
	text, err := json.Marshal(s.list)
	if err != nil {
		return nil, fmt.Errorf("writing the list: %w", err)
	}
	return &configstore.Entry{Value: string(text)}, nil
}

func (s *store) Set(ctx context.Context, _, value, _ string) error {
	if s.fail != nil {
		return s.fail
	}
	if s.others > 0 {
		s.others--
		s.number++
		s.list = append(s.list, "from_another_server")
	}
	if err := basedon.Check(ctx, version(s.number), "", time.Time{}); err != nil {
		return err
	}
	s.number++
	s.writes++
	if err := json.Unmarshal([]byte(value), &s.list); err != nil {
		return fmt.Errorf("reading the list: %w", err)
	}
	return nil
}

func version(n int) string { return strconv.Itoa(n) }

func (s *store) Versions(context.Context, string, string) ([]configlog.Latest, error) {
	if s.number == 0 {
		return nil, nil
	}
	return []configlog.Latest{{Version: version(s.number), ChangedBy: "sam@example.com"}}, nil
}

func service(s *store) *Service {
	return &Service{Store: s, Hide: func(context.Context) []string { return s.list }, Show: func() []string { return nil }}
}

func TestSeveralToolsAreOneChange(t *testing.T) {
	db := &store{mode: "database", list: []string{"crm__delete_*", "old"}}
	s := service(db)
	out, err := s.Change(t.Context(), "sam@example.com", true, []string{"a", "crm__delete_note", "b", "old"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, out.Applied)
	assert.Equal(t, "The tool is already hidden.", out.Skipped["crm__delete_note"])
	assert.Equal(t, 1, db.writes, "one entry of the Change Log")
	assert.Equal(t, []string{"a", "b", "crm__delete_*", "old"}, db.list)

	// The opposite change of what was applied takes it back.
	back, err := s.Change(t.Context(), "sam@example.com", false, out.Applied)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, back.Applied)
	assert.Equal(t, []string{"crm__delete_*", "old"}, db.list)

	none, err := s.Change(t.Context(), "sam@example.com", false, []string{"crm__delete_note", "shown"})
	require.NoError(t, err)
	assert.Empty(t, none.Applied)
	assert.Equal(t, "The rule crm__delete_* hides this tool.", none.Skipped["crm__delete_note"])
	assert.Equal(t, "The tool is already visible.", none.Skipped["shown"])
	assert.Equal(t, 2, db.writes, "nothing to change writes nothing")
}

func TestAnotherServersChangeIsKept(t *testing.T) {
	db := &store{mode: "database", list: []string{"old"}, number: 1, others: 1}
	_, err := service(db).Change(t.Context(), "sam@example.com", true, []string{"a"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "from_another_server", "old"}, db.list)

	db = &store{mode: "database", number: 1, others: 9, list: []string{}}
	_, err = service(db).Change(t.Context(), "sam@example.com", true, []string{"a"})
	var stale *basedon.StaleError
	assert.ErrorAs(t, err, &stale, "it gives up")
}

func TestWhatCannotBeChanged(t *testing.T) {
	_, err := service(&store{mode: "file"}).Change(t.Context(), "", true, []string{"a"})
	assert.ErrorIs(t, err, ErrReadOnly)
	_, err = service(&store{mode: "database", fail: errors.New("disk full")}).Change(t.Context(), "", true, []string{"a"})
	assert.ErrorContains(t, err, "disk full")
}

func TestWhyAToolIsHidden(t *testing.T) {
	r := Rules{Hide: []string{"crm__delete_*", "crm__delete_note", "old", "["}, Show: nil}
	assert.Nil(t, r.Of("search"))
	assert.Equal(t, &Hidden{Why: ByName}, r.Of("old"))
	assert.Equal(t, &Hidden{Why: ByRule, Rule: "crm__delete_*"}, r.Of("crm__delete_note"), "taking its name off the list would not show it")
	r.Show = []string{"trino_*"}
	assert.Equal(t, &Hidden{Why: ByFile}, r.Of("search"))
	assert.Nil(t, r.Of("trino_query"))
}

func TestVersionsAreOptional(t *testing.T) {
	last, known, err := LastOf(t.Context(), &store{}, "k")
	require.NoError(t, err)
	assert.True(t, known)
	assert.Equal(t, configlog.NeverChanged, last.Version)
	_, known, err = LastOf(t.Context(), nil, "k")
	require.NoError(t, err)
	assert.False(t, known)
}
