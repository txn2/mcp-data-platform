package indexapi

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/embedding"
)

// State is whether the embedding service answers.
type State struct {
	// State is ready, not_answering, or none when no service is set up.
	State string `json:"state" example:"ready" enums:"ready,not_answering,none"`
	// Service is the kind of service and Model the model it computes with.
	Service string `json:"service,omitempty" example:"ollama"`
	Model   string `json:"model,omitempty" example:"nomic-embed-text"`
	// LastAt is when it last answered, missing when it never did.
	LastAt *time.Time `json:"last_at,omitempty"`
}

const (
	ready        = "ready"
	notAnswering = "not_answering"
	none         = "none"

	// heard is how long an answer of the service stands, and patience how long
	// it may take.
	heard    = time.Minute
	patience = 5 * time.Second
)

// Service is the embedding service, asked at most once a minute.
type Service struct {
	DB       *sql.DB
	Provider embedding.Provider

	mu     sync.Mutex
	asked  time.Time
	ok     bool
	lastAt time.Time
}

// State tells whether the service answers. What another copy of the platform
// got from it counts too: a finished run says when.
func (s *Service) State(ctx context.Context) (State, error) {
	if s == nil || !embedding.IsConfigured(s.Provider) {
		return State{State: none}, nil
	}
	out := State{State: notAnswering, Service: s.Provider.Kind(), Model: embedding.ModelName(s.Provider)}
	var indexed sql.NullTime
	if err := s.DB.QueryRowContext(ctx, `SELECT MAX(completed_at) FROM index_jobs WHERE status = 'succeeded'`).Scan(&indexed); err != nil {
		return out, fmt.Errorf("reading when something was last indexed: %w", err)
	}
	ok, last := s.ask(ctx)
	if ok {
		out.State = ready
	}
	if indexed.Time.After(last) {
		last = indexed.Time
	}
	if !last.IsZero() {
		out.LastAt = &last
	}
	return out, nil
}

func (s *Service) ask(ctx context.Context) (ok bool, last time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.asked) < heard {
		return s.ok, s.lastAt
	}
	// A reader who leaves must not make the service look silent.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patience)
	defer cancel()
	_, err := s.Provider.Embed(ctx, "search")
	s.asked, s.ok = time.Now(), err == nil
	if s.ok {
		s.lastAt = s.asked
	}
	return s.ok, s.lastAt
}
