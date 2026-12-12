package middleware

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// DedupMode controls what content is sent for previously-enriched tables.
type DedupMode string

const (
	// DedupModeReference sends a minimal reference (table name, description, note).
	DedupModeReference DedupMode = "reference"

	// DedupModeSummary sends table-level semantic_context without column_context.
	DedupModeSummary DedupMode = "summary"

	// DedupModeNone sends no enrichment at all for repeat queries.
	DedupModeNone DedupMode = "none"
)

// SentTableEntry records when a table was enriched and the estimated token count.
type SentTableEntry struct {
	SentAt     time.Time `json:"sent_at"`
	TokenCount int       `json:"token_count"`
}

// SessionEnrichmentCache tracks which tables have been enriched per client
// session, enabling deduplication of large semantic metadata blocks.
type SessionEnrichmentCache struct {
	mu             sync.RWMutex
	sessions       map[string]*sessionState
	entryTTL       time.Duration
	sessionTimeout time.Duration
	done           chan struct{}
	stopOnce       sync.Once

	// Cumulative token counters for diagnostics.
	tokensFull    atomic.Int64
	tokensDeduped atomic.Int64

	// loadSent and saveSent are where every replica reads and writes a
	// session's sent tables (#3020); nil keeps them in this process alone.
	loadSent func(ctx context.Context, sessionID string) (map[string]SentTableEntry, error)
	saveSent func(ctx context.Context, sessionID string, sent map[string]SentTableEntry) error
}

// sessionState tracks enrichment state for a single session.
type sessionState struct {
	sentTables map[string]SentTableEntry
	lastAccess time.Time
}

// NewSessionEnrichmentCache creates a new session enrichment cache.
func NewSessionEnrichmentCache(entryTTL, sessionTimeout time.Duration) *SessionEnrichmentCache {
	return &SessionEnrichmentCache{
		sessions:       make(map[string]*sessionState),
		entryTTL:       entryTTL,
		sessionTimeout: sessionTimeout,
		done:           make(chan struct{}),
	}
}

// MarkSent records that full enrichment was sent for the given table in this session.
func (c *SessionEnrichmentCache) MarkSent(sessionID, tableKey string, tokenCount int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	state := c.getOrCreateSession(sessionID)
	state.sentTables[tableKey] = SentTableEntry{
		SentAt:     time.Now(),
		TokenCount: tokenCount,
	}
	state.lastAccess = time.Now()
}

// WasSentRecently returns true if the table was enriched within the entry TTL
// for this session.
func (c *SessionEnrichmentCache) WasSentRecently(sessionID, tableKey string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	state, ok := c.sessions[sessionID]
	if !ok {
		return false
	}

	entry, ok := state.sentTables[tableKey]
	if !ok {
		return false
	}

	return time.Since(entry.SentAt) < c.entryTTL
}

// GetTokenCount returns the stored full enrichment token count for a table
// in a session, or 0 if not found.
func (c *SessionEnrichmentCache) GetTokenCount(sessionID, tableKey string) int {
	c.mu.RLock()
	defer c.mu.RUnlock()

	state, ok := c.sessions[sessionID]
	if !ok {
		return 0
	}

	entry, ok := state.sentTables[tableKey]
	if !ok {
		return 0
	}

	return entry.TokenCount
}

// AddTokensFull adds to the cumulative full enrichment token counter.
func (c *SessionEnrichmentCache) AddTokensFull(n int64) {
	c.tokensFull.Add(n)
}

// AddTokensDeduped adds to the cumulative deduped enrichment token counter.
func (c *SessionEnrichmentCache) AddTokensDeduped(n int64) {
	c.tokensDeduped.Add(n)
}

// TokensFull returns the cumulative full enrichment tokens sent.
func (c *SessionEnrichmentCache) TokensFull() int64 {
	return c.tokensFull.Load()
}

// TokensDeduped returns the cumulative deduped enrichment tokens sent.
func (c *SessionEnrichmentCache) TokensDeduped() int64 {
	return c.tokensDeduped.Load()
}

// StartCleanup starts a background goroutine that evicts idle sessions.
func (c *SessionEnrichmentCache) StartCleanup(interval time.Duration) {
	go bgloop.Run(context.Background(), bgloop.Loop{
		Name: bgloop.NameSessionEnrichmentCleanup, Every: interval, Stop: c.done,
		Body: func(context.Context) error { c.cleanup(); return nil },
	})
}

// Stop stops the background cleanup goroutine. It is idempotent: multiple calls
// (e.g. Platform.Close invoked more than once) close the done channel exactly once.
func (c *SessionEnrichmentCache) Stop() {
	c.stopOnce.Do(func() { close(c.done) })
}

// SessionCount returns the number of tracked sessions.
func (c *SessionEnrichmentCache) SessionCount() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.sessions)
}

// EntryTTL returns the configured entry TTL for diagnostics.
func (c *SessionEnrichmentCache) EntryTTL() time.Duration {
	return c.entryTTL
}

// getOrCreateSession returns the session state, creating it if needed.
// Caller must hold the write lock.
func (c *SessionEnrichmentCache) getOrCreateSession(sessionID string) *sessionState {
	state, ok := c.sessions[sessionID]
	if !ok {
		state = &sessionState{
			sentTables: make(map[string]SentTableEntry),
			lastAccess: time.Now(),
		}
		c.sessions[sessionID] = state
	}
	return state
}

// LoadSession pre-populates dedup state for a session from external storage.
// This is used on startup to restore enrichment dedup continuity from the
// session store.
func (c *SessionEnrichmentCache) LoadSession(sessionID string, sentTables map[string]SentTableEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()

	state := c.getOrCreateSession(sessionID)
	maps.Copy(state.sentTables, sentTables)
	state.lastAccess = time.Now()
}

// ExportSessions returns all session dedup states for persistence.
// Each map entry maps a session ID to its sent-table entries.
func (c *SessionEnrichmentCache) ExportSessions() map[string]map[string]SentTableEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make(map[string]map[string]SentTableEntry, len(c.sessions))
	for id, state := range c.sessions {
		tables := make(map[string]SentTableEntry, len(state.sentTables))
		maps.Copy(tables, state.sentTables)
		result[id] = tables
	}
	return result
}

// cleanup evicts sessions that have been idle longer than sessionTimeout,
// and removes expired entries from active sessions.
func (c *SessionEnrichmentCache) cleanup() {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	for id, state := range c.sessions {
		if now.Sub(state.lastAccess) > c.sessionTimeout {
			delete(c.sessions, id)
			continue
		}
		// Remove expired entries from active sessions
		for table, entry := range state.sentTables {
			if now.Sub(entry.SentAt) > c.entryTTL {
				delete(state.sentTables, table)
			}
		}
	}
}

// SetShared keeps the cache's sessions where every replica reads and writes
// them, as well as in this process (#3020). One client session's calls reach
// whichever replica a load balancer picks, so a table one replica sent the
// session is read by the next replica before it judges the table new: load
// reads a session's sent tables (nil when none are stored), save replaces
// them. Set before the cache serves a call.
func (c *SessionEnrichmentCache) SetShared(
	load func(ctx context.Context, sessionID string) (map[string]SentTableEntry, error),
	save func(ctx context.Context, sessionID string, sent map[string]SentTableEntry) error,
) {
	c.loadSent, c.saveSent = load, save
}

// refresh reads the session's sent tables from the shared state when one of
// keys has not been sent recently as far as this process knows: another
// replica may have sent it. A table this process already knows was sent asks
// nothing, and a read that fails leaves the decision to this process, as
// with no shared state.
func (c *SessionEnrichmentCache) refresh(ctx context.Context, sessionID string, keys []string) {
	if c.loadSent == nil || sessionID == "" || c.allSentRecently(sessionID, keys) {
		return
	}
	stored, err := c.loadSent(ctx, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "dedup: reading the session's sent tables failed", keySessionID, logsan.SanitizeForLog(sessionID),
			"error", logsan.SanitizeForLog(err.Error()))
		return
	}
	c.merge(sessionID, stored)
}

// publish stores the session's sent tables in the shared state, after a call
// sent full context for one or more of them. What this process holds already
// includes what refresh read before the call decided, so the stored set keeps
// what other replicas sent.
func (c *SessionEnrichmentCache) publish(ctx context.Context, sessionID string) {
	if c.loadSent == nil || sessionID == "" {
		return
	}
	c.mu.RLock()
	var sent map[string]SentTableEntry
	if state := c.sessions[sessionID]; state != nil {
		sent = maps.Clone(state.sentTables)
	}
	c.mu.RUnlock()
	if len(sent) == 0 {
		return
	}
	if err := c.saveSent(ctx, sessionID, sent); err != nil {
		slog.WarnContext(ctx, "dedup: storing the session's sent tables failed", keySessionID, logsan.SanitizeForLog(sessionID),
			"error", logsan.SanitizeForLog(err.Error()))
	}
}

// allSentRecently reports whether every key was sent to the session within
// the entry TTL, as this process knows.
func (c *SessionEnrichmentCache) allSentRecently(sessionID string, keys []string) bool {
	for _, k := range keys {
		if !c.WasSentRecently(sessionID, k) {
			return false
		}
	}
	return true
}

// merge adds stored to the session's sent tables, an entry kept where this
// process holds a later one.
func (c *SessionEnrichmentCache) merge(sessionID string, stored map[string]SentTableEntry) {
	if len(stored) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	state := c.getOrCreateSession(sessionID)
	for key, entry := range stored {
		if held, ok := state.sentTables[key]; !ok || entry.SentAt.After(held.SentAt) {
			state.sentTables[key] = entry
		}
	}
	state.lastAccess = time.Now()
}
