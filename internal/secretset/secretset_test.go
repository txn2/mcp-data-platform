package secretset

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

const value = "pw-Correct+Horse/42"

type memAudit struct {
	events []middleware.AuditEvent
	fail   error
}

func (m *memAudit) Log(_ context.Context, e middleware.AuditEvent) error {
	m.events = append(m.events, e)
	return m.fail
}

type memTarget struct {
	held, actor string
	at          time.Time
	err         error
}

func (m *memTarget) Store(_ context.Context, v, actor string, at time.Time) error {
	if m.err != nil {
		return m.err
	}
	m.held, m.actor, m.at = v, actor, at
	return nil
}
func (*memTarget) Kind() string { return "mailbox_password" }
func (*memTarget) Name() string { return "team-inbox" }

// forms is every way the value could be written into a sink.
func forms(v string) []string {
	j, _ := json.Marshal(v)
	return []string{v, base64.StdEncoding.EncodeToString([]byte(v)), hex.EncodeToString([]byte(v)), url.QueryEscape(v), strings.Trim(string(j), `"`)}
}

func assertNoValue(t *testing.T, where any) {
	t.Helper()
	text := fmt.Sprintf("%+v", where)
	for _, f := range forms(value) {
		assert.NotContains(t, text, f)
	}
}

func TestSetStoresAndAnswersOnlyAReceipt(t *testing.T) {
	now := time.Date(2026, 12, 16, 14, 2, 0, 0, time.UTC)
	audit := &memAudit{}
	target := &memTarget{}
	s := Setter{Audit: audit, Source: "portal", Now: func() time.Time { return now }}
	got, err := s.Set(context.Background(), target, value, "lee@example.com")
	require.NoError(t, err)
	assert.Equal(t, Receipt{Set: true, SetBy: "lee@example.com", SetAt: now}, got)
	assert.Equal(t, value, target.held)
	assert.Equal(t, now, target.at)
	require.Len(t, audit.events, 1)
	ev := audit.events[0]
	assert.Equal(t, ToolName, ev.ToolName)
	assert.Equal(t, "portal", ev.Source)
	assert.True(t, ev.Success)
	assert.Equal(t, map[string]any{"kind": "mailbox_password", "name": "team-inbox"}, ev.Parameters)
	assertNoValue(t, got)
	assertNoValue(t, ev)
}

func TestSetRefusals(t *testing.T) {
	audit := &memAudit{}
	s := Setter{Audit: audit}
	for _, bad := range []string{"", strings.Repeat("x", MaxValueBytes+1), "a\x00b", string([]byte{0xff, 0xfe})} {
		_, err := s.Set(context.Background(), &memTarget{}, bad, "lee@example.com")
		require.ErrorIs(t, err, ErrInvalid)
	}
	require.Len(t, audit.events, 4, "a refused set is recorded too")
	assert.False(t, audit.events[0].Success)

	_, err := s.Set(context.Background(), &memTarget{err: errors.New("not the setter")}, value, "pat@example.com")
	require.ErrorContains(t, err, "not the setter")
	last := audit.events[len(audit.events)-1]
	assert.Equal(t, "not the setter", last.ErrorMessage)
	assertNoValue(t, last)
}

func TestRemovedAndAuditFailure(t *testing.T) {
	audit := &memAudit{fail: errors.New("audit down")}
	s := Setter{Audit: audit, Source: "script"}
	s.Removed(context.Background(), &memTarget{}, "lee@example.com", nil)
	require.Len(t, audit.events, 1)
	assert.Equal(t, DeleteToolName, audit.events[0].ToolName)

	quiet := Setter{}
	quiet.Removed(context.Background(), &memTarget{}, "lee@example.com", nil)
	got, err := quiet.Set(context.Background(), &memTarget{}, value, "lee@example.com")
	require.NoError(t, err)
	assert.False(t, got.SetAt.IsZero(), "the default clock stamps the set")
}
