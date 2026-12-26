// Package whotest says who a request of a handler test is from.
package whotest

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

// Who reads the person a sitetest world sent a request as.
func Who(_ http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool) {
	a, ok := sitetest.Person(r)
	return teamhttp.Caller{Actor: a, Record: func(context.Context, string, map[string]any, error) {}}, r, ok
}
