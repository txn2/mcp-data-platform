package feedbackprompt

import (
	"context"
	"database/sql"
	"maps"
	"sync"
	"time"
)

// sessionCapacity bounds how many sessions the in-memory store remembers; the
// least recently seen is forgotten first.
const sessionCapacity = 10000

// historyLen is how many of a session's recent calls are kept.
const historyLen = 40

// call is one tool call as a session's record keeps it: never its arguments,
// only a fingerprint of their shape and the values that name what it acts on.
type call struct {
	at        time.Time
	tool      string
	shape     string
	subject   string
	ref       string
	refused   bool
	truncated bool
}

// session is one session's record: the refusals counted, the newest calls
// oldest first, and the prompts it was given.
type session struct {
	refusals int
	calls    []call
	fired    map[string]bool
}

// entry is what one call adds to its session's record.
type entry struct {
	call call
	// history keeps the call among the calls patterns are read from; a call
	// to a tool that does not exist is counted without being kept.
	history bool
	// counted adds the call to the session's refusals.
	counted bool
}

// Store keeps each session's record (#2885). A session's calls reach every
// replica, so a deployment with a database keeps the records there (Shared):
// a record held by one replica would see a fraction of a session's calls, and
// a prompt given once per session would be given by each replica.
type Store interface {
	// record adds e to the session's record and returns the record as it
	// stood before e: at most historyLen-1 of its newest calls, oldest first,
	// its refusals and the prompts it was given.
	record(ctx context.Context, sessionID string, e entry) (session, error)
	// give records that the session was given the prompt key, reporting
	// false when it already had been.
	give(ctx context.Context, sessionID, key string) (bool, error)
}

// Shared is the store a deployment keeps the records in: PostgreSQL when
// there is a database, shared by every replica, and memory otherwise, which is
// correct for one replica.
func Shared(db *sql.DB) Store {
	if db != nil {
		return NewPostgres(db)
	}
	return newSessions(sessionCapacity)
}

// sessions is the in-memory store: every remembered session's record, least
// recently seen first.
type sessions struct {
	mu    sync.Mutex
	by    map[string]*session
	order []string
	cap   int
}

func newSessions(capacity int) *sessions {
	return &sessions{by: map[string]*session{}, cap: capacity}
}

// record adds e to the session's record and returns the record before it.
func (s *sessions) record(_ context.Context, id string, e entry) (session, error) {
	var before session
	s.with(id, func(st *session) {
		before = session{refusals: st.refusals, calls: append([]call(nil), st.calls...), fired: copyFired(st.fired)}
		if len(before.calls) > historyLen-1 {
			before.calls = before.calls[len(before.calls)-(historyLen-1):]
		}
		if e.counted {
			st.refusals++
		}
		if e.history {
			st.add(e.call)
		}
	})
	return before, nil
}

// give records the prompt key for the session.
func (s *sessions) give(_ context.Context, id, key string) (bool, error) {
	given := false
	s.with(id, func(st *session) {
		if !st.fired[key] {
			st.fired[key] = true
			given = true
		}
	})
	return given, nil
}

// with runs f on a session's record under the lock, creating it when new.
func (s *sessions) with(id string, f func(*session)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.by[id]
	if !ok {
		st = &session{fired: map[string]bool{}}
		s.by[id] = st
		s.order = append(s.order, id)
		if len(s.order) > s.cap {
			delete(s.by, s.order[0])
			s.order = s.order[1:]
		}
	}
	f(st)
}

func copyFired(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	maps.Copy(out, in)
	return out
}

// add appends a call to the session's history, keeping the newest.
func (st *session) add(c call) {
	st.calls = append(st.calls, c)
	if len(st.calls) > historyLen {
		st.calls = st.calls[len(st.calls)-historyLen:]
	}
}
