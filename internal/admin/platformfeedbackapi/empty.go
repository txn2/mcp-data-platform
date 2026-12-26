package platformfeedbackapi

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// registerEmpty adds the routes of a server without a database: the lists are
// empty and say that nothing is recorded, a post is not there, and a change is
// refused.
func registerEmpty(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	gone, refuse := func(w http.ResponseWriter, _ *http.Request) { notThere(w) }, func(w http.ResponseWriter, _ *http.Request) {
		httpjson.WriteError(w, http.StatusConflict, "This server has no database, so there are no posts to change.")
	}
	mux.Handle("GET /api/v1/admin/platform-feedback/posts/list", auth(http.HandlerFunc(noPosts)))
	mux.Handle("POST /api/v1/admin/platform-feedback/posts/bulk", auth(http.HandlerFunc(refuse)))
	mux.Handle("GET /api/v1/admin/platform-feedback/week", auth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpjson.WriteJSON(w, http.StatusOK, Week{Reasons: []Reason{}})
	})))
	mux.Handle("GET /api/v1/admin/platform-feedback/releases", auth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpjson.WriteJSON(w, http.StatusOK, []Release{})
	})))
	mux.Handle("GET /api/v1/admin/platform-feedback/asked/list", auth(http.HandlerFunc(noneAsked)))
	mux.Handle("GET /api/v1/admin/platform-feedback/{id}/page", auth(http.HandlerFunc(gone)))
	mux.Handle("GET /api/v1/admin/platform-feedback/{id}/reports", auth(http.HandlerFunc(gone)))
	mux.Handle("PUT /api/v1/admin/platform-feedback/{id}/task", auth(http.HandlerFunc(refuse)))
}

func noPosts(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, posts.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, Posts{
		Items: []Post{}, Filters: map[string][]listquery.Value{}, Page: req.Page, PerPage: req.PerPage,
	})
}

func noneAsked(w http.ResponseWriter, r *http.Request) {
	days, req, ok := readAsked(w, r)
	if !ok {
		return
	}
	out := AskedList{Days: days}
	out.Items, out.Counts = askedList.Of(nil, req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}
