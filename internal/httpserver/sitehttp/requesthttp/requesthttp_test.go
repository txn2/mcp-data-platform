package requesthttp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterequests"
	"github.com/txn2/mcp-data-platform/internal/site/sitestatus"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

// queue is an approved redirect of prod and a declined one of stage.
type queue struct{}

func (queue) List(context.Context, approval.Filter) ([]approval.Request, error) {
	at := time.Now()
	stamp := sitestatus.Stamp(site.EnvironmentStatus{RedirectTo: "https://sale.example.com"})
	return []approval.Request{
		{ID: "apr_1", Purpose: approval.PurposeSiteRedirect, Target: site.EnvProd, SourceSHA256: stamp, Status: approval.StatusApproved, CreatedAt: at, DecidedAt: &at},
		{ID: "apr_2", Purpose: approval.PurposeSiteRedirect, Target: sitetest.Stage, SourceSHA256: stamp, Status: approval.StatusDenied, CreatedAt: at, DecidedAt: &at},
	}, nil
}

func TestRequests(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)
	w := sitetest.New()
	w.Queue.Approved = true
	Register(w.Mux, Deps{Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Requests: &siterequests.Service{Approvals: queue{}, Domains: w.Store, DB: db, Ops: w.Ops}})
	ctx := t.Context()
	assert.Empty(t, w.Refuses(ctx, "POST /requests/apr_1/carry-out", "PUT /requests/apr_1/hidden", "DELETE /requests/apr_1/hidden"))
	do := func(method, path string) (int, string) {
		mock.ExpectQuery("FROM site_deployments").WillReturnRows(sqlmock.NewRows([]string{"environment", "max"}))
		mock.ExpectQuery("FROM site_requests_hidden").WillReturnRows(sqlmock.NewRows([]string{"request_id"}))
		return w.Do(ctx, sitetest.Jane, method, "/requests"+path, nil)
	}
	_, body := do(http.MethodGet, "")
	assert.Contains(t, body, "apr_1")
	_, body = w.Do(ctx, sitetest.Vi, http.MethodGet, "/requests", nil)
	assert.JSONEq(t, `{"items":[]}`, body)
	status, _ := do(http.MethodPut, "/apr_1/hidden")
	assert.Equal(t, http.StatusUnprocessableEntity, status, "it is not declined")
	mock.ExpectExec("DELETE FROM site_requests_hidden").WillReturnResult(sqlmock.NewResult(0, 1))
	status, _ = do(http.MethodDelete, "/apr_2/hidden")
	assert.Equal(t, http.StatusNoContent, status)
	status, _ = do(http.MethodPost, "/none/carry-out")
	assert.GreaterOrEqual(t, status, 400)
	status, body = do(http.MethodPost, "/apr_1/carry-out")
	assert.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, site.StatusRedirect, w.Site().Environment(site.EnvProd).Status)
}
