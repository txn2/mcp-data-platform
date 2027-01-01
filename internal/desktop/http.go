package desktop

import (
	"mime"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const (
	// AppHeader is sent by the app with each of its requests. A form cannot
	// send a header, and another origin's script is not allowed to.
	AppHeader  = "X-Plexara-Desktop"
	appVersion = "1"

	// maxBody is far more than any request here has.
	maxBody = 8 << 10
)

// Register adds the routes of a sign-in, each as limited has it. The callback
// and the sign-out are the portal's (Callback, Logout).
func (s *Service) Register(mux *http.ServeMux, limited func(http.HandlerFunc) http.HandlerFunc) {
	const base = "/portal/auth/desktop"
	mux.HandleFunc("GET "+base, limited(s.Start))
	mux.HandleFunc("GET "+base+"/request", limited(s.Request))
	mux.HandleFunc("POST "+base+"/confirm", limited(s.Confirm))
	mux.HandleFunc("POST "+base+"/cancel", limited(s.Cancel))
	mux.HandleFunc("POST "+base+"/session", limited(s.Exchange))
	mux.HandleFunc("POST "+base+"/renew", limited(s.Renew))
	mux.HandleFunc("POST "+base+"/end", limited(s.End))
	// Anything else here is not a page of the portal.
	mux.HandleFunc(base+"/", limited(func(w http.ResponseWriter, _ *http.Request) {
		httpjson.WriteError(w, http.StatusNotFound, "There is nothing at this address.")
	}))
}

// private keeps an answer out of every cache and its address out of the next
// request's Referer.
func private(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

// fromHere admits a JSON request of the platform's own pages, or of a program,
// which names no origin. It answers the others itself.
func (s *Service) fromHere(w http.ResponseWriter, r *http.Request) bool {
	private(w)
	if from := r.Header.Values("Origin"); len(from) > 0 && !s.own(from) {
		httpjson.WriteError(w, http.StatusForbidden, "Requests from other sites are not accepted here.")
		return false
	}
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		httpjson.WriteError(w, http.StatusUnsupportedMediaType, "The body must be application/json.")
		return false
	}
	return true
}

// own reports whether a request's origin is the platform's public address, at
// which its pages are.
func (s *Service) own(from []string) bool {
	origin := s.origin()
	return len(from) == 1 && origin != "" && originOf(from[0]) == origin
}

// fromApp admits a request of the app.
func (s *Service) fromApp(w http.ResponseWriter, r *http.Request) bool {
	if !s.fromHere(w, r) {
		return false
	}
	if r.Header.Get(AppHeader) != appVersion {
		httpjson.WriteError(w, http.StatusForbidden, "The header "+AppHeader+" is missing.")
		return false
	}
	return true
}

func read(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := httpjson.DecodeBody(w, r, into, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The body could not be read.")
		return false
	}
	return true
}

func (*Service) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	reqlog.FailedAt(r, "desktop app: a request could not be answered", err)
	w.Header().Set("Retry-After", "30")
	httpjson.WriteError(w, http.StatusServiceUnavailable, "This cannot be answered at the moment.")
}
