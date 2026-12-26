//go:build integration

package platformfeedback

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/notification/notifychannel"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// recordingSender records what a post queued, as the notification queue would.
type recordingSender struct{ docs []notification.Document }

func (r *recordingSender) NotifyChannel(_ context.Context, s notification.ChannelSend) (notification.ChannelResult, error) {
	r.docs = append(r.docs, s.Document)
	return notification.ChannelResult{Queued: 1}, nil
}

// oneChannel is a channel store holding one webhook channel.
type oneChannel struct{ notification.ChannelStore }

func (oneChannel) Get(_ context.Context, name string) (*notification.Channel, error) {
	if name != "ops-webhook" {
		return nil, notifychannel.ErrChannelNotFound
	}
	return &notification.Channel{Name: name, Kind: notification.ChannelKindWebhook, Enabled: true}, nil
}

// TestService_RealDB_PostFoldListAndRefuse is #2820 against the real schema:
// a post is stored and sent to the channel the settings name; three
// near-duplicates are one post counted three times and sent once; a refused
// post leaves its reason and never its text; the list, a post's reports and
// its status read back as written.
func TestService_RealDB_PostFoldListAndRefuse(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	sender := &recordingSender{}
	section := settingsjson.New[Settings](db, SectionName)
	svc := New(Deps{
		DB: db, Section: section, Sender: sender, Channels: oneChannel{},
		Detector: secretscan.Detector{Known: func(context.Context) ([]string, error) { return []string{"planted-secret-0001"}, nil }},
		// Every post's text is embedded the same, so a repeat folds by embedding.
		Embed: func(context.Context, string) ([]float32, error) { return []float32{1, 0, 0}, nil },
	})
	_, err := svc.SaveSettings(ctx, Settings{Enabled: true, Recipients: notification.Routing{Channels: []string{"ops-webhook"}}}, "admin@example.com")
	require.NoError(t, err)

	caller := Caller{Persona: "analyst", UserID: "u1", SessionID: "dps_session1"}
	first, err := svc.Submit(ctx, caller, validPost())
	require.NoError(t, err)
	assert.False(t, first.Folded)
	assert.Equal(t, 1, first.Channels)
	require.Len(t, sender.docs, 1)
	var data map[string]any
	require.NoError(t, json.Unmarshal(sender.docs[0].Data, &data))
	assert.Equal(t, "list the assets shared with me", data["trying_to"])

	for range 2 {
		again := validPost()
		again.TryingTo = "show the assets other people shared with me"
		got, err := svc.Submit(ctx, caller, again)
		require.NoError(t, err)
		assert.True(t, got.Folded)
		assert.Equal(t, first.ID, got.ID)
	}
	assert.Len(t, sender.docs, 1, "a repeat is counted, not sent again")

	page, err := svc.List(ctx, ListFilter{})
	require.NoError(t, err)
	require.Equal(t, 1, page.Total)
	assert.Equal(t, 3, page.Posts[0].ReportCount)
	assert.Equal(t, 1, page.Stats.Open)
	assert.Equal(t, 3, page.Stats.ReportsThisWeek)

	detail, err := svc.Get(ctx, first.ID)
	require.NoError(t, err)
	assert.Len(t, detail.Reports, 3)
	assert.Equal(t, []string{"mcp:call:abc123"}, detail.Reports[0].Calls)
	assert.Equal(t, []Delivery{}, detail.Deliveries, "the recording sender wrote no queue row")

	_, err = svc.Submit(ctx, caller, Post{TryingTo: "x", BlockedBy: "it printed planted-secret-0001"})
	var refusal *RefusedError
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, CodeSecret, refusal.Code)
	var leaked int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM platform_feedback WHERE trying_to || blocked_by || suggestion LIKE '%planted-secret%')
		     + (SELECT COUNT(*) FROM platform_feedback_refusals WHERE reason LIKE '%planted%')`).Scan(&leaked))
	assert.Zero(t, leaked, "a refused post left its text behind")
	page, err = svc.List(ctx, ListFilter{})
	require.NoError(t, err)
	assert.Equal(t, 1, page.Stats.RefusedThisWeek)

	require.NoError(t, svc.SetStatus(ctx, first.ID, StatusChange{Status: StatusPlanned}, "admin@example.com"))
	planned, err := svc.List(ctx, ListFilter{Status: StatusPlanned, Query: "shared"})
	require.NoError(t, err)
	require.Len(t, planned.Posts, 1)
	assert.ErrorIs(t, svc.SetStatus(ctx, "pfb_none", StatusChange{Status: StatusDone, Release: "v1"}, "a"), ErrNotFound)
	_, err = svc.Get(ctx, "pfb_none")
	assert.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, svc.Resend(ctx, first.ID, "ops-webhook"))
	require.Len(t, sender.docs, 2)
	assert.True(t, strings.HasPrefix(sender.docs[1].Key, keyPrefix+first.ID+":resend:"))
	var inv *InvalidError
	assert.ErrorAs(t, svc.Resend(ctx, first.ID, "other"), &inv)

	// Past the session limit of 5: the three above plus two more.
	for range 2 {
		p := validPost()
		p.TryingTo = "a distinct task " + strings.Repeat("z", len(sender.docs))
		svc.d.Embed = nil
		_, err := svc.Submit(ctx, caller, p)
		require.NoError(t, err)
	}
	_, err = svc.Submit(ctx, caller, Post{TryingTo: "one more", BlockedBy: "y"})
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, CodeLimit, refusal.Code)
}

// TestService_RealDB_ImprovementsRankAndClose is #2885 against the real
// schema: an improvement is stored with its fields and never folded onto a
// block; the ranked list puts the post more personas want first; a post
// marked shipped answers a repeat with its release, a declined one with its
// reason; the prompts an audit row recorded are counted per persona with the
// data note left out.
func TestService_RealDB_ImprovementsRankAndClose(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	svc := New(Deps{
		DB: db, Section: settingsjson.New[Settings](db, SectionName), Sender: &recordingSender{}, Channels: oneChannel{},
		Detector: secretscan.Detector{Known: func(context.Context) ([]string, error) { return nil, nil }},
	})
	_, err := svc.SaveSettings(ctx, Settings{Enabled: true}, "admin@example.com")
	require.NoError(t, err)

	imp := Post{Kind: KindImprovement, Tool: "manage_asset", Improvement: Improvement{
		Observed: "twelve calls to tag each asset", Proposal: "a bulk tag action", Benefit: "one call", BenefitKind: BenefitFewerCalls,
	}}
	a, err := svc.Submit(ctx, Caller{Persona: "analyst", SessionID: "dps_a"}, imp)
	require.NoError(t, err)
	_, err = svc.Submit(ctx, Caller{Persona: "engineer", SessionID: "dps_b"}, imp)
	require.NoError(t, err, "the same improvement from another persona is folded")
	block, err := svc.Submit(ctx, Caller{Persona: "analyst", SessionID: "dps_c"}, Post{TryingTo: "twelve calls to tag each asset", BlockedBy: "a bulk tag action"})
	require.NoError(t, err)
	assert.False(t, block.Folded, "a block is never folded onto an improvement")
	other, err := svc.Submit(ctx, Caller{Persona: "analyst", SessionID: "dps_d"}, Post{Kind: KindImprovement, Improvement: Improvement{
		Observed: "a script read the whole table", Proposal: "a columns parameter on trino_export", Benefit: "fewer tokens",
	}})
	require.NoError(t, err)

	ranked, err := svc.List(ctx, ListFilter{Kind: KindImprovement, Rank: true})
	require.NoError(t, err)
	require.Len(t, ranked.Posts, 2)
	top := ranked.Posts[0]
	assert.Equal(t, a.ID, top.ID)
	assert.Equal(t, 2, top.Personas)
	assert.Equal(t, 2, top.Sessions)
	assert.Equal(t, "a bulk tag action", top.Proposal)
	assert.Equal(t, BenefitFewerCalls, top.BenefitKind)
	assert.Equal(t, 2, ranked.Stats.ImprovementsOpen)
	assert.Equal(t, 1, ranked.Stats.Open)

	require.NoError(t, svc.SetStatus(ctx, a.ID, StatusChange{Status: StatusDone, Release: "v1.172.0"}, "admin@example.com"))
	_, err = svc.Submit(ctx, Caller{Persona: "analyst", SessionID: "dps_e"}, imp)
	var refusal *RefusedError
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, CodeShipped, refusal.Code)
	assert.Contains(t, refusal.Msg, "v1.172.0")
	require.NoError(t, svc.SetStatus(ctx, other.ID, StatusChange{Status: StatusDeclined, Reason: "trino_export already takes a query"}, "admin@example.com"))
	_, err = svc.Submit(ctx, Caller{Persona: "analyst", SessionID: "dps_f"}, Post{Kind: KindImprovement, Improvement: Improvement{
		Observed: "a script read the whole table", Proposal: "a columns parameter on trino_export", Benefit: "fewer tokens",
	}})
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, CodeDeclined, refusal.Code)
	assert.Contains(t, refusal.Msg, "already takes a query")
	got, err := svc.Get(ctx, other.ID)
	require.NoError(t, err)
	assert.Equal(t, "trino_export already takes a query", got.StatusReason)
	assert.Empty(t, got.StatusRelease)

	for _, label := range []string{"refusal", "missing", "pattern:similar_calls", "pattern:query_corrected"} {
		_, err := db.ExecContext(ctx, `INSERT INTO audit_logs (id, timestamp, request_id, tool_name, persona, success, feedback_prompt)
			VALUES (substr(md5(random()::text), 1, 32), NOW(), 'r', 'manage_asset', 'analyst', true, $1)`, label)
		require.NoError(t, err)
	}
	prompts, err := svc.Prompts(ctx, 7)
	require.NoError(t, err)
	var analyst PersonaPrompts
	for _, p := range prompts.Personas {
		if p.Persona == "analyst" {
			analyst = p
		}
	}
	assert.Equal(t, PromptKinds{Refusal: 1, Missing: 1, Pattern: 1}, analyst.Prompts, "the data note is not counted")
	assert.Equal(t, 3, analyst.Shown)
	assert.Equal(t, 3, analyst.Posts)
	list, err := svc.List(ctx, ListFilter{})
	require.NoError(t, err)
	assert.Equal(t, 3, list.Stats.PromptsThisWeek)
}

// TestService_RealDB_FacetsAndFailedDeliveries is #2923 against the real
// schema: the facets hold every status and tool of a kind whatever page or
// filter is read, and a post with a failed delivery is listed as such until
// the channel takes it.
func TestService_RealDB_FacetsAndFailedDeliveries(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	svc := New(Deps{DB: db, Section: settingsjson.New[Settings](db, SectionName), Sender: &recordingSender{}, Channels: oneChannel{}})
	empty, err := svc.List(ctx, ListFilter{Kind: KindBlocked})
	require.NoError(t, err)
	assert.Equal(t, Facets{Tools: []string{}}, empty.Facets)

	for _, p := range [][4]string{
		{"pfb_a", "blocked", "fetch", "open"},
		{"pfb_b", "blocked", "notify", "done"},
		{"pfb_c", "blocked", "", "declined"},
		{"pfb_d", "improvement", "search", "planned"},
	} {
		_, err := db.ExecContext(ctx, `INSERT INTO platform_feedback (id, kind, trying_to, blocked_by, tool, status) VALUES ($1, $2, 'x', 'y', $3, $4)`, p[0], p[1], p[2], p[3])
		require.NoError(t, err)
	}
	page, err := svc.List(ctx, ListFilter{Kind: KindBlocked, Status: StatusOpen, Tool: "fetch", Limit: 1})
	require.NoError(t, err)
	require.Len(t, page.Posts, 1)
	assert.Equal(t, Facets{Open: 1, Done: 1, Declined: 1, Tools: []string{"fetch", "notify"}}, page.Facets)

	recipient := ""
	deliver := func(key, channel, status string) {
		_, err := db.ExecContext(ctx, `INSERT INTO notifications (recipient, category, channel, status, payload)
			VALUES ($4, 'channel', $2, $3, jsonb_build_object('document', jsonb_build_object('key', $1::text)))`, key, channel, status, recipient)
		require.NoError(t, err)
	}
	failed := func() ListResponse {
		got, err := svc.List(ctx, ListFilter{Kind: KindBlocked, DeliveryFailed: true})
		require.NoError(t, err)
		return got
	}
	deliver(keyPrefix+"pfb_b", "ops", "failed")
	deliver(keyPrefix+"pfb_b", "chat", "failed")
	deliver(keyPrefix+"pfb_a", "ops", "sent")
	got := failed()
	require.Len(t, got.Posts, 1)
	assert.Equal(t, "pfb_b", got.Posts[0].ID)
	assert.Equal(t, 2, got.Stats.DeliveryFailures)
	assert.Equal(t, 1, got.Stats.BlockedFailed)
	assert.Zero(t, got.Stats.ImprovementsFailed)

	deliver(keyPrefix+"pfb_b:resend:1", "ops", "sent")
	assert.Equal(t, 1, failed().Stats.DeliveryFailures, "the other channel still has not taken it")
	recipient = "other@example.com"
	deliver(keyPrefix+"pfb_b:resend:2", "chat", "sent")
	assert.Equal(t, 1, failed().Stats.DeliveryFailures, "another address of the channel taking it is not this one taking it")
	recipient = ""
	deliver(keyPrefix+"pfb_b:resend:3", "chat", "sent")
	got = failed()
	assert.Empty(t, got.Posts)
	assert.Zero(t, got.Stats.DeliveryFailures)
}
