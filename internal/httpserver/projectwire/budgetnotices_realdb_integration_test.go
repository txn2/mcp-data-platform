//go:build integration

package projectwire

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestBudgetNoticesAsTheServerStartsThemRealDB (#3738): an entry a person
// records past 80% of a budget is in the Inbox of the project's Lead and of the
// assignee, whose access comes from the persona they hold, and in the audit log
// without a figure; an email about it goes only to somebody who reads it now.
func TestBudgetNoticesAsTheServerStartsThemRealDB(t *testing.T) {
	assert.Nil(t, BudgetNotices(nil, nil))
	assert.Nil(t, BudgetNotices(&platform.Platform{}, nil))
	BudgetNotices(nil, nil).Start(t.Context())()

	o := opened(t)
	o.admin(200, http.MethodPost, "/attribute-groups", `{"label":"Planning","kinds":["work_item"],"on_every_work_item":true}`)
	o.admin(200, http.MethodPost, "/attribute-groups/planning/attributes", `{"label":"Hours budget","type":"duration"}`)
	made := o.admin(201, http.MethodPost, "/logs", timeLog)
	o.admin(200, http.MethodPut, "/logs/time", `{"log":{"label":"Time","on":["project","epic","work_item"],"every_project":true,"others":"leads",
		"fields":[{"id":"`+str(within(made["fields"], 0, "id"))+`","key":"hours","label":"Hours","type":"duration"},{"key":"rate","label":"Rate","type":"money","visibility":"managers"}],
		"budget":{"field":"hours","attribute":"planning.hours-budget"}}}`)
	item := o.work(sam, o.web, `{"title":"Order the tills","assignee":"`+sam+`"}`)
	o.ask(priya, 200, http.MethodPatch, "/projects/"+o.web+"/work/"+str(item["reference"]), `{"attributes":{"planning":{"hours-budget":"2h"}}}`)
	o.ask(sam, 201, http.MethodPost, "/log-entries", `{"entries":[{"log":"time","kind":"work_item","id":"`+str(item["id"])+`","values":{"hours":"1h 40m"}}]}`)

	notify, err := notifydelivery.New(notifydelivery.Config{DB: o.p.DB()})
	require.NoError(t, err)
	t.Cleanup(notify.Stop)
	o.exec(`UPDATE project_budget_changes SET changed_at = NOW() - INTERVAL '1 minute'`)
	teller := BudgetNotices(o.p, notify)
	teller.BaseURL = "https://portal.example.com"
	stop := teller.Start(t.Context())
	inbox := func() map[string]notification.Payload {
		rows, err := o.p.DB().QueryContext(t.Context(), `SELECT recipient, payload FROM notifications WHERE category = 'budget'`)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		out := map[string]notification.Payload{}
		for rows.Next() {
			var who string
			var raw []byte
			var p notification.Payload
			require.NoError(t, rows.Scan(&who, &raw))
			require.NoError(t, json.Unmarshal(raw, &p))
			out[who] = p
		}
		require.NoError(t, rows.Err())
		return out
	}
	require.Eventually(t, func() bool { return len(inbox()) == 2 }, 20*time.Second, 50*time.Millisecond)
	stop()
	told := inbox()
	for _, who := range []string{priya, sam} {
		p := told[who]
		require.NotNil(t, p.Budget, who)
		assert.Equal(t, []any{80, "hours", "1h 40m", "2h", item["reference"]}, []any{p.Budget.Percent, p.Budget.Of, p.Budget.Used, p.Budget.Budget, p.Budget.Reference}, who)
		assert.Equal(t, "https://portal.example.com/portal/projects/"+o.web+"/work/"+str(item["reference"]), p.Link, who)
	}

	var detail string
	require.Eventually(t, func() bool {
		return o.p.DB().QueryRowContext(t.Context(), `SELECT user_email || ' ' || parameters::text FROM audit_logs WHERE parameters->>'action' = 'tell_budget'`).Scan(&detail) == nil
	}, 10*time.Second, 50*time.Millisecond)
	assert.Contains(t, detail, "platform ")
	assert.Contains(t, detail, `"percent": 80`)
	assert.Contains(t, detail, "planning.hours-budget")
	assert.NotContains(t, detail, "1h 40m")

	// What the server asks before each email.
	row := notification.Notification{Recipient: sam, Category: notification.CategoryBudget, Payload: told[sam]}
	judge := BudgetNotices(o.p, notify).MayRead
	mayRead := func(n notification.Notification) bool {
		t.Helper()
		may, err := judge(context.Background(), n)
		require.NoError(t, err)
		return may
	}
	assert.True(t, mayRead(row))
	o.exec(`UPDATE users SET roles = '["client"]' WHERE email = $1`, sam)
	assert.False(t, mayRead(row), "an outside persona opens no project of a persona")
	o.exec(`UPDATE users SET roles = '["web"]' WHERE email = $1`, sam)
	assert.True(t, mayRead(row))
	o.exec(`UPDATE attributes SET visibility = 'managers' WHERE key = 'hours-budget'`)
	assert.False(t, mayRead(row), "the budget is for Leads now")
	row.Recipient = priya
	assert.True(t, mayRead(row))
}
