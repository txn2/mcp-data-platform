//go:build integration

package accessreqwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
)

// TestSiteRequest_RealDB asks for a site as its own address does, and answers
// as its owner (#3535): the approval opens the one environment that was asked
// for beside those the person had, an undo leaves what they had, and only the
// owner is asked.
func TestSiteRequest_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	for _, q := range []string{
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('site_1', 'news', 'owner@example.com', 'owner@example.com')`,
		`INSERT INTO site_environments (site_id, name) VALUES ('site_1', 'dev'), ('site_1', 'prod'), ('site_1', 'qa') ON CONFLICT DO NOTHING`,
		`INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES ('site_1', 'kim@example.com', 'view', '{qa}', 'owner@example.com')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	svc := &sitesvc.Service{Store: sitestore.New(db)}
	noAdmin := func([]string) bool { return false }
	sites := &siteAccess{sites: svc, isAdmin: noAdmin, address: func(st *site.Site, env string) string { return "https://" + st.Name + "--" + env }}
	steps := undo.New(db)
	deps := accessreq.Deps{
		Store: accessreq.NewStore(db), Steps: steps, Resolve: stores{sites: sites}.resolve, ShareSite: sites.share, Unshare: unshare,
		IsAdmin: func(*access.User) bool { return false }, MayGive: stores{sites: sites}.mayGive,
	}
	mux := http.NewServeMux()
	pass := func(h http.Handler) http.Handler { return h }
	accessreq.Register(mux, pass, pass, deps)
	steps.Mount(mux, undo.Portal{SignedIn: pass, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	do := func(user, method, path, body string) (int, map[string]any) {
		r := httptest.NewRequestWithContext(access.ContextWithUser(ctx, &access.User{UserID: user, Email: user + "@example.com"}), method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	opens := func(email string) []string {
		var envs pq.StringArray
		_ = db.QueryRowContext(ctx, `SELECT environments FROM site_grants WHERE site_id = 'site_1' AND email = $1`, email).Scan(&envs)
		return envs
	}

	for who, had := range map[string][]string{"sam": nil, "kim": {"qa"}} {
		require.NoError(t, deps.AskSite(ctx, &access.User{UserID: who, Email: who + "@example.com"}, "site_1", "prod", "Please."))
		_, out := do("lee", http.MethodGet, "/api/v1/portal/access-requests", "")
		assert.Empty(t, out["requests"], "a member who does not own the site is asked nothing")
		_, out = do("owner", http.MethodGet, "/api/v1/portal/access-requests?target_type=site&target_id=site_1", "")
		asked, _ := out["requests"].([]any)
		require.Len(t, asked, 1)
		req, _ := asked[0].(map[string]any)
		assert.Equal(t, "news", req["target_name"])
		assert.Equal(t, "prod", req["environment"])
		assert.Nil(t, req["gone"])

		id, _ := req["id"].(string)
		code, out := do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", `{"permission":"viewer"}`)
		require.Equal(t, http.StatusOK, code, out)
		assert.Equal(t, append(append([]string{}, had...), "prod"), opens(who+"@example.com"))
		a, err := svc.Store.SiteAccess(ctx, "site_1", "prod", who+"@example.com", "")
		require.NoError(t, err)
		assert.True(t, a.ByEmail)
		a, err = svc.Store.SiteAccess(ctx, "site_1", "dev", who+"@example.com", "")
		require.NoError(t, err)
		assert.False(t, a.ByEmail, "no more than was asked for")

		ticket, _ := out["undo"].(map[string]any)
		undoID, _ := ticket["id"].(string)
		require.NotEmpty(t, undoID)
		code, out = do("owner", http.MethodPost, "/api/v1/portal/undo/"+undoID, "")
		require.Less(t, code, 300, out)
		assert.Equal(t, had, opens(who+"@example.com"))
		require.NoError(t, func() error { _, err := db.ExecContext(ctx, `DELETE FROM access_requests`); return err }())
	}
	assert.Equal(t, "https://news--prod", sites.link(ctx, "site_1", "prod"))
}
