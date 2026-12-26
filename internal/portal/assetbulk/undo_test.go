package assetbulk

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalnoop"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// kept is the step a bulk action stored.
type kept struct {
	kind  string
	items []bulkroute.Back
}

func (k *kept) Match(v driver.Value) bool {
	raw, ok := v.([]byte)
	return ok && json.Unmarshal(raw, &k.items) == nil
}

type kindOf struct{ k *kept }

func (o kindOf) Match(v driver.Value) bool { o.k.kind, _ = v.(string); return true }

// applied runs req as the owner of mine1 and mine2 on routes that answer every
// request with says, and returns what is kept to take it back.
func applied(t *testing.T, store assets, says string, expect func(sqlmock.Sqlmock), req Request) (Result, *kept) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	if expect != nil {
		expect(mock)
	}
	k := &kept{}
	mock.ExpectExec("INSERT INTO undo_steps").WithArgs(sqlmock.AnyArg(), kindOf{k}, sqlmock.AnyArg(), "ann@example.com", k, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	routes := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(says)) })
	a := New(routes, Config{Assets: store, DB: db, Steps: undo.New(db)}, access.New(access.Config{Assets: store, Shares: portalnoop.NewShareStore()}))
	return a.Apply(asked(), &access.User{UserID: "u1", Email: "ann@example.com"}, req), k
}

func TestWhatTakesAnActionBack(t *testing.T) {
	store, _ := fixture()
	store.rows["mine2"].Status = &portaldomain.AssetStatus{Value: "deprecated", Note: "use the new one", ReplacedBy: "mine1"}
	one, two := []string{"mine1"}, []string{"mine1", "mine2"}
	for name, tc := range map[string]struct {
		req    Request
		says   string
		expect func(sqlmock.Sqlmock)
		kind   string
		back   string
	}{
		"tags go back to what they were, and one that had them has nothing to take back": {
			Request{Action: ActionAddTags, AssetIDs: two, Tags: []string{"FINANCE", "q3"}},
			`{}`, nil, "bulk.asset",
			`[{"id":"mine2","calls":[{"Method":"PUT","Path":"/api/v1/portal/assets/mine2","Body":{"tags":[]}}]}]`,
		},
		"a status that was there is set again, and one that was not is cleared": {
			Request{Action: ActionSetStatus, AssetIDs: two, Status: "published"},
			`{}`, nil, "bulk.asset",
			`[{"id":"mine1","calls":[{"Method":"DELETE","Path":"/api/v1/portal/assets/mine1/status","Body":null}]},
			  {"id":"mine2","calls":[{"Method":"PUT","Path":"/api/v1/portal/assets/mine2/status","Body":{"status":"deprecated","note":"use the new one","replaced_by":"mine1"}}]}]`,
		},
		"an asset leaves the collection again": {
			Request{Action: ActionAddToCollection, AssetIDs: one, CollectionID: "c"},
			`{"item":{"id":"i/1"}}`, nil, "bulk.added.asset",
			`[{"id":"mine1","calls":[{"Method":"DELETE","Path":"/api/v1/portal/collections/c/items/i%2F1","Body":null}]}]`,
		},
		"a share is revoked": {
			Request{Action: ActionShare, AssetIDs: one, Shares: []ShareSpec{{SharedWithPersona: "finance"}}},
			`{"share":{"id":"s1"},"outcome":"created"}`, nil, "bulk.added.asset",
			`[{"id":"mine1","calls":[{"Method":"DELETE","Path":"/api/v1/portal/shares/s1","Body":null}]}]`,
		},
		"a project it was in before keeps it": {
			Request{Action: ActionAddToProject, AssetIDs: one, ProjectIDs: []string{"p1", "p2"}},
			`{}`, func(m sqlmock.Sqlmock) {
				m.ExpectQuery("project_links").WillReturnRows(sqlmock.NewRows([]string{"i", "p"}).AddRow("mine1", "p2"))
			}, "bulk.added.asset",
			`[{"id":"mine1","calls":[{"Method":"DELETE","Path":"/api/v1/portal/projects/p1/links?item=mine1&kind=asset","Body":null}]}]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			res, k := applied(t, store, tc.says, tc.expect, tc.req)
			assert.Equal(t, tc.req.AssetIDs, res.Applied)
			require.NotNil(t, res.Undo)
			assert.Equal(t, tc.kind, k.kind)
			var want []bulkroute.Back
			require.NoError(t, json.Unmarshal([]byte(tc.back), &want))
			require.Len(t, k.items, len(want))
			for i := range want {
				assert.Equal(t, want[i].ID, k.items[i].ID)
				assert.Equal(t, want[i].Calls, k.items[i].Calls)
			}
		})
	}
}

func TestNothingToTakeBack(t *testing.T) {
	store, _ := fixture()
	for name, tc := range map[string]struct {
		req  Request
		says string
	}{
		"Trash gives them back":      {Request{Action: ActionDelete, AssetIDs: []string{"mine1"}}, `{}`},
		"the tags were there":        {Request{Action: ActionAddTags, AssetIDs: []string{"mine1"}, Tags: []string{"finance"}}, `{}`},
		"it was in the collection":   {Request{Action: ActionAddToCollection, AssetIDs: []string{"mine1"}, CollectionID: "c"}, `{}`},
		"they had the share already": {Request{Action: ActionShare, AssetIDs: []string{"mine1"}, Shares: []ShareSpec{{SharedWithPersona: "p"}}}, `{"share":{"id":"s1"},"outcome":"unchanged"}`},
	} {
		res, k := applied(t, store, tc.says, nil, tc.req)
		assert.Equal(t, []string{"mine1"}, res.Applied, name)
		assert.Nil(t, res.Undo, name)
		assert.Empty(t, k.items, name)
	}
}

// failing cannot read several assets.
type failing struct{ assets }

func (failing) GetByIDs(context.Context, []string) (map[string]*portaldomain.Asset, error) {
	return nil, errors.New("down")
}

// A status can be set without knowing what it was, and then not taken back.
// Tags cannot: what is not known would be lost.
func TestWhatWasCannotBeRead(t *testing.T) {
	store, user := fixture()
	rt := &routes{}
	api := New(rt.handler(store), Config{Assets: failing{store}, Steps: undo.New(nil)}, access.New(access.Config{Assets: store, Shares: portalnoop.NewShareStore()}))
	res := api.Apply(asked(), user, Request{Action: ActionSetStatus, AssetIDs: []string{"mine1"}, Status: "draft"})
	assert.Equal(t, []string{"mine1"}, res.Applied)
	assert.Nil(t, res.Undo)
	res = api.Apply(asked(), user, Request{Action: ActionAddTags, AssetIDs: []string{"mine1"}, Tags: []string{"new"}})
	assert.Empty(t, res.Applied)
	assert.Len(t, res.Skipped, 1)
	assert.NotContains(t, rt.served, "PUT /api/v1/portal/assets/mine1")
	_, err := api.now(t.Context(), []string{"mine1"})
	assert.Error(t, err)
}

func TestUndoneOnlyAsLongAsItIsAsTheActionMadeIt(t *testing.T) {
	store, _ := fixture()
	api := &API{cfg: Config{Assets: store}}
	read := func() string {
		now, err := api.now(t.Context(), []string{"mine1"})
		require.NoError(t, err)
		return now["mine1"]
	}
	before := read()
	store.rows["mine1"].Status = &portaldomain.AssetStatus{Value: "draft"}
	drafted := read()
	assert.NotEqual(t, before, drafted)
	store.rows["mine1"].Status.Note = "until Monday"
	assert.NotEqual(t, drafted, read())
	store.rows["mine1"].Tags = nil
	assert.NotEqual(t, drafted, read())
}

func TestReason(t *testing.T) {
	text := func(s string) mcp.Content { return &mcp.TextContent{Text: s} }
	for want, content := range map[string][]mcp.Content{
		"only the owner can do that": {text(" "), text(`{"error":"only the owner can do that"}`)},
		"plain words":                {&mcp.ImageContent{}, text(" plain words\n")},
		`{"status":"no"}`:            {text(`{"status":"no"}`)},
		"refused":                    nil,
	} {
		assert.Equal(t, want, Reason(&mcp.CallToolResult{Content: content}))
	}
}
