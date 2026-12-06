// Package waiting is the Inbox's "Waiting on you" (#2907): one list of
// everything that needs the signed-in person to act, newest first, and the
// one count the rail badge, the Inbox tab and Home show.
//
// The list is the union of sources. Each source is the record its own page
// lists, chosen by the check that page uses (its portal area included,
// through portalperm.Admits), so the union shows nothing its pages would not:
// threads needing resolution and threads awaiting validation (feedback),
// unread mentions, access requests, approval requests the person can decide,
// and insights awaiting review. A source that fails is named in the answer
// and the rest are still served.
package waiting

import (
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
)

// The kinds of entry, in the words the Inbox labels them by.
const (
	KindApproval      = "approval"
	KindAccessRequest = "access_request"
	KindFeedback      = "feedback"
	KindMention       = "mention"
	KindValidation    = "validation"
	KindInsight       = "insight"
)

// Route serves the list.
const Route = "/api/v1/portal/waiting"

// PerSource bounds how many entries one source contributes: far above what
// one person has waiting on them, and what keeps a deployment-wide queue an
// administrator decides from making the list unbounded.
const PerSource = 200

// Paging bounds.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Entry is one thing waiting on the person.
type Entry struct {
	// Kind is one of the Kind constants.
	Kind string `json:"kind" example:"access_request"`
	// ID is the record's id in its source: the request, the thread, the
	// notification or the insight.
	ID string `json:"id" example:"ar_01HK7R8Z"`
	// Title is what it is, in a line.
	Title string `json:"title" example:"Lee Chen asks to open Q3 forecast"`
	// AskedBy is who asked or wrote it.
	AskedBy string `json:"asked_by,omitempty" example:"lee@example.com"`
	// About is the item it is about, when it is about one.
	About *About `json:"about,omitempty"`
	// Since is when it started waiting on the person.
	Since time.Time `json:"since"`
	// Link is the portal path where it lives.
	Link string `json:"link" example:"/portal/collections/col_1"`
	// Record is the source's own record, as its own route answers it, for
	// the actions taken on the entry in place.
	Record any `json:"record" swaggertype:"object"`
}

// About is the item an entry is about.
type About struct {
	Type  string `json:"type" example:"collection"`
	ID    string `json:"id" example:"col_1"`
	Title string `json:"title,omitempty" example:"Q3 forecast"`
}

// Source lists the entries of one kind waiting on user. It answers nothing,
// not an error, for a person its page would not serve.
type Source interface {
	Kind() string
	Waiting(r *http.Request, user *access.User) ([]Entry, error)
}

// From is a Source of kind from the function list.
func From(kind string, list func(r *http.Request, user *access.User) ([]Entry, error)) Source {
	return funcSource{kind: kind, list: list}
}

// funcSource is the Source From returns.
type funcSource struct {
	kind string
	list func(r *http.Request, user *access.User) ([]Entry, error)
}

// Kind implements Source.
func (f funcSource) Kind() string { return f.kind }

// Waiting implements Source.
func (f funcSource) Waiting(r *http.Request, user *access.User) ([]Entry, error) {
	return f.list(r, user)
}

// Service holds the sources. Sources are added during composition, as the
// features that own them are wired, and read on every request.
type Service struct {
	mu      sync.RWMutex
	sources []Source
}

// New returns a Service with no sources.
func New() *Service { return &Service{} }

// Add adds sources. A nil Service adds nothing.
func (s *Service) Add(sources ...Source) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, src := range sources {
		if src != nil {
			s.sources = append(s.sources, src)
		}
	}
}

// Result is the list: a page of entries, how many there are in all, and the
// kinds that could not be read this time.
type Result struct {
	Data        []Entry  `json:"data"`
	Total       int      `json:"total" example:"6"`
	Unavailable []string `json:"unavailable"`
	Limit       int      `json:"limit" example:"50"`
	Offset      int      `json:"offset" example:"0"`
}

// List gathers every source for user, newest first. Sources are read at the
// same time; one that fails is named in Unavailable.
func (s *Service) List(r *http.Request, user *access.User) (entries []Entry, unavailable []string) {
	s.mu.RLock()
	sources := append([]Source(nil), s.sources...)
	s.mu.RUnlock()

	got := make([][]Entry, len(sources))
	failed := make([]bool, len(sources))
	var g errgroup.Group
	for i, src := range sources {
		g.Go(func() error {
			list, err := src.Waiting(r, user)
			if err != nil {
				failed[i] = true
				slog.WarnContext(r.Context(), "waiting: a source could not be read", // #nosec G706 -- structured slog call; error sanitized
					"kind", src.Kind(), "error", logsan.SanitizeForLog(err.Error()))
				return nil
			}
			if len(list) > PerSource {
				list = list[:PerSource]
			}
			got[i] = list
			return nil
		})
	}
	_ = g.Wait() // every source reports its own failure

	entries = []Entry{}
	unavailable = []string{}
	for i, list := range got {
		entries = append(entries, list...)
		if failed[i] {
			unavailable = append(unavailable, sources[i].Kind())
		}
	}
	sort.SliceStable(entries, func(a, b int) bool {
		if !entries[a].Since.Equal(entries[b].Since) {
			return entries[a].Since.After(entries[b].Since)
		}
		if entries[a].Kind != entries[b].Kind {
			return entries[a].Kind < entries[b].Kind
		}
		return entries[a].ID < entries[b].ID
	})
	sort.Strings(unavailable)
	return entries, unavailable
}

// Register adds sources and mounts the list on the portal's authenticated
// mux. Every signed-in person reaches it, whatever their portal areas: each
// source applies its own. Other features add their sources as they are
// mounted.
func (s *Service) Register(mux *http.ServeMux, sources ...Source) {
	if s == nil {
		return
	}
	s.Add(sources...)
	mux.HandleFunc("GET "+Route, s.serve)
}

// serve handles GET /api/v1/portal/waiting.
//
// @Summary      What is waiting on you
// @Description  Everything that needs the signed-in person to act, newest first: threads needing resolution on items they own or edit and threads awaiting their validation (with the Feedback area), unread mentions of them (with the Feedback area), access requests on their items, approval requests they can decide (a request that names them, whatever their areas), and insights awaiting review (administrators). Each entry carries its source's own record for acting on it in place. total is the one count the rail badge, the Inbox's Waiting on you tab and Home show; unavailable names the kinds that could not be read this time. limit is at most 200.
// @Tags         Inbox
// @Produce      json
// @Param        limit   query  int  false  "Page size (default 50, max 200)"
// @Param        offset  query  int  false  "Page start"
// @Success      200  {object}  Result
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/waiting [get]
func (s *Service) serve(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	limit := clamp(intParam(r, "limit", DefaultLimit), 0, MaxLimit)
	offset := max(intParam(r, "offset", 0), 0)
	entries, unavailable := s.List(r, user)
	page := []Entry{}
	if offset < len(entries) {
		page = entries[offset:min(offset+limit, len(entries))]
	}
	httpjson.WriteJSON(w, http.StatusOK, Result{
		Data: page, Total: len(entries), Unavailable: unavailable, Limit: limit, Offset: offset,
	})
}

func intParam(r *http.Request, name string, def int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return v
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }
