// Package chathttp serves chats (#3602, #3603) to the portal, and to manage_chat,
// which asks the same routes inside this process.
package chathttp

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const (
	chatsPath   = "/api/v1/portal/chats"
	chatPath    = chatsPath + "/{id}"
	messagePath = chatPath + "/messages/{message}"
	// maxBody holds the longest message with every character written as an escape.
	maxBody = 12*chat.MaxText + 16<<10
)

// How the pattern of a route starts, in words that the scan of the routes reads.
const (
	methodGet    = "GET "
	methodPost   = "POST "
	methodPut    = "PUT "
	methodPatch  = "PATCH "
	methodDelete = "DELETE "
)

// API serves the chats of one server.
type API struct{ Chats *chat.Service }

// answer is what a route answers: the status, 200 where it is 0, and the body, none
// where it is nil.
type answer struct {
	status int
	body   any
}

type route func(r *http.Request, c chat.Caller) (answer, error)

// Mount serves the routes behind wrap, the portal's sign-in and areas.
func (a *API) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	serve := func(h route) http.Handler { return wrap(a.serve(h)) }
	mux.Handle(methodGet+chatsPath, serve(a.list))
	mux.Handle(methodPost+chatsPath, serve(a.start))
	mux.Handle(methodGet+chatsPath+"/unread", serve(a.unread))
	mux.Handle(methodGet+chatsPath+"/senders", serve(a.senders))
	mux.Handle(methodGet+chatsPath+"/search", serve(a.search))
	mux.Handle(methodGet+chatPath, serve(a.one))
	mux.Handle(methodGet+chatPath+"/about", serve(a.about))
	mux.Handle(methodGet+chatPath+"/messages", serve(a.messages))
	mux.Handle(methodPost+chatPath+"/messages", serve(a.send))
	mux.Handle(methodGet+messagePath+"/thread", serve(a.thread))
	mux.Handle(methodPatch+messagePath, serve(a.edit))
	mux.Handle(methodDelete+messagePath, serve(a.remove))
	mux.Handle(methodPut+messagePath+"/reaction", serve(a.react))
	mux.Handle(methodGet+chatPath+"/changes", serve(a.changes))
	mux.Handle(methodGet+chatPath+"/new", serve(a.news))
	mux.Handle(methodGet+chatPath+"/replies", serve(a.replies))
	mux.Handle(methodGet+chatPath+"/wait", serve(a.wait))
	mux.Handle(methodPut+chatPath+"/read", serve(a.read))
	mux.Handle(methodPut+chatPath+"/level", serve(a.level))
	mux.Handle(methodGet+chatPath+"/writing", serve(a.writers))
	mux.Handle(methodPost+chatPath+"/writing", serve(a.writing))
	mux.Handle(methodDelete+chatPath+"/files/{file}", serve(a.discard))
	mux.Handle(methodPost+chatPath+"/files", wrap(inTime(a.serve(a.upload))))
	mux.Handle(methodGet+chatPath+"/files/{file}", wrap(inTime(http.HandlerFunc(a.content))))
}

// filePasses is how long a file may take on its way in or out.
const filePasses = 10 * time.Minute

// inTime ends a transfer that takes too long, which holds the file in memory. What
// does not know deadlines is a request inside this process.
func inTime(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, end := http.NewResponseController(w), time.Now().Add(filePasses)
		_, _ = conn.SetReadDeadline(end), conn.SetWriteDeadline(end)
		defer func() { _, _ = conn.SetReadDeadline(time.Time{}), conn.SetWriteDeadline(time.Time{}) }()
		h.ServeHTTP(w, r)
	})
}

// serve runs h for the caller and writes what it answers. Nothing that a chat holds
// is kept by a browser or by what stands between.
func (a *API) serve(h route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		c, err := a.Chats.CallerOf(r.Context())
		if err != nil {
			refuse(w, r, err)
			return
		}
		out, err := h(r, c)
		switch {
		case err != nil:
			refuse(w, r, err)
		case out.body == nil:
			w.WriteHeader(http.StatusNoContent)
		case out.status == 0:
			httpjson.WriteJSON(w, http.StatusOK, out.body)
		default:
			httpjson.WriteJSON(w, out.status, out.body)
		}
	})
}

// refuse answers an error: in its words where they are for the caller, and else
// without any. What is logged names no chat's text, which no error holds.
func refuse(w http.ResponseWriter, r *http.Request, err error) {
	if said, ok := errors.AsType[*chat.RefusedError](err); ok {
		httpjson.WriteError(w, said.Status, said.Msg)
		return
	}
	if tooBig, ok := errors.AsType[*http.MaxBytesError](err); ok {
		httpjson.WriteError(w, http.StatusRequestEntityTooLarge, "that is more than the "+fmt.Sprint(tooBig.Limit>>10)+" KB a request here carries")
		return
	}
	reqlog.Failed(r, "a request about a chat failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "that did not work; try it again")
}

func bad(msg string) error { return &chat.RefusedError{Status: http.StatusBadRequest, Msg: msg} }

// body reads what the request carries into T.
func body[T any](r *http.Request) (T, error) {
	var in T
	if err := httpjson.DecodeBody(nil, r, &in, maxBody); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return in, err
		}
		return in, bad("the request is not the JSON this expects")
	}
	return in, nil
}

const (
	decimal = 10
	// wide is the bits of a place in a chat.
	wide     = 64
	keyAfter = "after"
)

// number reads a whole number of the query, 0 for none.
func number(r *http.Request, name string) (int64, error) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(text, decimal, wide)
	if err != nil || n < 0 {
		return 0, bad(name + " is a whole number")
	}
	return n, nil
}

func chatOf(r *http.Request) string    { return r.PathValue("id") }
func messageOf(r *http.Request) string { return r.PathValue("message") }

// content sends a file of a chat between people: a picture to be shown in place, and
// anything else to be saved, never opened as a page of this address.
//
// @Summary      Read a file of a chat between people
// @Description  The content of a file that a message of the chat holds, or that the caller uploaded and did not send yet. A PNG, JPEG, GIF or WebP picture is answered to be shown in place, and anything else as a download. A file of a project's chat is in the project's Resources, where its href leads.
// @Tags         Chats
// @Produce      octet-stream
// @Param        id    path  string  true  "Chat ID"
// @Param        file  path  string  true  "File ID"
// @Success      200  {file}    binary
// @Failure      401  {object}  httpjson.ProblemDetail  "Nobody is signed in"
// @Failure      404  {object}  httpjson.ProblemDetail  "No such chat or file, or the caller cannot open it"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/chats/{id}/files/{file} [get]
func (a *API) content(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, err := a.Chats.CallerOf(r.Context())
	if err != nil {
		refuse(w, r, err)
		return
	}
	begun := false
	err = a.Chats.Content(r.Context(), c, chatOf(r), r.PathValue("file"), func(f *chat.File) io.Writer {
		begun = true
		as, mimeType := "attachment", "application/octet-stream"
		if f.Picture {
			as, mimeType = "inline", f.Type
		}
		h := w.Header()
		h.Set("Content-Type", mimeType)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		h.Set("Content-Length", fmt.Sprint(f.Size))
		h.Set("Content-Disposition", mime.FormatMediaType(as, map[string]string{"filename": f.Name}))
		return w
	})
	switch {
	case err == nil:
	case begun: // the answer is on its way, and cannot be another any longer
		reqlog.Failed(r, "a file of a chat was not sent whole", err)
	default:
		refuse(w, r, err)
	}
}
