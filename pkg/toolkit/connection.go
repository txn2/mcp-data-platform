// Package toolkit provides shared types for toolkit implementations and the
// platform layer. This package has zero internal dependencies to avoid import
// cycles between pkg/registry (which imports toolkit implementations) and the
// toolkit implementations themselves.
package toolkit

import "time"

// ConnectionDetail provides information about a single connection within a toolkit.
//
// CatalogID and OperationCount are optional and only populated by toolkits
// where they have meaning (today: apigateway). They exist on this shared
// struct so list_connections can surface what's actually bound at runtime
// rather than only what's stored in the DB. The two disagreed in the
// past when a config update reached the store but never reached the
// in-memory toolkit, and the missing fields here made the divergence
// invisible from the MCP surface.
type ConnectionDetail struct {
	Name           string
	Description    string
	IsDefault      bool
	CatalogID      string
	OperationCount int
	// ReadOnly reports whether this connection refuses write-class calls, and
	// is nil on a kind that has no such notion. It is a pointer because the
	// absence of the setting and a connection that accepts writes are
	// different answers, and a surface that reported both as false would tell a
	// caller a gateway connection accepts writes.
	//
	// It exists so writability is visible BEFORE a call rather than only in the
	// refusal of one (#1805): a script that stages data and then discovers the
	// warehouse connection is read-only has already staged the data.
	ReadOnly *bool
	// Health is optional per-connection reachability, populated by gateway
	// kinds that hold a live upstream session (so an evicted or dead upstream
	// is observable from list_connections instead of only when a downstream
	// tool call fails). Nil for toolkits that do not track reachability.
	Health *ConnectionHealth
	// MaxConcurrentCalls is how many calls the upstream takes at once across
	// the deployment, zero when unlimited (#2209). It is reported so a caller
	// sees it before fanning out calls that would queue behind each other.
	MaxConcurrentCalls int
	// AdditionalHosts are the hosts besides the base URL's that an API
	// connection's calls may go to with its authentication (#3130); empty
	// for every other connection.
	AdditionalHosts []string
	// Bound is the name a call binds this connection by when it differs from
	// Name, the instance it is stored under: an MCP connection whose
	// connection_name its calls carry (#2649). Empty means Name.
	Bound string
	// Statement is how long one statement may run on the connection and how
	// many rows it may return, each with where it is set (#3165). Nil on a
	// kind that sets neither per connection.
	Statement *StatementLimits
}

// StatementLimits are the bounds a connection puts on each statement. A
// source is "connection" when the connection sets the limit and "default"
// when it takes the kind's.
type StatementLimits struct {
	TimeoutSeconds int    `json:"statement_timeout_seconds" example:"30"`
	TimeoutSource  string `json:"statement_timeout_source" example:"default"`
	MaxRows        int    `json:"max_rows" example:"1000"`
	MaxRowsSource  string `json:"max_rows_source" example:"default"`
}

// ConnectionHealth is the runtime reachability of a gateway upstream.
//
// Reachability is observed passively from forwarded traffic, not from an active
// background probe: a transport error or timeout on a forwarded call marks the
// connection unreachable, and it is cleared by the next successful call (or a
// re-dial). So an idle connection that saw one transient failure can read
// unreachable until traffic resumes, even though its session is alive. A
// tool-level error (e.g. bad arguments) is NOT a transport failure and does not
// affect reachability.
type ConnectionHealth struct {
	// Reachable is true when the connection has a live session and its most
	// recent forwarded call did not end in an unrecovered transport error.
	Reachable bool
	// LastSuccessUnix is the unix-seconds time of the last successful
	// forwarded call (or the initial connect). Zero when none has succeeded.
	LastSuccessUnix int64
	// LastError is the most recent call or connect failure, empty when healthy.
	LastError string
}

// ConnectionHealthWire is the JSON wire shape for ConnectionHealth, shared by
// every operator surface (the list_connections MCP tool and the admin
// connections API) so they report identical reachability for the same
// connection by construction rather than by two copies happening to agree.
type ConnectionHealthWire struct {
	Reachable   bool   `json:"reachable"`
	LastSuccess string `json:"last_success,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

// Wire renders runtime health into its JSON wire shape, formatting the last
// success time as RFC3339 UTC (omitted when no call has ever succeeded).
// Returns nil for a nil receiver so connections that do not track
// reachability omit the field entirely.
func (h *ConnectionHealth) Wire() *ConnectionHealthWire {
	if h == nil {
		return nil
	}
	w := &ConnectionHealthWire{
		Reachable: h.Reachable,
		LastError: h.LastError,
	}
	if h.LastSuccessUnix > 0 {
		w.LastSuccess = time.Unix(h.LastSuccessUnix, 0).UTC().Format(time.RFC3339)
	}
	return w
}

// ConnectionLister is an optional interface for toolkits that manage multiple
// connections internally. Toolkits implementing this interface expose all their
// connections for discovery via the list_connections tool.
type ConnectionLister interface {
	ListConnections() []ConnectionDetail
}

// ConnectionManager is an optional interface for toolkits that support adding
// and removing backend connections at runtime without restart. Used by the admin
// API to make DB-managed connections live immediately.
type ConnectionManager interface {
	AddConnection(name string, config map[string]any) error
	RemoveConnection(name string) error
	HasConnection(name string) bool
}

// ConnectionValidator is an optional interface for a ConnectionManager whose
// client refuses some configurations before it connects. ValidateConnection
// reports that refusal without adding the connection, so the admin API refuses
// the save rather than storing a connection the toolkit never opens (#2014).
type ConnectionValidator interface {
	ValidateConnection(name string, config map[string]any) error
}

// ConnectionUpdater is an optional interface for a ConnectionManager that
// keeps state for a connection beyond its registration (a stored schema) and
// so has to tell a changed configuration from a deletion. A reconcile of a
// connection the toolkit already holds calls UpdateConnection in place of
// RemoveConnection followed by AddConnection; RemoveConnection stays the
// deletion, and is where such state is dropped (#1676).
type ConnectionUpdater interface {
	UpdateConnection(name string, config map[string]any) error
}

// ConnectionWaiter is an optional interface for a ConnectionManager that
// builds a connection's client once, from a credential named as a stored
// secret. While that secret has no value there is no client, HasConnection is
// false, and WaitingConnection is the refusal a call to the connection gets,
// naming the secret (#3199). Nil for a connection that waits for none.
type ConnectionWaiter interface {
	WaitingConnection(name string) error
}

// ConfigHolder is an optional interface for a ConnectionManager that can tell
// whether it already serves a connection under exactly a given configuration.
// A reconcile of a configuration the toolkit holds changes nothing: a replica
// that took a saved connection on from the store hears the saving replica's
// announcement of the same configuration next, and replacing the connection
// then closes the client a call in flight is using (#2704).
type ConfigHolder interface {
	HoldsConfig(name string, config map[string]any) bool
}

// ConnectionAdopter is an optional interface for a ConnectionManager whose
// connections carry state another replica already derived and stored (a
// schema read from the endpoint). A replica applying a peer's announcement of
// a saved connection calls AdoptConnection in place of AddConnection or
// UpdateConnection: the stored state is installed rather than derived again,
// and the connection is served only once it is complete (#1714).
type ConnectionAdopter interface {
	AdoptConnection(name string, config map[string]any) error
}
