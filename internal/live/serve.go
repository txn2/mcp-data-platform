package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/instanceheader"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
)

// Path is where the stream is.
const Path = "/api/v1/portal/live"

const (
	maxWatched   = 20
	maxWatchedID = 200
	// maxAway is the longest time without a stream that the desktop app is told
	// of afterwards: what is older is in the Inbox, and no news.
	maxAway = 5 * time.Minute
)

// The times of a stream. A test shortens them.
var (
	// beat is how often a stream that has nothing to say shows that it is there:
	// more often than a proxy closes a connection it finds idle.
	beat = 15 * time.Second
	// judgeEvery is how often the session is judged while nothing happens. It is
	// always judged before something is sent.
	judgeEvery = 30 * time.Second
	// settle is how long changes are joined before they are sent.
	settle = 100 * time.Millisecond
	// writeWithin is how long a page has to take what is sent.
	writeWithin = 10 * time.Second
)

// Caller is who a request is of.
type Caller struct {
	// Person is what the hub finds their streams by: the address their
	// notifications are written to, or what stands for somebody without one.
	Person string
	// Session names the browser session, "" for a caller with none, and Ends is
	// when it is over, the zero time when that is not known.
	Session string
	Ends    time.Time
	// Computer is what the computer is called, for a page in the desktop app.
	Computer string
}

// API serves the stream.
type API struct {
	Hub *Hub
	// Wrap is the portal's authentication and gate, which are run again for as
	// long as the stream is open.
	Wrap func(http.Handler) http.Handler
	// Who reads the caller of a request that passed Wrap.
	Who func(*http.Request) Caller
}

// Mount serves the stream on mux.
func (a *API) Mount(mux *http.ServeMux) {
	mux.Handle("GET "+Path, http.HandlerFunc(a.serve))
}

// again is the request authenticated and admitted now: what the handlers behind
// Wrap are given, or nil when it is refused.
func (a *API) again(r *http.Request) (admitted *http.Request, gate *answer) {
	gate = &answer{header: http.Header{}, status: http.StatusForbidden}
	a.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { admitted = r })).ServeHTTP(gate, r)
	return admitted, gate
}

// answer is what the gate answers of itself: its status, which a refusal is passed
// on by, and its headers. What it writes is dropped.
type answer struct {
	header http.Header
	status int
}

// Header implements http.ResponseWriter.
func (g *answer) Header() http.Header { return g.header }

// WriteHeader implements http.ResponseWriter.
func (g *answer) WriteHeader(status int) { g.status = status }

// Write implements http.ResponseWriter.
func (*answer) Write(b []byte) (int, error) { return len(b), nil }

// serve handles GET /api/v1/portal/live.
//
// @Summary      Follow what changes
// @Description  A stream of server-sent events for a page that is open. Each is a JSON object with a kind and, for some, an id, and never a text, a title or a name: the page reads what is new through the other routes. ready: the stream is open. again: something may have been missed, read what is shown again. inbox: the caller's notifications changed. discussion: something was said about the watched item named by id. chat: the chat named by id changed, in what was said or in what the caller read of it elsewhere. chat_writing: who is writing changed in the watched chat named by id. alert: the desktop app alerts to the notification named by id. test: the caller sent themselves a test alert. An item that the caller cannot open can be watched and is never told of. The stream ends with the session it was opened with, and when this replica stops; open it again then. A person holds at most 12 on a replica.
// @Tags         Live updates
// @Produce      text/event-stream
// @Param        watch  query  []string  false  "What the page shows, as type:id, at most 20: knowledge_page:kp_1, chat:cht_1"  collectionFormat(multi)
// @Param        app    query  string    false  "1: the page runs in the desktop app"
// @Param        away   query  integer   false  "With app=1, for how many seconds the page had no stream before this one: it is told of the alerts of that time, of at most five minutes"
// @Success      200  {object}  Event
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      429  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/live [get]
func (a *API) serve(w http.ResponseWriter, r *http.Request) {
	admitted, gate := a.again(r)
	if admitted == nil {
		httpjson.WriteError(w, gate.status, "live updates were refused: "+http.StatusText(gate.status))
		return
	}
	if selfcall.ByTool(r.Context()) {
		httpjson.WriteError(w, http.StatusBadRequest, "live updates are for an open page; read the notifications or the discussion instead")
		return
	}
	watch, err := watched(r)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	who := a.Who(admitted)
	s := newStream()
	s.person, s.session, s.watch = who.Person, who.Session, watch
	if s.app = r.URL.Query().Get("app") == "1"; s.app {
		s.computer = who.Computer
	}
	if err := a.Hub.add(s); err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, ErrTooMany) {
			status = http.StatusTooManyRequests
		}
		httpjson.WriteError(w, status, err.Error())
		return
	}
	defer a.Hub.remove(s)
	if err := a.Hub.missedBy(admitted.Context(), s, away(r)); err != nil {
		reqlog.Failed(r, "live updates: what was missed could not be read", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "live updates could not be started; try again")
		return
	}
	if err := a.Hub.sayHere(admitted.Context(), s.person); err != nil {
		reqlog.Failed(r, "live updates: that the page is open was not saved", err) // said again by the loop
	}
	// Which build answers, by which an open page learns of a new one.
	w.Header().Set(instanceheader.BuildHeader, gate.header.Get(instanceheader.BuildHeader))
	o := &open{API: a, stream: s, asked: r, now: admitted, out: newWriter(w)}
	if err := o.run(who.Ends); err != nil && r.Context().Err() == nil {
		slog.Debug("live updates: a stream ended", "error", logsan.SanitizeForLog(err.Error()))
	}
}

// away is how long the page had no stream before this one.
func away(r *http.Request) time.Duration {
	seconds, err := strconv.Atoi(r.URL.Query().Get("away"))
	if err != nil || seconds <= 0 {
		return 0
	}
	return time.Duration(min(seconds, int(maxAway/time.Second))) * time.Second
}

// watched is what the request names, each once.
func watched(r *http.Request) ([]string, error) {
	named := r.URL.Query()["watch"]
	if len(named) > maxWatched {
		return nil, fmt.Errorf("watch at most %d items", maxWatched)
	}
	for _, item := range named {
		if kind, id, ok := strings.Cut(item, ":"); !ok || kind == "" || id == "" || len(item) > maxWatchedID {
			return nil, errors.New("watch names an item as type:id, such as knowledge_page:kp_1")
		}
	}
	slices.Sort(named)
	return slices.Compact(named), nil
}

// open is a stream being served.
type open struct {
	*API
	*stream
	out *writer
	// asked is the request as it came, and now the same as it was last admitted.
	asked, now *http.Request
}

// errSession ends a stream whose session is not admitted any longer.
var errSession = errors.New("the session ended")

// run serves until the page goes, the session or the platform ends, or something
// cannot be judged.
func (o *open) run(ends time.Time) error {
	ctx := o.asked.Context()
	if !ends.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, ends)
		defer cancel()
	}
	if err := o.out.send(Event{Kind: KindReady}); err != nil {
		return err
	}
	// nosemgrep: semgrep.background-loop-outside-bgloop -- one open page's stream, which ends with its request
	alive, judge := time.NewTicker(beat), time.NewTicker(judgeEvery)
	defer alive.Stop()
	defer judge.Stop()
	// nosemgrep: semgrep.background-loop-outside-bgloop -- one open page's stream, which ends with its request
	for {
		var err error
		select {
		case <-ctx.Done():
			return nil
		case <-o.end:
			return nil
		case <-alive.C:
			err = o.out.beat()
		case <-judge.C:
			err = o.admit()
		case <-o.wake:
			err = o.tell(ctx)
		}
		if err != nil {
			return err
		}
	}
}

// admit judges the session again: whose it is, which areas they have and which
// projects they read is then what it is now, not when the stream was opened.
func (o *open) admit() error {
	now, _ := o.again(o.asked)
	if now == nil {
		return errSession
	}
	o.now = now
	return nil
}

// tell sends what changed, joined with what follows at once.
func (o *open) tell(ctx context.Context) error {
	select {
	case <-time.After(settle):
	case <-o.end:
		return nil
	case <-ctx.Done():
		return nil
	}
	if err := o.admit(); err != nil {
		return err
	}
	p := o.take()
	events, err := o.Hub.eventsOf(o.now.Context(), o.stream, p)
	if err != nil {
		return err
	}
	if err := o.out.send(events...); err != nil {
		return err
	}
	return o.answerTests(ctx, p.tests)
}

// answerTests says which computer a test alert went to.
func (o *open) answerTests(ctx context.Context, tests []string) error {
	for _, id := range tests {
		if err := o.Hub.tell(ctx, change{Heard: id, By: o.computer}); err != nil {
			return err
		}
	}
	return nil
}

// writer writes a stream. A page that does not take what is sent loses it.
type writer struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func newWriter(w http.ResponseWriter) *writer {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	// no-transform: a proxy that compresses would hold events back to fill a block.
	h.Set("Cache-Control", "no-cache, no-store, no-transform")
	h.Set("X-Accel-Buffering", "no")
	return &writer{w: w, rc: http.NewResponseController(w)}
}

func (w *writer) send(events ...Event) error {
	if len(events) == 0 {
		return nil
	}
	var b strings.Builder
	for _, e := range events {
		data, err := json.Marshal(e)
		if err != nil {
			return fmt.Errorf("writing an event: %w", err)
		}
		_, _ = fmt.Fprintf(&b, "data: %s\n\n", data)
	}
	return w.write(b.String())
}

// beat is a comment: a line that says nothing.
func (w *writer) beat() error { return w.write(":\n\n") }

// errWriting says what a failed write was.
const errWriting = "writing to a page: %w"

func (w *writer) write(text string) error {
	if err := w.deadline(time.Now().Add(writeWithin)); err != nil {
		return err
	}
	if _, err := io.WriteString(w.w, text); err != nil {
		return fmt.Errorf(errWriting, err)
	}
	if err := w.rc.Flush(); err != nil {
		return fmt.Errorf(errWriting, err)
	}
	// Over HTTP/2 a deadline that passes ends the stream, also with nothing to write.
	return w.deadline(time.Time{})
}

// deadline is when a write gives up, on a connection that can.
func (w *writer) deadline(at time.Time) error {
	if err := w.rc.SetWriteDeadline(at); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return fmt.Errorf(errWriting, err)
	}
	return nil
}
