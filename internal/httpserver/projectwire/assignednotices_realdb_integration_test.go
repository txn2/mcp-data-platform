//go:build integration

package projectwire

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestAssignedNoticesAsTheServerStartsThemRealDB (#3756): an item assigned in the
// portal or through manage_project is told to its assignee, whose access comes from
// the persona they hold, and to nobody else; and an email about it goes only to
// somebody who opens it now.
func TestAssignedNoticesAsTheServerStartsThemRealDB(t *testing.T) {
	assert.Nil(t, AssignedNotices(nil, nil))
	assert.Nil(t, AssignedNotices(&platform.Platform{}, nil))
	assert.Nil(t, assigning(nil))

	o := opened(t)
	told := func() []notification.Notification {
		rows, err := o.p.DB().QueryContext(t.Context(), `SELECT recipient, category, payload FROM notifications ORDER BY id`)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		var out []notification.Notification
		for rows.Next() {
			var n notification.Notification
			var raw []byte
			require.NoError(t, rows.Scan(&n.Recipient, &n.Category, &raw))
			require.NoError(t, json.Unmarshal(raw, &n.Payload))
			out = append(out, n)
		}
		require.NoError(t, rows.Err())
		return out
	}
	item := o.work(priya, o.web, `{"title":"Order the tills","assignee":"`+sam+`"}`)
	o.work(priya, o.web, `{"title":"Her own","assignee":"`+priya+`"}`)
	got := told()
	require.Len(t, got, 1)
	assert.Equal(t, []string{sam, notification.CategoryAssigned, priya + " assigned “Order the tills” to you"}, []string{got[0].Recipient, got[0].Category, notifyrender.Subject(got[0])})
	assert.Equal(t, []string{str(item["id"]), str(item["reference"]), "Website"}, []string{got[0].Payload.ItemID, got[0].Payload.Assigned.Reference, got[0].Payload.Assigned.Project})

	// A tool's call with several items. The key it is made with acts as itself.
	entries := []map[string]any{}
	for i := range 3 {
		entries = append(entries, map[string]any{"title": fmt.Sprintf("Item %d", i), "assignee": sam})
	}
	o.answered(priya, map[string]any{"command": "work_create", "project": o.web, "work_items": entries})
	got = told()
	require.Len(t, got, 2)
	assert.Equal(t, "priya@apikey.local assigned 3 work items to you", notifyrender.Subject(got[1]))

	notify, err := notifydelivery.New(notifydelivery.Config{DB: o.p.DB()})
	require.NoError(t, err)
	t.Cleanup(notify.Stop)
	AssignedNotices(o.p, notify)
	mayTell := func() bool {
		t.Helper()
		may, err := notify.MayTell(t.Context(), got[0])
		require.NoError(t, err)
		return may
	}
	assert.True(t, mayTell())
	o.exec(`UPDATE users SET roles = '["client"]' WHERE email = $1`, sam)
	assert.False(t, mayTell(), "an outside persona opens no project of a persona")
	o.exec(`UPDATE users SET roles = '["web"]' WHERE email = $1`, sam)
	assert.True(t, mayTell())
	o.ask(priya, http.StatusOK, http.MethodPatch, "/projects/"+o.web+"/work/"+str(item["reference"]), `{"assignee":""}`)
	assert.False(t, mayTell(), "it is not his any more")
}
