//go:build integration

// Package acceptance is the per-ticket acceptance suite: each file carries one
// issue's acceptance criteria, executed as a real MCP client against a running
// platform, through the tool surface a user calls. It is the step between
// writing code and `make verify`, and the step `make verify-release` requires.
//
// It runs against the local dev stack (`make dev`) by default and fails, rather
// than skipping, when no server answers: a gate that skips is a gate that was
// not run. Point it elsewhere with MCP_BASE_URL and MCP_API_KEY.
//
//	make dev            # in one terminal
//	make acceptance     # in another
//
// A file is named for the issue it proves (issue_<n>_test.go) and its tests are
// named for the criterion, so a failure reads as the sentence that no longer
// holds.
package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultDevPort   = "8080"
	defaultDevAPIKey = "acme-dev-key-2024"
	sessionTimeout   = 120 * time.Second
)

// authRoundTripper injects the API key as a Bearer token on every request.
type authRoundTripper struct {
	key  string
	base http.RoundTripper
}

func (a authRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	r.Header.Set("Authorization", "Bearer "+a.key)
	return a.base.RoundTrip(r)
}

// client is one authenticated MCP session with the platform's session handle
// already negotiated, so every call carries it.
type client struct {
	t         *testing.T
	ctx       context.Context
	session   *mcp.ClientSession
	sessionID string
	// apiKey is the identity this session authenticated with, kept so a REST
	// route can be reached as the same person the tool calls are made by.
	apiKey string
	// base is the platform process this session is open on, so a REST route
	// reaches the same replica the tool calls do.
	base string
	// info is the platform_info result the session opened with. Its notices
	// are delivered once, on that call (#1934), so a criterion about the
	// session-start briefing reads them here.
	info map[string]any
}

// baseURL is where the suite connects: MCP_BASE_URL; or the proxy dev/start.sh
// puts in front of its two replicas, on DEV_PROXY_PORT (#1708); or, for the
// single-process stack, the dev server on DEV_API_PORT (dev/start.sh relocates
// the stack when 8080 is busy).
func baseURL() string {
	if v := os.Getenv("MCP_BASE_URL"); v != "" {
		return v
	}
	if port := os.Getenv("DEV_PROXY_PORT"); port != "" {
		return "http://localhost:" + port
	}
	port := os.Getenv("DEV_API_PORT")
	if port == "" {
		port = defaultDevPort
	}
	return "http://localhost:" + port
}

// connect opens the session, reads the platform's session handle from
// platform_info, and performs the one discovery call the search-first gate
// requires of a session before a query tool is admitted.
func connect(t *testing.T) *client {
	t.Helper()
	return connectAs(t, devAPIKey())
}

// connectFor is connect for a criterion whose own waits outlast
// sessionTimeout. The default is sized for a criterion that calls and asserts;
// one that waits on something the platform runs on its own schedule has to say
// how long it waits for, or its last assertion fails on the suite's deadline
// rather than on the platform's behavior (#1738).
func connectFor(t *testing.T, timeout time.Duration) *client {
	t.Helper()
	return connectAtFor(t, baseURL(), devAPIKey(), timeout)
}

// devAPIKey is the administrator key the suite authenticates with: MCP_API_KEY,
// or the dev stack's.
func devAPIKey() string {
	if apiKey := os.Getenv("MCP_API_KEY"); apiKey != "" {
		return apiKey
	}
	return defaultDevAPIKey
}

// connectAs is connect for a named identity: a criterion about who may reach
// what has to be executed by the person it is about, not by the administrator
// the default key authenticates as. The dev stack carries two ordinary people
// for exactly this (dev/platform.yaml), and a deployment the suite is pointed
// at elsewhere supplies its own keys.
func connectAs(t *testing.T, apiKey string) *client {
	t.Helper()
	return connectAt(t, baseURL(), apiKey)
}

// instanceHeader names the platform process that answered a response
// (internal/httpserver, #1708).
const instanceHeader = "X-Platform-Instance"

// replicaDiscoveryRequests bounds how many requests the suite sends through
// the proxy to hear from every replica behind it. Round robin answers from
// each of two within two requests; the rest cover a replica the proxy has set
// aside for a moment while it restarts.
const replicaDiscoveryRequests = 20

var replicaDiscovery sync.Mutex

// replica is one platform process of the deployment the suite runs against:
// the name it answers with, and the address that reaches it alone.
type replica struct {
	name string
	base string
}

// instanceAt returns the X-Platform-Instance of one response from target.
func instanceAt(t *testing.T, target string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target+"/healthz", http.NoBody) // #nosec G704 -- the platform under test, named by the suite's own environment
	if err != nil {
		t.Fatalf("GET %s/healthz: %v", target, err)
	}
	res, err := http.DefaultClient.Do(req) // #nosec G704 -- the platform under test, named by the suite's own environment
	if err != nil {
		t.Fatalf("no platform answers at %s (%v). Start one with `make dev`, or set MCP_BASE_URL", target, err)
	}
	_ = res.Body.Close() //nolint:errcheck // only the header is read
	name := res.Header.Get(instanceHeader)
	if name == "" {
		t.Fatalf("%s answered HTTP %d with no %s header, so which replica served it cannot be told", target, res.StatusCode, instanceHeader)
	}
	return name
}

// replicas returns every platform process behind baseURL, each with the
// address that reaches it directly. MCP_PEER_BASE_URL names a second replica
// explicitly; otherwise the replicas are the distinct X-Platform-Instance
// names the proxy answers with, each reached on the port its name carries,
// which is how dev/start.sh runs them. A criterion about what every replica
// answers needs two processes over one database, and nothing stands in for
// the second: it fails, rather than skips, when only one answers.
func replicas(t *testing.T) []replica {
	t.Helper()
	// One discovery at a time: two interleaved through a round-robin proxy
	// can each be answered by the same replica every time.
	replicaDiscovery.Lock()
	defer replicaDiscovery.Unlock()
	if peer := os.Getenv("MCP_PEER_BASE_URL"); peer != "" {
		return []replica{{name: instanceAt(t, baseURL()), base: baseURL()}, {name: instanceAt(t, peer), base: peer}}
	}
	proxy, err := url.Parse(baseURL())
	if err != nil {
		t.Fatalf("parsing %s: %v", baseURL(), err)
	}
	var found []replica
	seen := map[string]bool{}
	for range replicaDiscoveryRequests {
		name := instanceAt(t, baseURL())
		if seen[name] {
			continue
		}
		seen[name] = true
		found = append(found, replica{name: name, base: replicaBase(t, proxy, name)})
	}
	if len(found) < 2 {
		t.Fatalf("%d requests to %s were all answered by %v. This criterion runs against two replicas of one deployment: run `make dev` without DEV_REPLICAS=1, or set MCP_PEER_BASE_URL to a second platform process over the same database", replicaDiscoveryRequests, baseURL(), found)
	}
	for _, r := range found {
		if got := instanceAt(t, r.base); got != r.name {
			t.Fatalf("the proxy named a replica %s, and %s answers as %s", r.name, r.base, got)
		}
	}
	return found
}

// replicaBase is the address of the replica named name (hostname:port) behind
// a proxy on a loopback address: the proxy's scheme and host, and the port the
// replica listens on. A replica behind a remote proxy is not reachable on its
// own, and the suite says so rather than dialing a name only that network
// resolves.
func replicaBase(t *testing.T, proxy *url.URL, name string) string {
	t.Helper()
	_, port, err := net.SplitHostPort(name)
	if err != nil {
		t.Fatalf("replica name %q carries no port: %v", name, err)
	}
	host := proxy.Hostname()
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		t.Fatalf("the replicas behind %s cannot be reached one at a time from here; set MCP_BASE_URL and MCP_PEER_BASE_URL to two of them", proxy)
	}
	return proxy.Scheme + "://" + net.JoinHostPort(host, port)
}

// forEachReplica runs fn once per replica, as a subtest named for it, with a
// session opened on that replica alone.
func forEachReplica(t *testing.T, fn func(t *testing.T, c *client)) {
	t.Helper()
	for _, r := range replicas(t) {
		t.Run(r.name, func(t *testing.T) {
			fn(t, connectAt(t, r.base, devAPIKey()))
		})
	}
}

// connectReplicaPair opens a session on each of two distinct replicas, for a
// criterion about a write on one replica and what the other answers.
func connectReplicaPair(t *testing.T) (a, b *client) {
	t.Helper()
	found := replicas(t)
	return connectAt(t, found[0].base, devAPIKey()), connectAt(t, found[1].base, devAPIKey())
}

// connectAt opens a session on one platform process as one identity.
func connectAt(t *testing.T, target, apiKey string) *client {
	t.Helper()
	return connectAtFor(t, target, apiKey, sessionTimeout)
}

// connectAtFor is connectAt for a criterion that waits longer than
// sessionTimeout on one named replica, rather than on whichever the proxy
// picks.
func connectAtFor(t *testing.T, target, apiKey string, timeout time.Duration) *client {
	t.Helper()
	return connectVia(t, target, apiKey, http.DefaultTransport, timeout)
}

// connectVia is connectAt over a given transport and deadline, for a criterion
// that reads what the HTTP exchanges under a session carried, or one that
// waits longer than sessionTimeout.
func connectVia(t *testing.T, target, apiKey string, transport http.RoundTripper, timeout time.Duration) *client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)

	httpClient := &http.Client{Transport: authRoundTripper{key: apiKey, base: transport}}
	mc := mcp.NewClient(&mcp.Implementation{Name: "acceptance", Version: "1.0.0"}, nil)
	session, err := mc.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: target, HTTPClient: httpClient}, nil)
	if err != nil {
		t.Fatalf("no platform answers at %s (%v). The acceptance suite needs a running server: start one with `make dev`, or set MCP_BASE_URL and MCP_API_KEY", target, err)
	}
	t.Cleanup(func() { _ = session.Close() })

	c := &client{t: t, ctx: ctx, session: session, base: target}
	info := c.call("platform_info", nil)
	c.info = info
	c.sessionID, _ = info["session_id"].(string)
	if c.sessionID == "" {
		t.Fatalf("platform_info returned no session_id: %v", info)
	}
	c.call("search", map[string]any{
		"intent": "acceptance suite discovery", "limit": 1,
		"purpose": "The acceptance suite performs the discovery the search-first gate requires.",
	})
	c.apiKey = apiKey
	return c
}

// devOwnerAPIKey and devPeerAPIKey are the two ordinary, non-administrator
// people the dev stack carries: one owns their own work, the other is somebody
// else. A criterion about owner authority is executed by them rather than by
// the administrator the default key authenticates as.
const (
	devOwnerAPIKey   = "acme-owner-key"
	devOwnerEmail    = "asset.owner@example.com"
	devPeerAPIKey    = "acme-peer-key"
	devPeerEmailAddr = "asset.peer@example.com"
)

// jsonBody encodes a request body for the admin REST routes. The suite's
// restJSON returns only the status, and a criterion that reads the refusal
// text needs the decoded body too, so it builds the request body here and
// hands it to rest directly.
func jsonBody(t *testing.T, v any) io.Reader {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}
	return bytes.NewReader(raw)
}

// rest issues an authenticated REST request as this client's identity and
// returns the status and the decoded body. The portal's own pages read these
// routes, so a criterion about what the Assets page shows is checked here
// rather than only through the tool surface.
func (c *client) rest(method, path string, body io.Reader) (int, map[string]any) {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.ctx, method, c.base+path, body)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close() //nolint:errcheck // best-effort close after read
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatalf("%s %s: reading the body: %v", method, path, err)
	}
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out) //nolint:errcheck // a non-object body leaves out nil
	}
	return res.StatusCode, out
}

// tools returns what tools/list carries for this session, which is the
// inventory a caller actually has. A tool a toolkit names and the server never
// registered is absent here while every listing built from the toolkits shows
// it (#1675).
func (c *client) tools() []*mcp.Tool {
	c.t.Helper()
	res, err := c.session.ListTools(c.ctx, &mcp.ListToolsParams{})
	if err != nil {
		c.t.Fatalf("tools/list: %v", err)
	}
	return res.Tools
}

// rateLimitRetries bounds how many times a call refused by the tool-call
// rate limiter is issued again. The limiter is a per-identity backstop, and
// the suite shares the dev API key with the start script's gateway trickle,
// so a refusal is answered the way the refusal itself says to: wait the
// interval it names and retry.
const rateLimitRetries = 8

// call invokes a tool with the session handle attached and returns its JSON
// result, failing the test on a transport error or a tool error.
func (c *client) call(name string, args map[string]any) map[string]any {
	c.t.Helper()
	res, text, err := c.callRaw(name, args)
	if err != nil {
		c.t.Fatalf("%s: transport error: %v", name, err)
	}
	if res.IsError {
		c.t.Fatalf("%s: tool error: %s", name, text)
	}
	var out map[string]any
	if text != "" {
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			c.t.Fatalf("%s: result is not a JSON object: %v\n%s", name, err, text)
		}
	}
	return out
}

// callRaw invokes a tool and returns the result and its first text block,
// leaving the verdict on the tool's own answer to the caller.
//
// A rate-limit refusal is not one of those answers, and waiting it out belongs
// here rather than in call (#1632). RATE_LIMITED is itself a refusal, so a
// criterion about a refusal -- which reads the text off this method rather
// than off call -- was asserting against the limiter whenever the backstop
// happened to fire, and failing over a contract it never reached.
func (c *client) callRaw(name string, args map[string]any) (*mcp.CallToolResult, string, error) {
	if args == nil {
		args = map[string]any{}
	}
	if c.sessionID != "" {
		args["session_id"] = c.sessionID
	}
	statePurpose(name, args)
	for attempt := 0; ; attempt++ {
		res, err := c.session.CallTool(c.ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			return nil, "", err
		}
		text := firstText(res)
		if res.IsError && strings.HasPrefix(text, "SCHEMA_REQUIRED") {
			// The schema gate (#2386) refuses a statement against a table the
			// session has not read and delivers that table's schema in the
			// refusal. An agent reads it and sends the statement again; the
			// suite does the same once, so a criterion about something else
			// meets the gate the way a real client does. A criterion ABOUT the
			// gate calls session.CallTool directly.
			res, err = c.session.CallTool(c.ctx, &mcp.CallToolParams{Name: name, Arguments: args})
			if err != nil {
				return nil, "", err
			}
			text = firstText(res)
		}
		if attempt >= rateLimitRetries || !res.IsError || !strings.Contains(text, "RATE_LIMITED") {
			return res, text, nil
		}
		time.Sleep(retryAfter(text))
	}
}

// assetWriteTools are the two tools #1695 added to the purpose gate. They are
// not data-access tools, which is why they were outside it: an asset is the
// OUTPUT of the work, and the sentence recorded beside it is what lets someone
// opening it weeks later learn what it was for.
//
// The suite states one the way the platform's own instructions tell an agent
// to, for the same reason it threads the session handle on every call: both are
// arguments the platform adds to the tool and requires of a real agent, so a
// suite that omitted them would be a client no deployment accepts. A criterion
// ABOUT the gate sends its own literal params through session.CallTool rather
// than through this, so the gate is still exercised as an agent meets it.
var assetWriteTools = map[string]bool{"save_asset": true, "manage_asset": true}

// statePurpose states why a gated call is being made, when the caller has not.
// A caller that passes its own purpose keeps it.
func statePurpose(name string, args map[string]any) {
	if !assetWriteTools[name] {
		return
	}
	if _, stated := args["purpose"]; stated {
		return
	}
	args["purpose"] = "The acceptance suite is exercising an acceptance criterion against this asset."
}

// retryAfter reads the interval a rate-limit refusal names ("Wait about N
// second(s)"), falling back to one second.
func retryAfter(text string) time.Duration {
	var seconds int
	if _, err := fmt.Sscanf(text[strings.Index(text, "Wait about")+len("Wait about"):], " %d", &seconds); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return time.Second
}

func firstText(res *mcp.CallToolResult) string {
	for _, content := range res.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}

// number reads a JSON number out of a result.
func number(t *testing.T, out map[string]any, key string) float64 {
	t.Helper()
	// A result's structured content arrives as the SDK decodes it, its text
	// block as encoding/json does.
	v := out[key]
	if n, ok := v.(json.Number); ok {
		v, _ = n.Float64()
	}
	f, ok := v.(float64)
	if !ok {
		t.Fatalf("%s: not a number in %v", key, out)
	}
	return f
}

// searchToolNames asks search which of the platform's tools fit an intent and
// returns their names, best first: the tools source (#2809), which replaced
// the separate tool-finding tool.
func (c *client) searchToolNames(intent string) []string {
	c.t.Helper()
	out := c.call("search", map[string]any{
		"intent":  intent,
		"sources": []string{"tools"},
		"purpose": "Acceptance: which tool fits this task.",
	})
	var names []string
	groups, _ := out["groups"].([]any)
	for _, g := range groups {
		group, _ := g.(map[string]any)
		if group["source"] != "tools" {
			continue
		}
		hits, _ := group["hits"].([]any)
		for _, h := range hits {
			hit, _ := h.(map[string]any)
			if ref, _ := hit["ref"].(string); ref != "" {
				names = append(names, ref)
			}
		}
	}
	return names
}
