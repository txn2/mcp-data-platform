// Package waiting is the Inbox's "Waiting for you" (#2907): one list of
// everything that needs the signed-in person to act, newest first, and the
// one count the rail badge, the Inbox tab and Home show.
//
// The list and the count hold what waits on the person by name (#3600): being
// allowed to decide something does not make it theirs. What waits on nobody in
// particular is in a queue, with a count of its own that no badge shows.
//
// The list is the union of sources. Each source is the record its own page
// lists, chosen by the check that page uses (its portal area included,
// through portalperm.Admits), so the union shows nothing its pages would not:
// threads needing resolution and threads awaiting validation (feedback),
// unread mentions, access requests and approval requests. Insights that await a
// review are listed in Knowledge alone (#3600). A source that fails is named in
// the answer and the rest are still served.
package waiting

import (
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/waitson"
)

// The kinds of entry, in the words the Inbox labels them by.
const (
	KindApproval      = "approval"
	KindAccessRequest = "access_request"
	KindFeedback      = "feedback"
	KindMention       = "mention"
	KindValidation    = "validation"
)

// Route serves the list.
const Route = "/api/v1/portal/waiting"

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
	Title string `json:"title" example:"Lee Chen requests access to Q3 forecast"`
	// AskedBy is who asked or wrote it.
	AskedBy string `json:"asked_by,omitempty" example:"lee@example.com"`
	// About is the item it is about, when it is about one.
	About *About `json:"about,omitempty"`
	// WaitsOn is who it waits on and why (#3600), absent for a kind that is
	// always the reader's own.
	WaitsOn *waitson.On `json:"waits_on,omitempty"`
	// Since is when it started waiting on the person.
	Since time.Time `json:"since"`
	// Link is the portal path where it lives.
	Link string `json:"link" example:"/portal/collections/col_1"`
	// Record is the source's own record, as its own route answers it, for
	// the actions taken on the entry in place.
	Record any `json:"record" swaggertype:"object"`
	// Thread is the conversation it is about, and Message the message of it
	// that names the person.
	Thread  string `json:"-"`
	Message string `json:"-"`
	// Conversation is that conversation: what it is about, what was said, who
	// answered and who still has to approve (#3306). Left out when it could
	// not be read, or the person can no longer open it.
	Conversation any `json:"conversation,omitempty" swaggertype:"object"`
}

// Describer gives the entries of a page that name a Thread its Conversation.
type Describer func(r *http.Request, user *access.User, entries []Entry) error

// About is the item an entry is about.
type About struct {
	Type  string `json:"type" example:"collection"`
	ID    string `json:"id" example:"col_1"`
	Title string `json:"title,omitempty" example:"Q3 forecast"`
}

// Found is what a source has waiting: its newest entries, and how many there
// are in all. Queues are what waits on nobody in particular.
type Found struct {
	Entries []Entry
	Total   int
	Queues  []Queue
}

// Queue is what any one of a group may answer: its newest entries, and how
// many there are.
type Queue struct {
	// Name is administrators, or the personas whose people may answer.
	Name string `json:"name" example:"administrators"`
	// Total counts the queue's entries of the kinds asked for. It is in no
	// other number.
	Total   int     `json:"total" example:"3"`
	Entries []Entry `json:"data"`
}

// Lister lists the newest entries of one kind waiting on user, at least most
// of them when there are that many, and counts all of them (#3306).
type Lister func(r *http.Request, user *access.User, most int) (Found, error)

// Newest reads at least most rows from a store that answers at most size at a
// time, fewer when there are no more. It asks for whole pages: a store may
// order its rows a little differently than the list does.
func Newest[T any](most, size int, page func(limit, offset int) ([]T, error)) ([]T, error) {
	var out []T
	for {
		rows, err := page(size, len(out))
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(rows) < size || len(out) >= most {
			return out, nil
		}
	}
}

// Source lists the entries of one kind waiting on user. It answers nothing,
// not an error, for a person its page would not serve.
type Source interface {
	Kind() string
	Waiting(r *http.Request, user *access.User, most int) (Found, error)
}

// From is a Source of kind from the function list.
func From(kind string, list Lister) Source {
	return funcSource{kind: kind, list: list}
}

// funcSource is the Source From returns.
type funcSource struct {
	kind string
	list Lister
}

// Kind implements Source.
func (f funcSource) Kind() string { return f.kind }

// Waiting implements Source.
func (f funcSource) Waiting(r *http.Request, user *access.User, most int) (Found, error) {
	return f.list(r, user, most)
}

// Service holds the sources. Sources are added during composition, as the
// features that own them are wired, and read on every request.
type Service struct {
	mu       sync.RWMutex
	sources  []Source
	describe Describer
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

// Describe sets who reads the conversations of a page.
func (s *Service) Describe(d Describer) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.describe = d
}

// described adds the conversations to a page, which is served without them
// when they cannot be read.
func (s *Service) described(r *http.Request, user *access.User, page []Entry) {
	s.mu.RLock()
	describe := s.describe
	s.mu.RUnlock()
	if describe == nil {
		return
	}
	if err := describe(r, user, page); err != nil {
		slog.WarnContext(r.Context(), "waiting: the conversations could not be read",
			"error", logsan.SanitizeForLog(err.Error()))
	}
}

// Result is the list: a page of entries, how many there are in all and of
// each kind, and the kinds that could not be read this time.
type Result struct {
	Data []Entry `json:"data"`
	// Total counts everything waiting on the reader by name, whatever one kind
	// was asked for, or what waits of the kinds when several were (#3655).
	Total int `json:"total" example:"6"`
	// Kinds counts each kind that has something waiting.
	Kinds map[string]int `json:"kinds" example:"feedback:4,approval:2"`
	// Queues is what waits on nobody in particular (#3600), each queue with its
	// newest entries, at most the page's limit, and its own count.
	Queues      []Queue  `json:"queues"`
	Unavailable []string `json:"unavailable"`
	Limit       int      `json:"limit" example:"50"`
	Offset      int      `json:"offset" example:"0"`
}

// Listed is what List gathers.
type Listed struct {
	Entries     []Entry
	Kinds       map[string]int
	Queues      []Queue
	Unavailable []string
}

// List gathers the newest entries of every source for user, at least most of
// them when there are that many, with how many each kind has. One kind keeps
// its entries and the numbers stay everything's, which is how the Inbox's
// filter shows them. With several, the kinds left out are not read, counted or
// named (#3655). A queue holds and counts the kinds asked for. Sources are read
// at the same time; one that fails is named in unavailable.
func (s *Service) List(r *http.Request, user *access.User, chosen []string, most int) Listed {
	sources := s.read(chosen)

	got := make([]Found, len(sources))
	failed := make([]bool, len(sources))
	var g errgroup.Group
	for i, src := range sources {
		g.Go(func() error {
			var err error
			if got[i], err = src.Waiting(r, user, most); err != nil {
				failed[i] = true
				slog.WarnContext(r.Context(), "waiting: a source could not be read", // #nosec G706 -- structured slog call; error sanitized
					"kind", src.Kind(), "error", logsan.SanitizeForLog(err.Error()))
			}
			return nil
		})
	}
	_ = g.Wait() // every source reports its own failure

	out := Listed{Entries: []Entry{}, Kinds: map[string]int{}, Queues: []Queue{}, Unavailable: []string{}}
	for i, found := range got {
		if failed[i] {
			out.Unavailable = append(out.Unavailable, sources[i].Kind())
			continue
		}
		if found.Total > 0 {
			out.Kinds[sources[i].Kind()] += found.Total
		}
		if len(chosen) == 0 || slices.Contains(chosen, sources[i].Kind()) {
			out.Entries = append(out.Entries, found.Entries...)
			out.Queues = queued(out.Queues, found.Queues)
		}
	}
	newestFirst(out.Entries)
	sort.Strings(out.Unavailable)
	sort.Slice(out.Queues, func(a, b int) bool { return out.Queues[a].Name < out.Queues[b].Name })
	return out
}

// queued adds a source's queues to those of the others, one of each name.
func queued(all, more []Queue) []Queue {
	for _, q := range more {
		if q.Total == 0 {
			continue
		}
		at := slices.IndexFunc(all, func(have Queue) bool { return have.Name == q.Name })
		if at < 0 {
			all = append(all, q)
			continue
		}
		all[at].Total += q.Total
		all[at].Entries = append(all[at].Entries, q.Entries...)
	}
	return all
}

// read is the sources a request for the chosen kinds reads: those of the kinds
// when there are several, and otherwise all.
func (s *Service) read(chosen []string) []Source {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Source
	for _, src := range s.sources {
		if len(chosen) < 2 || slices.Contains(chosen, src.Kind()) {
			out = append(out, src)
		}
	}
	return out
}

// chosenKinds is the kinds a request asks for, each once.
func chosenKinds(r *http.Request) []string {
	var out []string
	for _, k := range r.URL.Query()["kind"] {
		if k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

func newestFirst(entries []Entry) {
	sort.SliceStable(entries, func(a, b int) bool {
		if !entries[a].Since.Equal(entries[b].Since) {
			return entries[a].Since.After(entries[b].Since)
		}
		if entries[a].Kind != entries[b].Kind {
			return entries[a].Kind < entries[b].Kind
		}
		return entries[a].ID < entries[b].ID
	})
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
// @Description  Everything that waits on the signed-in person by name (#3600), newest first: threads needing resolution on items they own or edit and threads awaiting their validation (with the Feedback area), unread mentions of them (with the Feedback area), access requests on their items, and approval requests that name them, that they asked for and may decide, or that are about something they own and may decide. What waits on nobody in particular is in queues, each with its name, its newest entries (at most limit) and a total that no other number holds: a queue is shown to those who may answer it. A request somebody took or was handed waits on them by name, and one that waits on a person for longer than Settings > Approvals allows is late: both are in the queue of the others as well, with who has it (#3710). An access or approval entry says who it waits on and why (waits_on: named, asked, owner, queue, taken or handed), with who handed it over and since when, for how many days it waits once it is late, and when the person was last reminded. Each entry carries its source's own record for acting on it in place, and a feedback, mention or validation entry its conversation: what it is about, the message in full, the newest reply, who asked, who has not approved yet, and newest, the event to send as after with an answer. total is the one count the rail badge, the Inbox's Waiting for you tab and Home show, and kinds is that count for each kind; one kind keeps the entries of that kind without changing either, and with several total, kinds and unavailable are of those kinds alone (#3655). unavailable names the kinds that could not be read this time. The kind insight is accepted and answers an empty list: insights that await a review are in Knowledge. limit is at most 200.
// @Tags         Inbox
// @Produce      json
// @Param        kind    query  []string  false  "approval, access_request, feedback, mention, validation or insight; repeat for several"  collectionFormat(multi)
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
	found := s.List(r, user, chosenKinds(r), offset+limit)
	total := 0
	for _, n := range found.Kinds {
		total += n
	}
	page := []Entry{}
	if offset < len(found.Entries) {
		page = found.Entries[offset:min(offset+limit, len(found.Entries))]
	}
	s.described(r, user, page)
	for i := range found.Queues {
		q := &found.Queues[i]
		newestFirst(q.Entries)
		q.Entries = q.Entries[:min(limit, len(q.Entries))]
	}
	httpjson.WriteJSON(w, http.StatusOK, Result{
		Data: page, Total: total, Kinds: found.Kinds, Queues: found.Queues, Unavailable: found.Unavailable, Limit: limit, Offset: offset,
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
